package store

import (
	"errors"
	"strings"
	"testing"

	"gorm.io/gorm"
)

func TestKeywordRepairInstallationCanResumeAfterFailedRebuild(t *testing.T) {
	s, path := keywordFixture(t)
	for _, stmt := range []string{
		"DROP TRIGGER search_docs_ai", "DROP TRIGGER search_docs_ad", "DROP TRIGGER search_docs_au", "DROP TABLE thread_fts",
	} {
		if err := s.db.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	blocked := errors.New("unavailable FTS rebuild")
	if err := s.db.Callback().Raw().Before("gorm:raw").Register("keyword:rebuild", func(tx *gorm.DB) {
		if strings.Contains(tx.Statement.SQL.String(), "VALUES('rebuild')") {
			_ = tx.AddError(blocked)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.ensureSearch(); !errors.Is(err, blocked) {
		t.Fatalf("no FTS refusal: %v", err)
	}
	var n int
	if err := s.db.Raw("SELECT count(*) FROM sqlite_master WHERE name='thread_fts' OR name LIKE 'search_docs_a_'").Scan(&n).Error; err != nil || n != 0 {
		t.Fatalf("partial FTS schema created: n=%d err=%v", n, err)
	}
	got := reopenKeywords(t, s, path)
	requireKeywordFTS(t, got, "needle-first", 1)
}

func TestKeywordRepairRollbackKeepsTheOnlyPendingWork(t *testing.T) {
	for _, failure := range []string{"IGNORE", "ABORT,'cannot clear'"} {
		s, path := keywordFixture(t)
		for _, stmt := range []string{
			"UPDATE threads SET goal='new-goal' WHERE id='first'",
			"CREATE TRIGGER fail_clear BEFORE DELETE ON search_pending BEGIN SELECT RAISE(" + failure + "); END",
		} {
			if err := s.db.Exec(stmt).Error; err != nil {
				t.Fatal(err)
			}
		}
		if err := s.IndexThread("first"); err == nil {
			t.Fatal("unconfirmed repair accepted")
		}
		requireKeywordFTS(t, s, "new-goal", 0)
		if err := s.db.Exec("DROP TRIGGER fail_clear").Error; err != nil {
			t.Fatal(err)
		}
		got := reopenKeywords(t, s, path)
		requireKeywordFTS(t, got, "new-goal", 1)
	}
}

func TestKeywordRepairDoesNotIgnoreChunkCleanupFailure(t *testing.T) {
	s := open(t)
	blocked := errors.New("cannot remove orphaned passages")
	if err := s.db.Callback().Delete().Before("gorm:delete").Register("keyword:cleanup", func(tx *gorm.DB) {
		if tx.Statement.Table == "search_chunks" {
			_ = tx.AddError(blocked)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.ensureSearch(); !errors.Is(err, blocked) {
		t.Fatalf("missing cleanup error: %v", err)
	}
}

func TestKeywordRepairRejectsMissingRepairInputs(t *testing.T) {
	s := open(t)
	if err := s.db.Exec("DROP TABLE search_pending").Error; err != nil {
		t.Fatal(err)
	}
	if err := s.repairTruncatedSearchDocs(); err == nil {
		t.Error("incomplete projection lookup reported success")
	}
	if err := s.db.Exec("CREATE TABLE search_pending(wrong TEXT)").Error; err != nil {
		t.Fatal(err)
	}
	if err := s.ensureSearch(); err == nil {
		t.Fatal("broken repair queue reported success")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	for _, op := range []func() error{
		s.ensureSearch, func() error { return ensureThreadFTS(s.db) },
	} {
		if err := op(); err == nil {
			t.Fatal("reported success on a closed database")
		}
	}
}

func TestKeywordRepairRejectedInsertOrVerificationLeavesNoPublishedDocument(t *testing.T) {
	for _, action := range []string{"skip", "read"} {
		s, _ := keywordFixture(t)
		if err := s.db.Exec("DELETE FROM search_docs WHERE thread_id='first'").Error; err != nil {
			t.Fatal(err)
		}
		if action == "skip" {
			if err := s.db.Exec("CREATE TRIGGER no_doc BEFORE INSERT ON search_docs BEGIN SELECT RAISE(IGNORE); END").Error; err != nil {
				t.Fatal(err)
			}
		} else if err := s.db.Callback().Row().Before("gorm:row").Register("keyword:verify", func(tx *gorm.DB) {
			if strings.Contains(tx.Statement.SQL.String(), "SELECT EXISTS (") {
				_ = tx.AddError(errors.New("read failed"))
			}
		}); err != nil {
			t.Fatal(err)
		}
		if err := s.IndexThread("first"); err == nil {
			t.Fatal("incomplete document reported success")
		}
		requireKeywordFTS(t, s, "needle-first", 0)
	}
}
