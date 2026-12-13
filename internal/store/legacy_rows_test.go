package store

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestLegacyDeletionPreservesOtherOwnersAndRollsBackOnResidue(t *testing.T) {
	for _, scope := range []string{"thread", "project", "emptyProject"} {
		for _, fault := range []string{"none", "ignore", "reinsert", "error", "owner", "retained"} {
			t.Run(scope+"/"+fault, func(t *testing.T) {
				database := openTestStore(t)
				project := &Project{Name: "Current"}
				if err := database.CreateProject(project); err != nil {
					t.Fatal(err)
				}
				thread := &Thread{ProjectID: project.ID}
				if scope != "emptyProject" {
					if err := database.CreateThread(thread); err != nil {
						t.Fatal(err)
					}
				}
				exec := func(query string, args ...any) {
					t.Helper()
					if err := database.db.Exec(query, args...).Error; err != nil {
						t.Fatal(err)
					}
				}
				exec(`CREATE TABLE nuwa_nodes (project_id TEXT, thread_id TEXT)`)
				exec(`INSERT INTO nuwa_nodes VALUES (?, ''), ('other', 'neighbor')`, project.ID)
				if thread.ID != "" {
					exec(`INSERT INTO nuwa_nodes VALUES ('former', ?)`, thread.ID)
				}
				exec(`CREATE TABLE project_wiki_builds (project_id TEXT)`)
				exec(`INSERT INTO project_wiki_builds VALUES (?), ('other')`, project.ID)
				legacy, parent, values := "project_wiki_builds", "projects", "OLD.id"
				if scope == "thread" {
					legacy, parent, values = "nuwa_nodes", "threads", "'former', OLD.id"
				}
				switch fault {
				case "ignore":
					exec(`CREATE TRIGGER refuse BEFORE DELETE ON ` + legacy + ` BEGIN SELECT RAISE(IGNORE); END`)
				case "error":
					exec(`CREATE TRIGGER refuse BEFORE DELETE ON ` + legacy + ` BEGIN SELECT RAISE(ABORT, 'refused'); END`)
				case "owner":
					exec(`CREATE TRIGGER refuse BEFORE DELETE ON ` + parent + ` BEGIN SELECT RAISE(ABORT, 'owner refused'); END`)
				case "retained":
					exec(`CREATE TRIGGER refuse BEFORE DELETE ON ` + parent + ` BEGIN SELECT RAISE(IGNORE); END`)
				case "reinsert":
					exec(`CREATE TRIGGER recreate AFTER DELETE ON ` + parent + ` BEGIN INSERT INTO ` + legacy + ` VALUES (` + values + `); END`)
				}
				var err error
				if scope == "thread" {
					err = database.DeleteThread(thread.ID)
				} else {
					err = database.DeleteProject(project.ID)
				}
				cause := legacy
				if fault == "owner" {
					cause = "owner refused"
				} else if fault == "retained" {
					cause = parent
				}
				if fault == "none" && err != nil || fault != "none" && (err == nil || !strings.Contains(err.Error(), cause)) {
					t.Errorf("delete failure=%v, fault=%s", err, fault)
				}
				check := func(table, predicate string, arg any, want bool) {
					t.Helper()
					var count int64
					if err := database.db.Table(table).Where(predicate, arg).Count(&count).Error; err != nil || count > 1 || (count == 1) != want {
						t.Errorf("%s %s count=%d want present=%t err=%v", table, predicate, count, want, err)
					}
				}
				keepProject := scope == "thread" || fault != "none"
				check("projects", "id = ?", project.ID, keepProject)
				check("project_wiki_builds", "project_id = ?", project.ID, keepProject)
				check("nuwa_nodes", "project_id = ?", project.ID, keepProject)
				check("nuwa_nodes", "thread_id = ?", "neighbor", true)
				check("project_wiki_builds", "project_id = ?", "other", true)
				if thread.ID != "" {
					check("threads", "id = ?", thread.ID, fault != "none")
					check("nuwa_nodes", "thread_id = ?", thread.ID, fault != "none")
				}
			})
		}
	}
}

func TestLegacyDeletionCannotTreatFailedReadsAsAbsentRows(t *testing.T) {
	database := openTestStore(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := deleteLegacyRows(database.db.WithContext(ctx), "project", nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("failed table lookup: %v", err)
	}
	checks := []deletionCheck{{table: "nuwa_nodes", predicate: "thread_id = ?", args: []any{"missing"}}}
	if err := verifyDeletion(database.db, checks); err == nil || !strings.Contains(err.Error(), "nuwa_nodes") {
		t.Fatalf("missing table after deletion: %v", err)
	}
}
