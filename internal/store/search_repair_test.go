package store

import (
	"path/filepath"
	"strings"
	"testing"

	"gorm.io/gorm"
)

func keywordFixture(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "keyword.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	withThreads(t, s, "first", "second", "unchanged")
	for _, id := range []string{"first", "second", "unchanged"} {
		if err := s.AppendMessages(id, "", []Message{{Role: "user", Content: "needle-" + id + " 茶园"}}); err != nil {
			t.Fatal(err)
		}
	}
	return s, path
}

func reopenKeywords(t *testing.T, s *Store, path string) *Store {
	t.Helper()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	next, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = next.Close() })
	return next
}

func requireKeywordFTS(t *testing.T, s *Store, word string, want int) {
	t.Helper()
	var n int
	if err := s.db.Raw("SELECT COUNT(*) FROM thread_fts WHERE thread_fts MATCH ?", ftsPhrase(word)).Scan(&n).Error; err != nil || n != want {
		t.Errorf("MATCH %q rows=%d want=%d error=%v", word, n, want, err)
	}
}

func TestKeywordRepairResumesAPartialRebuildWithoutRewritingOtherDocuments(t *testing.T) {
	s, path := keywordFixture(t)
	for _, sql := range []string{
		"DELETE FROM search_docs WHERE thread_id <> 'unchanged'",
		"CREATE TRIGGER stop_rebuild BEFORE INSERT ON search_docs WHEN NEW.thread_id='second' BEGIN SELECT RAISE(ABORT,'projection blocked'); END",
		"CREATE TRIGGER preserve_doc BEFORE UPDATE ON search_docs WHEN OLD.thread_id='unchanged' BEGIN SELECT RAISE(ABORT,'unexpected refresh'); END",
	} {
		if err := s.db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := s.ensureSearch(); err == nil || !strings.Contains(err.Error(), "projection blocked") {
		t.Errorf("partial migration missed a failed document: %v", err)
	}
	if err := s.db.Exec("DROP TRIGGER stop_rebuild").Error; err != nil {
		t.Fatal(err)
	}
	got := reopenKeywords(t, s, path)
	for _, id := range []string{"first", "second", "unchanged"} {
		requireKeywordFTS(t, got, "needle-"+id, 1)
	}
}

func TestKeywordRepairReinstallsIndividualHooksWithExistingFTSContent(t *testing.T) {
	for _, hook := range []string{"ai", "ad", "au"} {
		t.Run(hook, func(t *testing.T) {
			s, path := keywordFixture(t)
			if err := s.db.Exec("DROP TRIGGER search_docs_" + hook).Error; err != nil {
				t.Fatal(err)
			}
			got := reopenKeywords(t, s, path)
			if err := got.CreateThread(&Thread{ID: "added", Title: "added-origin"}); err != nil {
				t.Fatal(err)
			}
			if err := got.UpdateThread("first", map[string]any{"title": "renamed-later"}); err != nil {
				t.Fatal(err)
			}
			if err := got.DeleteThread("second"); err != nil {
				t.Fatal(err)
			}
			requireKeywordFTS(t, got, "added-origin", 1)
			requireKeywordFTS(t, got, "renamed-later", 1)
			requireKeywordFTS(t, got, "needle-second", 0)
		})
	}
}

func TestKeywordRepairRollsBackSkippedOrAlteredDocumentsAfterSourceCommit(t *testing.T) {
	for _, tc := range []struct{ name, sql string }{
		{"ignored", "BEFORE UPDATE ON search_docs BEGIN SELECT RAISE(IGNORE); END"},
		{"changed", "AFTER UPDATE ON search_docs WHEN NEW.body LIKE '%replacement%' BEGIN UPDATE search_docs SET body='changed' WHERE id=NEW.id; END"},
		{"unavailable", "BEFORE UPDATE ON search_docs BEGIN SELECT RAISE(ABORT,'unavailable'); END"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, path := keywordFixture(t)
			if err := s.db.Exec("CREATE TRIGGER fail_update " + tc.sql).Error; err != nil {
				t.Fatal(err)
			}
			if err := s.db.Exec("UPDATE messages SET content='replacement' WHERE thread_id='first'").Error; err != nil {
				t.Fatal(err)
			}
			if err := s.IndexThread("first"); err == nil {
				t.Error("unconfirmed index reported success")
			}
			for _, q := range []string{"needle-first", "茶园"} {
				hits, err := s.SearchThreads(q, 10)
				if err != nil {
					t.Fatal(err)
				}
				for _, hit := range hits {
					if hit.ThreadID == "first" {
						t.Errorf("stale result for %q", q)
					}
				}
			}
			requireKeywordFTS(t, s, "needle-first", 1)
			if err := s.db.Exec("DROP TRIGGER fail_update").Error; err != nil {
				t.Fatal(err)
			}
			got := reopenKeywords(t, s, path)
			requireKeywordFTS(t, got, "replacement", 1)
			requireKeywordFTS(t, got, "needle-first", 0)
		})
	}
}

// A second writer changes the message between projection reads and publication.
// An old reader must not stamp that edit complete.
func TestKeywordRepairNeverAcknowledgesAnInterveningMessage(t *testing.T) {
	s, path := keywordFixture(t)
	writer, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	edited := false
	if err := s.db.Callback().Query().After("gorm:query").Register("search:race", func(db *gorm.DB) {
		if edited || !strings.HasPrefix(db.Statement.Table, "messages") {
			return
		}
		edited = true
		if err := writer.db.Exec("UPDATE messages SET content='newest-version' WHERE thread_id='first'").Error; err != nil {
			t.Fatal(err)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.IndexThread("first"); !edited || err == nil {
		t.Errorf("old read accepted: edit=%t err=%v", edited, err)
	}
	if err := s.IndexThread("first"); err != nil {
		t.Fatal(err)
	}
	requireKeywordFTS(t, s, "newest-version", 1)
}
