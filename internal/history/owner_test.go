package history

import (
	"bytes"
	"testing"
)

func TestBoundHistoryReaderRechecksItsConversationInEachSnapshot(t *testing.T) {
	for _, tc := range []struct{ name, thread, project, change string }{
		{"standalone moved", "standalone-thread", "", "UPDATE threads SET project_id='current' WHERE id='standalone-thread'"},
		{"project moved", "current-thread", "current", "UPDATE threads SET project_id='foreign' WHERE id='current-thread'"},
		{"project cleared", "current-thread", "current", "UPDATE threads SET project_id=NULL WHERE id='current-thread'"},
		{"deleted", "current-thread", "current", "DELETE FROM threads WHERE id='current-thread'"},
		{"missing source", "standalone-thread", "", "DROP TABLE threads"},
		{"replaced source", "standalone-thread", "", "DROP TABLE threads; CREATE VIEW threads AS SELECT 'standalone-thread' AS id, '' AS project_id"},
		{"replaced project", "current-thread", "current", "DROP TABLE projects; CREATE VIEW projects AS SELECT 'current' AS id"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path, db := projectScopeFixture(t)
			r := New(path)
			if tc.project != "" {
				r = NewProject(path, tc.project)
			}
			bound := r.ForThread(tc.thread)
			if rows, err := bound.Query(t.Context(), "SELECT id FROM threads", nil, 20000); err != nil || len(rows.Rows) == 0 {
				t.Fatalf("missing initial scope %v", err)
			}
			if _, err := db.Exec(tc.change); err != nil {
				t.Fatal(err)
			}
			for _, sql := range []string{"", "SELECT id FROM projects"} {
				out, err := bound.Query(t.Context(), sql, nil, 20000)
				if err == nil || len(out.Rows) != 0 || len(out.Schema) != 0 {
					t.Errorf("stale binding returned rows=%d schema=%d err=%v", len(out.Rows), len(out.Schema), err)
				}
			}
		})
	}
}

func TestBoundHistoryCannotBecomeGlobalThroughAnEmptyOwner(t *testing.T) {
	path, _ := projectScopeFixture(t)
	for _, id := range []string{"", "\x00", "never-created"} {
		if _, err := New(path).ForThread(id).Query(t.Context(), "SELECT 1", nil, 1024); err == nil {
			t.Errorf("owner %q accepted", id)
		}
	}
	if got, err := New(path).Query(t.Context(), "SELECT id FROM projects", nil, 1024); err != nil || got.RowCount != 2 {
		t.Fatalf("unbound inspection changed: %+v %v", got, err)
	}
}

func TestHistoryNeverReportsChangedTextAsOriginalUTF8(t *testing.T) {
	path, _ := projectScopeFixture(t)
	r := New(path)
	for _, statement := range []string{"SELECT CAST(x'80' AS TEXT)", "SELECT 'ok' AS original UNION ALL SELECT CAST(x'ffff' AS TEXT)", "SELECT 1 AS \"" + string([]byte{255}) + "\""} {
		if out, err := r.Query(t.Context(), statement, nil, 4096); err == nil || len(out.Rows) != 0 {
			t.Errorf("invalid text was represented as original: %+v, %v", out, err)
		}
	}
	out, err := r.Query(t.Context(), "SELECT '�', x'ffff'", nil, 4096)
	if err != nil || out.RowCount != 1 || out.Rows[0][0] != "�" || !bytes.Equal(out.Rows[0][1].([]byte), []byte{255, 255}) {
		t.Fatalf("lossless values rejected: %+v %v", out, err)
	}
}
