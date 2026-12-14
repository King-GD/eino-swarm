package backup

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
)

// Test failures at the actual snapshot statements, including zero-row DELETE.
type brokenIndexCopy struct {
	*sql.Conn
	failure string
}

func (q brokenIndexCopy) ExecContext(ctx context.Context, sqlText string, args ...any) (sql.Result, error) {
	if strings.HasPrefix(sqlText, q.failure) {
		return nil, errors.New("blocked index cleanup")
	}
	return q.Conn.ExecContext(ctx, sqlText, args...)
}
func (q brokenIndexCopy) QueryRowContext(ctx context.Context, sqlText string, args ...any) *sql.Row {
	if strings.HasPrefix(sqlText, q.failure) {
		return q.Conn.QueryRowContext(ctx, "SELECT missing_column FROM snap.search_docs")
	}
	return q.Conn.QueryRowContext(ctx, sqlText, args...)
}
func (q brokenIndexCopy) QueryContext(ctx context.Context, sqlText string, args ...any) (*sql.Rows, error) {
	if strings.HasPrefix(sqlText, q.failure) {
		return nil, errors.New("missing index schema")
	}
	return q.Conn.QueryContext(ctx, sqlText, args...)
}

func TestBackupRefusesIncompleteKeywordCleanup(t *testing.T) {
	ctx := t.Context()
	db := rawSQLite(t)
	c, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := stripLocalIndexes(ctx, c, "main"); err == nil {
		t.Fatal("cleaned live data")
	}
	if err := stripLocalIndexes(ctx, c, "snap"); err == nil {
		t.Fatal("accepted a missing snapshot")
	}
	for _, stmt := range []string{
		"ATTACH DATABASE ':memory:' AS snap", "CREATE TABLE snap.search_pending(thread_id TEXT)", "CREATE TABLE snap.search_docs(thread_id TEXT)",
		"INSERT INTO snap.search_pending VALUES('example')", "INSERT INTO snap.search_docs VALUES('example')",
		"CREATE TRIGGER snap.search_pending_skip BEFORE DELETE ON search_docs BEGIN SELECT RAISE(IGNORE); END",
	} {
		if _, err := c.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := stripLocalIndexes(ctx, c, "snap"); err == nil || !strings.Contains(err.Error(), "retained pending") {
		t.Fatalf("missing residual guard: %v", err)
	}
	if _, err := c.ExecContext(ctx, "DROP TRIGGER snap.search_pending_skip"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ExecContext(ctx, "CREATE TRIGGER snap.search_pending_sample AFTER INSERT ON search_docs BEGIN SELECT 1; END"); err != nil {
		t.Fatal(err)
	}
	for _, prefix := range []string{"DELETE FROM snap.search_docs", "SELECT count(*) FROM snap.search_docs", "SELECT name FROM snap", "DROP TRIGGER", "DROP TABLE"} {
		if err := stripLocalIndexes(ctx, brokenIndexCopy{c, prefix}, "snap"); err == nil {
			t.Errorf("did not refuse failed %s", prefix)
		}
	}
	if err := stripLocalIndexes(ctx, c, "snap"); err != nil {
		t.Fatal(err)
	}
}
