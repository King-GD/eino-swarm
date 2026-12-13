package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"gorm.io/gorm"
)

const (
	defaultSearchLimit  = 20
	maxSearchLimit      = 50
	legacySearchBodyCap = 200_000
	snippetPadRunes     = 40
	ftsMinRunes         = 3
	ftsSnippetTokens    = 32
)

// ThreadSearchHit is one conversation that matched a keyword query.
type ThreadSearchHit struct {
	ThreadID string
	Title    string
	Snippet  string
}

type searchDoc struct {
	ID           int64  `gorm:"primaryKey"`
	ThreadID     string `gorm:"uniqueIndex;size:64"`
	Title        string
	Body         string
	BodyComplete bool `gorm:"not null;default:false"`
}

func (searchDoc) TableName() string { return "search_docs" }

func (s *Store) ensureSearch() error {
	if err := s.db.AutoMigrate(&searchDoc{}, &SearchChunk{}); err != nil {
		return fmt.Errorf("store: search migrate: %w", err)
	}
	if err := s.pruneOrphanSearchChunks(); err != nil {
		return err
	}
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := installKeywordQueue(tx); err != nil {
			return err
		}
		return ensureThreadFTS(tx)
	}); err != nil {
		return err
	}
	return s.repairTruncatedSearchDocs()
}

func (s *Store) repairTruncatedSearchDocs() error {
	var ids []string
	// A document smaller than the old rune limit in bytes could not have
	// hit it, even when the body includes Unicode or embedded NULs.
	err := s.db.Table("threads t").Joins("LEFT JOIN search_docs d ON t.id = d.thread_id").
		Joins("LEFT JOIN search_pending p ON t.id = p.thread_id").
		Where("d.id IS NULL OR p.thread_id IS NOT NULL OR (d.body_complete = ? AND octet_length(d.body) >= ?)", false, legacySearchBodyCap).
		Order("t.id").Pluck("t.id", &ids).Error
	if err != nil {
		return fmt.Errorf("store: find incomplete search documents: %w", err)
	}
	for _, id := range ids {
		if err := s.IndexThread(id); err != nil {
			return fmt.Errorf("store: repair incomplete search document: %w", err)
		}
	}
	return nil
}

func ensureThreadFTS(tx *gorm.DB) error {
	var n int
	if err := tx.Raw(`SELECT COUNT(*) FROM sqlite_master
		WHERE (type='table' AND name='thread_fts') OR
		      (type='trigger' AND tbl_name='search_docs' AND name IN ('search_docs_ai','search_docs_ad','search_docs_au'))`).Scan(&n).Error; err != nil {
		return fmt.Errorf("store: lookup thread_fts: %w", err)
	}
	if n == 4 {
		return nil
	}
	stmts := []string{
		`CREATE VIRTUAL TABLE IF NOT EXISTS thread_fts USING fts5(
			title,
			body,
			content='search_docs',
			content_rowid='id',
			tokenize='trigram'
		)`,
		`CREATE TRIGGER IF NOT EXISTS search_docs_ai AFTER INSERT ON search_docs BEGIN
			INSERT INTO thread_fts(rowid, title, body) VALUES (new.id, new.title, new.body);
		END`,
		`CREATE TRIGGER IF NOT EXISTS search_docs_ad AFTER DELETE ON search_docs BEGIN
			INSERT INTO thread_fts(thread_fts, rowid, title, body) VALUES('delete', old.id, old.title, old.body);
		END`,
		`CREATE TRIGGER IF NOT EXISTS search_docs_au AFTER UPDATE ON search_docs BEGIN
			INSERT INTO thread_fts(thread_fts, rowid, title, body) VALUES('delete', old.id, old.title, old.body);
			INSERT INTO thread_fts(rowid, title, body) VALUES (new.id, new.title, new.body);
		END`,
		// content= does not copy existing search_docs rows. An upgrade that
		// already has keyword docs would otherwise MATCH nothing until the
		// next title edit, and LIKE would be the only thing keeping ⌘K alive.
		`INSERT INTO thread_fts(thread_fts) VALUES('rebuild')`,
	}
	for _, q := range stmts {
		if err := tx.Exec(q).Error; err != nil {
			return fmt.Errorf("store: create thread_fts: %w", err)
		}
	}
	return nil
}

func (s *Store) rebuildAllSearch() error {
	var threads []Thread
	if err := s.db.Find(&threads).Error; err != nil {
		return fmt.Errorf("store: list threads for search rebuild: %w", err)
	}
	for i := range threads {
		if err := s.IndexThread(threads[i].ID); err != nil {
			return err
		}
	}
	return nil
}

// IndexThread rebuilds the keyword document for one conversation from its
// title, standing goal and user/assistant messages. Tool dumps stay out: they
// drown hits in JSON keys.
func (s *Store) IndexThread(id string) error {
	return s.db.Transaction(func(tx *gorm.DB) error { return indexThread(tx, id) })
}

