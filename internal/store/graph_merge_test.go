package store

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"gorm.io/gorm"
)

func TestTaskGraphMergeKeepsTheTaskAndCombinesProjectFindings(t *testing.T) {
	f := newGraphFixture(t, true)
	ctx := t.Context()
	readProject := func() GraphView {
		t.Helper()
		view, err := f.s.ReadGraph(ctx, f.project, GraphQuery{All: true})
		if err != nil {
			t.Fatal(err)
		}
		return view
	}
	merge := func(threadID string, revision int64, changed bool) {
		t.Helper()
		got, err := f.s.MergeTaskGraph(ctx, threadID, f.project)
		if err != nil || got != (GraphMergeResult{OwnerID: f.project, Revision: revision, Changed: changed}) {
			t.Fatalf("merge=%+v err=%v", got, err)
		}
	}
	merge(f.thread.ID, 0, false)

	other, otherTurn := f.newTurn()
	_, _, err := f.s.ApplyGraph(ctx, f.caller(other, otherTurn, "manager"), graph.Batch{
		Subjects: []graph.SubjectInput{{Kind: "repo", Attrs: map[string]any{"path": "example/app", "note": "project note"}}},
		Todos:    []graph.TodoInput{{Title: "Earlier project finding"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	merge(other.ID, 1, true)
	older := readProject()
	recorded := f.apply(graph.Batch{
		Evidence: []graph.Evidence{f.event(f.thread, f.turn, "evidence")},
		Subjects: []graph.SubjectInput{
			{Ref: "app", Kind: "repo", Attrs: map[string]any{"path": "example/app", "note": "task note", "vcs": "git"}},
			{Ref: "addr", Kind: "ip", Attrs: map[string]any{"ip": "192.0.2.1"}, Status: graph.StatusConfirmed},
		},
		Links: []graph.LinkInput{{From: "app", To: "addr", Rel: "hosted_on"}},
		Todos: []graph.TodoInput{
			{Ref: "done", Title: "Find the host", About: "addr", Status: graph.TodoDone},
			{Ref: "next", Title: "Review the repository", About: "app"},
		},
	})
	task := f.read(GraphQuery{All: true})
	merge(f.thread.ID, 2, true)
	merge(f.thread.ID, 2, false)
	project := readProject()
	if len(project.Subjects) != 2 || len(project.Links) != 1 || len(project.Todos) != 3 {
		t.Fatalf("project graph: %+v", project)
	}
	projectApp, projectIP := project.Subjects[0], project.Subjects[1]
	if projectApp.Kind == "ip" {
		projectApp, projectIP = projectIP, projectApp
	}
	done, next := project.Todos[1], project.Todos[2]
	link := project.Links[0]
	if projectApp.ID != older.Subjects[0].ID || projectApp.Attrs["note"] != "project note" || projectApp.Attrs["vcs"] != "git" ||
		projectIP.ID == recorded.Subjects[1].ID || projectIP.Status != graph.StatusConfirmed || len(projectIP.Evidence) != 1 ||
		projectIP.Evidence[0].ThreadID != f.thread.ID || projectIP.FoundByTodo != done.ID ||
		link.FromID != projectApp.ID || link.ToID != projectIP.ID || link.FoundByTodo != done.ID ||
		link.ID == recorded.Links[0].ID || done.ID == recorded.Todos[0].ID || done.About != projectIP.ID || done.Status != graph.TodoDone ||
		next.About != projectApp.ID || next.Position != 2 {
		t.Fatalf("deduplication or copied references were lost: %+v", project)
	}
	if got := f.read(GraphQuery{All: true}); !reflect.DeepEqual(got, task) {
		t.Fatalf("merge changed the source: %+v", got)
	}

	f.apply(graph.Batch{Todos: []graph.TodoInput{
		{ID: recorded.Todos[1].ID, Version: recorded.Todos[1].Version, Status: graph.TodoDoing},
		{Title: "Record a later finding"},
	}})
	merge(f.thread.ID, 3, true)
	project = readProject()
	if len(project.Todos) != 4 || project.Todos[2].ID != next.ID || project.Todos[2].Status != graph.TodoDoing ||
		project.Todos[2].Position != next.Position || project.Todos[3].Position != 3 || len(project.Links) != 1 {
		t.Fatalf("re-merge duplicated rows or missed a newer to-do: %+v", project)
	}

	if err := f.s.ClearGraph(ctx, f.caller(f.thread, f.turn, "manager")); err != nil {
		t.Fatal(err)
	}
	merge(f.thread.ID, 3, false)
	if got := readProject(); !reflect.DeepEqual(got, project) {
		t.Fatalf("clearing a task changed the project copy: %+v", got)
	}
}

// Historical project graphs already had rows and tool receipts of their own.
// They must remain accessible without becoming a task's graph or receipt.
func TestLegacyProjectGraphStaysAtProjectScope(t *testing.T) {
	f := newGraphFixture(t, true)
	ctx := t.Context()
	caller := f.caller(f.thread, f.turn, "manager")
	batch := graph.Batch{Todos: []graph.TodoInput{{Title: "Earlier shared work"}}}
	caller.ReceiptKey, caller.ReceiptHash = "legacy-project-tool-call", "same-body"
	if _, _, err := f.s.ApplyGraph(ctx, caller, batch); err != nil {
		t.Fatal(err)
	}
	for _, table := range []any{&GraphTodo{}, &GraphRevision{}} {
		if err := f.s.DB().Model(table).Where("owner_id = ?", f.thread.ID).UpdateColumn("owner_id", f.project).Error; err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := f.s.ApplyGraph(ctx, caller, batch); !errors.Is(err, graph.ErrConflict) {
		t.Fatalf("older project receipt was replayed in a task: %v", err)
	}
	if task := f.read(GraphQuery{All: true}); task.Revision != 0 || len(task.Todos) > 0 {
		t.Fatalf("historical project rows appeared in a task: %+v", task)
	}
	project, err := f.s.ReadGraph(ctx, f.project, GraphQuery{All: true})
	if err != nil || project.Revision != 1 || len(project.Todos) != 1 || project.Todos[0].Title != "Earlier shared work" {
		t.Fatalf("historical project graph missing: %+v %v", project, err)
	}
}

func TestProjectMergePreservesAttributesAddedAcrossSeveralLinkWrites(t *testing.T) {
	f := newGraphFixture(t, true)
	firstAttrs := map[string]any{}
	for i := range graph.MaxLinkAttrs {
		firstAttrs[fmt.Sprintf("observation_%d", i)] = "kept"
	}
	batch := graph.Batch{
		Subjects: []graph.SubjectInput{
			{Ref: "ip", Kind: "ip", Attrs: map[string]any{"ip": "192.0.2.1"}},
			{Ref: "domain", Kind: "domain", Attrs: map[string]any{"domain": "example.test"}},
		},
		Links: []graph.LinkInput{{From: "domain", To: "ip", Rel: "resolves", Attrs: firstAttrs}},
	}
	first := f.apply(batch)
	f.apply(graph.Batch{Links: []graph.LinkInput{{
		From: first.Subjects[1].ID, To: first.Subjects[0].ID, Rel: "resolves", Attrs: map[string]any{"later": "also kept"},
	}}})

	type reply struct {
		result GraphMergeResult
		err    error
	}
	replies := make(chan reply, 2)
	for range cap(replies) {
		go func() {
			result, err := f.s.MergeTaskGraph(t.Context(), f.thread.ID, f.project)
			replies <- reply{result: result, err: err}
		}()
	}
	changed := 0
	for range cap(replies) {
		got := <-replies
		if got.err != nil || got.result.Revision != 1 {
			t.Errorf("concurrent merge = %+v %v", got.result, got.err)
		}
		if got.result.Changed {
			changed++
		}
	}
	project, err := f.s.ReadGraph(t.Context(), f.project, GraphQuery{All: true})
	if err != nil || changed != 1 || len(project.Links) != 1 || len(project.Links[0].Attrs) != graph.MaxLinkAttrs+1 ||
		project.Links[0].Attrs["later"] != "also kept" {
		t.Fatalf("concurrent merge lost link attributes or duplicated writes: %+v changed=%d err=%v", project, changed, err)
	}
}

func TestTaskGraphMergeRejectsStaleDestinationsAndRollsBackOnFailure(t *testing.T) {
	f := newGraphFixture(t, true)
	ctx := t.Context()
	f.apply(graph.Batch{
		Subjects: []graph.SubjectInput{ip("192.0.2.1")},
		Todos:    []graph.TodoInput{{Title: "Review evidence"}},
	})
	if _, err := f.s.MergeTaskGraph(ctx, f.thread.ID, ""); !errors.Is(err, graph.ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := f.s.MergeTaskGraph(ctx, "th_missing", f.project); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := f.s.MergeTaskGraph(ctx, f.thread.ID, "pj_old"); !errors.Is(err, graph.ErrConflict) {
		t.Fatal(err)
	}
	failing := newFailingTable(f.s)
	for _, table := range []string{"threads", "projects", "graph_revisions", "graph_subjects", "graph_todos", "graph_links", "graph_subject_keys"} {
		restore := failing.on(table)
		_, err := f.s.MergeTaskGraph(ctx, f.thread.ID, f.project)
		restore()
		if !errors.Is(err, errGraphStorage) {
			t.Errorf("%s read/write failure: %v", table, err)
		}
	}
	for _, fault := range []struct{ name, trigger string }{
		{"todo", `CREATE TRIGGER reject_project_merge BEFORE INSERT ON graph_todos
			BEGIN SELECT RAISE(ABORT, 'merge write refused'); END`},
		{"receipt", `CREATE TRIGGER reject_project_merge BEFORE INSERT ON graph_revisions
			WHEN NEW.request_key LIKE 'merge:%' BEGIN SELECT RAISE(ABORT, 'merge write refused'); END`},
	} {
		if err := f.s.DB().Exec(fault.trigger).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.MergeTaskGraph(ctx, f.thread.ID, f.project); err == nil || !strings.Contains(err.Error(), "merge write refused") {
			t.Fatalf("merge with a failed %s: %v", fault.name, err)
		}
		if err := f.s.DB().Exec("DROP TRIGGER reject_project_merge").Error; err != nil {
			t.Fatal(err)
		}
		for _, table := range []any{&GraphSubject{}, &GraphSubjectKey{}, &GraphLink{}, &GraphTodo{}, &GraphRevision{}} {
			var count int64
			if err := f.s.DB().Model(table).Where("owner_id = ?", f.project).Count(&count).Error; err != nil || count != 0 {
				t.Fatalf("failed merge left %d project rows in %T: %v", count, table, err)
			}
		}
	}
	if got := f.read(GraphQuery{All: true}); got.Revision != 1 || len(got.Subjects) != 1 || len(got.Todos) != 1 {
		t.Fatalf("failed merge changed the source: %+v", got)
	}
}

func TestProjectGraphMergeRefusesWhenTheDestinationOrderCannotBeRead(t *testing.T) {
	f := newGraphFixture(t, true)
	f.apply(graph.Batch{
		Subjects: []graph.SubjectInput{ip("192.0.2.1")},
		Todos:    []graph.TodoInput{{Title: "Review evidence"}},
	})
	// The task snapshot is read with Find. Its project order is read with Scan
	// after subject copies have been written inside the transaction.
	if err := f.s.DB().Callback().Row().Before("gorm:row").Register("test:reject-project-order", func(tx *gorm.DB) {
		if tx.Statement.Table == "graph_todos" {
			_ = tx.AddError(errGraphStorage)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.MergeTaskGraph(t.Context(), f.thread.ID, f.project); !errors.Is(err, errGraphStorage) {
		t.Fatalf("merge proceeded without the project to-do order: %v", err)
	}
	project, err := f.s.ReadGraph(t.Context(), f.project, GraphQuery{})
	if err != nil || project.Revision != 0 || len(project.Subjects) != 0 {
		t.Fatalf("failed merge left project rows: %+v %v", project, err)
	}
}
