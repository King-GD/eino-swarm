package store

import (
	"path/filepath"
	"strings"
	"testing"
)

const firstKeyword = "start-proof"
const lastKeyword = "late-proof"

func TestKeywordSearchFindsBothEndsOfLongConversation(t *testing.T) {
	s := open(t)
	thread, _ := saveLongSearchConversation(t, s)
	assertLongSearchResults(t, s, thread.ID)
}

func TestShortKeywordGetsTheLateExcerptAfterUnicodeCaseFolding(t *testing.T) {
	s := open(t)
	thread := &Thread{Title: "Mixed script history"}
	if err := s.CreateThread(thread); err != nil {
		t.Fatal(err)
	}
	// Lowercasing this letter changes its UTF-8 width. LIKE must still
	// select original bytes around the later two-rune match.
	prefix := strings.Repeat("Ⱥ", 210_000)
	if err := s.AppendMessages(thread.ID, "", []Message{
		{Role: "user", Content: prefix},
		{Role: "assistant", Content: "在这里确认。"},
	}); err != nil {
		t.Fatal(err)
	}
	hits, err := s.SearchThreads("确认", 10)
	if err != nil || len(hits) != 1 || hits[0].ThreadID != thread.ID || !strings.Contains(hits[0].Snippet, "在这里确认。") {
		t.Fatalf("short query must show the original later excerpt: %v, %v", hits, err)
	}
}

func TestOpeningAnOldDatabaseRepairsOnlyTruncatedKeywordDocuments(t *testing.T) {
	path := filepath.Join(t.TempDir(), "zwai.db")
	original, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = original.Close() })
	thread, oldBody := saveLongSearchConversation(t, original)
	short := &Thread{ID: "th_short_document", Title: "Short existing conversation"}
	if err := original.CreateThread(short); err != nil {
		t.Fatal(err)
	}
	if err := original.db.Exec("UPDATE search_docs SET body=? WHERE thread_id=?", oldBody, thread.ID).Error; err != nil {
		t.Fatal(err)
	}
	if original.db.Migrator().HasColumn("search_docs", "body_complete") {
		// Use the previous on-disk schema with its real FTS triggers.
		if err := original.db.Exec("ALTER TABLE search_docs DROP COLUMN body_complete").Error; err != nil {
			t.Fatal(err)
		}
	}
	if hits, err := original.SearchThreads(lastKeyword, 10); err != nil || len(hits) != 0 {
		t.Fatalf("the legacy fixture still finds excluded history: %v, %v", hits, err)
	}
	if err := original.db.Exec(`CREATE TRIGGER short_doc_must_stay
		BEFORE UPDATE ON search_docs WHEN old.thread_id = 'th_short_document'
		BEGIN SELECT RAISE(ABORT, 'unnecessary short-document rebuild'); END`).Error; err != nil {
		t.Fatal(err)
	}
	if err := original.Close(); err != nil {
		t.Fatal(err)
	}

	upgraded, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = upgraded.Close() })
	assertLongSearchResults(t, upgraded, thread.ID)
	if err := upgraded.db.Exec(`CREATE TRIGGER completed_docs_must_stay
		BEFORE UPDATE ON search_docs
		BEGIN SELECT RAISE(ABORT, 'repeated search backfill'); END`).Error; err != nil {
		t.Fatal(err)
	}
	if err := upgraded.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	assertLongSearchResults(t, reopened, thread.ID)
}

func TestTruncatedIndexRepairCanRetryAFailedWrite(t *testing.T) {
	s := open(t)
	thread, oldBody := saveLongSearchConversation(t, s)
	if err := s.db.Exec("UPDATE search_docs SET body=?, body_complete=false WHERE thread_id=?", oldBody, thread.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.db.Exec(`CREATE TRIGGER block_keyword_repair
		AFTER UPDATE ON search_docs WHEN new.body_complete
		BEGIN SELECT RAISE(ABORT, 'keyword repair unavailable'); END`).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.repairTruncatedSearchDocs(); err == nil || !strings.Contains(err.Error(), "keyword repair unavailable") {
		t.Fatalf("the repair did not preserve the storage failure: %v", err)
	}
	var doc searchDoc
	if err := s.db.Where("thread_id = ?", thread.ID).First(&doc).Error; err != nil || doc.BodyComplete || doc.Body != oldBody {
		t.Fatalf("failed repair advanced its completion marker or body: %v, complete=%v", err, doc.BodyComplete)
	}
	if hits, err := s.SearchThreads(lastKeyword, 10); err != nil || len(hits) != 0 {
		t.Fatalf("failed repair left the FTS index ahead of the stored document: %v, %v", hits, err)
	}
	if err := s.db.Exec("DROP TRIGGER block_keyword_repair").Error; err != nil {
		t.Fatal(err)
	}
	if err := s.repairTruncatedSearchDocs(); err != nil {
		t.Fatal(err)
	}
	assertLongSearchResults(t, s, thread.ID)
}

func saveLongSearchConversation(t *testing.T, s *Store) (*Thread, string) {
	t.Helper()
	thread := &Thread{Title: "Project history", Goal: "goal-witness"}
	if err := s.CreateThread(thread); err != nil {
		t.Fatal(err)
	}
	turn := &Turn{ThreadID: thread.ID, Status: TurnDone}
	if err := s.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	// Cross the old 200,000-rune boundary before the later answer.
	prefix := firstKeyword + " " + strings.Repeat("内容", 100_001)
	if err := s.AppendMessages(thread.ID, turn.ID, []Message{
		{Role: "user", Content: prefix},
		{Role: "assistant", Content: lastKeyword + " records a later decision 确认."},
		{Role: "tool", Content: "tool-only-witness"},
	}); err != nil {
		t.Fatal(err)
	}
	return thread, thread.Goal + "\n" + prefix + "\n"
}

func assertLongSearchResults(t *testing.T, s *Store, threadID string) {
	t.Helper()
	for _, query := range []string{lastKeyword, firstKeyword, "确认", "goal-witness"} {
		hits, err := s.SearchThreads(query, 10)
		if err != nil || len(hits) != 1 || hits[0].ThreadID != threadID || !strings.Contains(hits[0].Snippet, query) {
			t.Fatalf("keyword %q must find the original conversation and excerpt: %+v, %v", query, hits, err)
		}
	}
	var ftsMatches int
	err := s.db.Raw("SELECT count(*) FROM thread_fts WHERE thread_fts MATCH ?", ftsPhrase(lastKeyword)).Scan(&ftsMatches).Error
	if err != nil || ftsMatches != 1 {
		t.Fatalf("the later text must arrive in the real FTS index: matches=%d, %v", ftsMatches, err)
	}
	if hits, err := s.SearchThreads("tool-only-witness", 10); err != nil || len(hits) != 0 {
		t.Fatalf("tool data entered keyword search: %+v, %v", hits, err)
	}
}