func indexThread(db *gorm.DB, id string) error {
	th, err := getThread(db, id)
	if err != nil {
		return err
	}
	// A repaired replay answer reindexes synchronously while opening history.
	// Apply the existing indexableRole rule before decoding tool payloads.
	var msgs []Message
	if err := db.Table("messages INDEXED BY idx_msg_thread_role_seq").Select("role", "content").Where("thread_id = ? AND lower(trim(role, ?)) IN ?",
		id, replayWhitespace, []string{"user", "assistant"}).Order("seq asc").Find(&msgs).Error; err != nil {
		return fmt.Errorf("store: list search messages: %w", err)
	}
	doc := searchDoc{
		ThreadID:     id,
		Title:        th.Title,
		Body:         searchBody(th, msgs),
		BodyComplete: true,
	}
	var existing searchDoc
	err = db.Select("id").Where("thread_id = ?", id).First(&existing).Error
	switch {
	case err == nil:
		res := db.Model(&existing).Updates(map[string]any{
			"title":         doc.Title,
			"body":          doc.Body,
			"body_complete": doc.BodyComplete,
		})
		if res.Error != nil {
			return fmt.Errorf("store: update search doc: %w", res.Error)
		}
		return confirmKeywordDocument(db, doc, res.RowsAffected)
	case errors.Is(err, gorm.ErrRecordNotFound):
		res := db.Create(&doc)
		if res.Error != nil {
			return fmt.Errorf("store: insert search doc: %w", res.Error)
		}
		return confirmKeywordDocument(db, doc, res.RowsAffected)
	default:
		return fmt.Errorf("store: lookup search doc: %w", err)
	}
}

func searchBody(th *Thread, msgs []Message) string {
	var b strings.Builder
	if g := strings.TrimSpace(th.Goal); g != "" {
		b.WriteString(g)
		b.WriteByte('\n')
	}
	for _, m := range msgs {
		if !indexableRole(m.Role) {
			continue
		}
		text := strings.TrimSpace(m.Content)
		if text == "" {
			continue
		}
		b.WriteString(text)
		b.WriteByte('\n')
	}
	return b.String()
}

func indexableRole(role string) bool {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "user", "assistant":
		return true
	default:
		return false
	}
}

func deleteSearchForThread(tx *gorm.DB, id string) error {
	if err := tx.Where("thread_id = ?", id).Delete(&searchDoc{}).Error; err != nil {
		return err
	}
	return tx.Where("thread_id = ?", id).Delete(&SearchChunk{}).Error
}

// ListThreadIDs is every live conversation, for a search backfill.
func (s *Store) ListThreadIDs() ([]string, error) {
	var ids []string
	err := s.db.Model(&Thread{}).Where("archived = ?", false).Pluck("id", &ids).Error
	if err != nil {
		return nil, fmt.Errorf("store: list thread ids: %w", err)
	}
	return ids, nil
}

// DeleteSearchChunksNotIn drops stale passages after a rewind or compact.
func (s *Store) DeleteSearchChunksNotIn(threadID, model string, keep []string) error {
	return deleteSearchChunksNotIn(s.db, threadID, model, keep)
}

func deleteSearchChunksNotIn(db *gorm.DB, threadID, model string, keep []string) error {
	q := db.Where("thread_id = ? AND model = ?", threadID, model)
	if len(keep) > 0 {
		q = q.Where("chunk_key NOT IN ?", keep)
	}
	return q.Delete(&SearchChunk{}).Error
}

// DeleteSearchChunksNotModel drops vectors from a previous embedding pin.
func (s *Store) DeleteSearchChunksNotModel(model string) error {
	return s.db.Where("model <> ?", model).Delete(&SearchChunk{}).Error
}

// SearchThreads ranks conversations by keyword. FTS5 handles substring-y
// latin and long CJK; queries shorter than three runes fall back to LIKE so
// a two-character CJK needle still hits. Archived rows stay out.
func (s *Store) SearchThreads(query string, limit int) ([]ThreadSearchHit, error) {
	return s.SearchThreadsContext(context.Background(), query, limit)
}

// SearchThreadsContext ties keyword index reads to the requesting client.
func (s *Store) SearchThreadsContext(ctx context.Context, query string, limit int) ([]ThreadSearchHit, error) {
	q := searchNeedle(query)
	if q == "" {
		return nil, nil
	}
	limit = clampSearchLimit(limit)

	seen := map[string]bool{}
	var out []ThreadSearchHit

	if utf8.RuneCountInString(q) >= ftsMinRunes {
		ftsHits, err := s.searchFTS(ctx, q, limit)
		if err != nil {
			return nil, err
		}
		for _, h := range ftsHits {
			if seen[h.ThreadID] {
				continue
			}
			seen[h.ThreadID] = true
			out = append(out, h)
		}
	}
	if len(out) < limit {
		exclude := make([]string, 0, len(out))
		for _, hit := range out {
			exclude = append(exclude, hit.ThreadID)
		}
		likeHits, err := s.searchLike(ctx, q, limit-len(out), exclude)
		if err != nil {
			return nil, err
		}
		out = append(out, likeHits...)
	}
	return out, nil
}

type ftsRow struct {
	ThreadID string
	Title    string
	Snippet  string
}

func (s *Store) searchFTS(ctx context.Context, q string, limit int) ([]ThreadSearchHit, error) {
	var rows []ftsRow
	err := s.db.WithContext(ctx).Raw(`
		SELECT d.thread_id AS thread_id, t.title AS title,
			snippet(thread_fts, 1, '', '', '…', ?) AS snippet
		FROM thread_fts
		JOIN search_docs d ON d.id = thread_fts.rowid
		JOIN threads t ON t.id = d.thread_id
		WHERE thread_fts MATCH ? AND t.archived = ?
		AND NOT EXISTS (SELECT 1 FROM search_pending p WHERE p.thread_id=d.thread_id)
		ORDER BY bm25(thread_fts)
		LIMIT ?`, ftsSnippetTokens, ftsPhrase(q), false, limit).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("store: fts search: %w", err)
	}
	out := make([]ThreadSearchHit, 0, len(rows))
	for _, r := range rows {
		snip := strings.TrimSpace(r.Snippet)
		if snip == "" {
			snip = r.Title
		}
		out = append(out, ThreadSearchHit{ThreadID: r.ThreadID, Title: r.Title, Snippet: snip})
	}
	return out, nil
}

type likeRow struct {
	ThreadID string
	Title    string
	Body     string
}

func (s *Store) searchLike(ctx context.Context, q string, limit int, exclude []string) ([]ThreadSearchHit, error) {
	pat := "%" + likeEscape(q) + "%"
	var rows []likeRow
	query := s.db.WithContext(ctx).Table("search_docs d").
		Select("d.thread_id, t.title, d.body").
		Joins("JOIN threads t ON t.id = d.thread_id").
		Where("NOT EXISTS (SELECT 1 FROM search_pending p WHERE p.thread_id=d.thread_id)").
		Where(`t.archived = ? AND (d.title LIKE ? ESCAPE '\' OR d.body LIKE ? ESCAPE '\')`, false, pat, pat)
	if len(exclude) > 0 {
		query = query.Where("d.thread_id NOT IN ?", exclude)
	}
	err := query.Order("t.last_active_at DESC").Limit(limit).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("store: like search: %w", err)
	}
	out := make([]ThreadSearchHit, 0, len(rows))
	for _, r := range rows {
		out = append(out, ThreadSearchHit{
			ThreadID: r.ThreadID,
			Title:    r.Title,
			Snippet:  likeSnippet(r.Title, r.Body, q),
		})
	}
	return out, nil
}

func searchNeedle(q string) string {
	var b strings.Builder
	for _, r := range q {
		switch r {
		case '"', '*', '(', ')', '{', '}', ':', '^':
			b.WriteByte(' ')
		default:
			if r < 32 {
				continue
			}
			b.WriteRune(r)
		}
	}
	parts := strings.Fields(b.String())
	keep := make([]string, 0, len(parts))
	for _, p := range parts {
		switch strings.ToLower(p) {
		case "and", "or", "not", "near":
			continue
		default:
			keep = append(keep, p)
		}
	}
	return strings.Join(keep, " ")
}

func clampSearchLimit(n int) int {
	if n <= 0 {
		return defaultSearchLimit
	}
	if n > maxSearchLimit {
		return maxSearchLimit
	}
	return n
}

func ftsPhrase(q string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range q {
		switch r {
		case '"', '*', '(', ')', '{', '}', ':', '^':
			continue
		default:
			if r < 32 {
				continue
			}
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func likeEscape(q string) string {
	q = strings.ReplaceAll(q, `\`, `\\`)
	q = strings.ReplaceAll(q, `%`, `\%`)
	q = strings.ReplaceAll(q, `_`, `\_`)
	return q
}

func likeSnippet(title, body, q string) string {
	if snip, ok := runeWindow(body, q, snippetPadRunes); ok {
		return snip
	}
	if strings.Contains(strings.ToLower(title), strings.ToLower(q)) {
		return title
	}
	if body != "" {
		if clip, more := runeSlice(body, 0, snippetPadRunes*2); more {
			return clip + "…"
		}
		return body
	}
	return title
}

func runeWindow(text, needle string, pad int) (string, bool) {
	if text == "" || needle == "" {
		return "", false
	}
	lower := strings.ToLower(text)
	idx := strings.Index(lower, strings.ToLower(needle))
	if idx < 0 {
		return "", false
	}
	// Unicode lowercasing preserves rune positions but may change byte widths.
	prefix := utf8.RuneCountInString(lower[:idx])
	start := max(0, prefix-pad)
	end := prefix + utf8.RuneCountInString(needle) + pad
	out, more := runeSlice(text, start, end)
	if start > 0 {
		out = "…" + out
	}
	if more {
		out += "…"
	}
	return out, true
}

// runeSlice selects a short excerpt without allocating a rune array for the body.
func runeSlice(text string, start, end int) (snippet string, more bool) {
	first, count := 0, 0
	for offset := range text {
		if count == start {
			first = offset
		}
		if count == end {
			return text[first:offset], true
		}
		count++
	}
	return text[first:], false
}
