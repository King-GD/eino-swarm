package store

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"gorm.io/gorm"
)

func TestGraphCuratesPreviouslyRecordedProcessFilesWithoutClearing(t *testing.T) {
	f := newGraphFixture(t, true)
	binding := filepath.ToSlash(filepath.Join(t.TempDir(), config.TaskDirectory, f.owner))
	file := binding + "/" + config.TaskWork + "/observations.txt"

	// Seed the old graph before its source is classified. The old writer
	// recorded the process file and copied it to the project.
	old := f.apply(graph.Batch{
		Subjects: []graph.SubjectInput{
			{Kind: "file", Ref: "working", Attrs: map[string]any{"path": file}},
			{Kind: "company", Ref: "first", Attrs: map[string]any{"name": "Northfield"}},
			{Kind: "company", Ref: "second", Attrs: map[string]any{"name": "Southbridge"}},
		},
		Links: []graph.LinkInput{
			{From: "working", To: "first", Rel: "recorded_with"},
			{From: "first", To: "second", Rel: "owns"},
		},
		Todos: []graph.TodoInput{{Title: "Check ownership", About: "first"}},
	})
	if merged, err := f.s.MergeTaskGraph(t.Context(), f.owner, f.project); err != nil || !merged.Changed {
		t.Fatalf("seeded project: %+v, %v", merged, err)
	}
	if err := f.s.DB().Model(f.thread).UpdateColumn("task_workspace", binding).Error; err != nil {
		t.Fatal(err)
	}
	processFileReceipt(t, f, "write-process", fmt.Sprintf(`write({"file_path":%q})`, file), fmt.Sprintf("Updated file %s (3 bytes)", file))
	processFileReceipt(t, f, "read-process", fmt.Sprintf(`read({"file_path":%q})`, file), fmt.Sprintf("encoding=utf-8 path=%s offset=1 limit=2\n1|abc", file))

	check := func(owner string, todos int) {
		t.Helper()
		view, err := f.s.ReadGraph(t.Context(), owner, GraphQuery{All: true})
		if err != nil || len(view.Subjects) != 2 || len(view.Links) != 1 ||
			view.Links[0].Rel != "owns" || len(view.Todos) != todos {
			t.Fatalf("curation lost durable work or kept process records: %+v, %v", view, err)
		}
		if slices.ContainsFunc(view.Subjects, func(s GraphSubject) bool { return s.Kind == "file" }) {
			t.Fatalf("process file survived in %s: %+v", owner, view.Subjects)
		}
	}
	check(f.owner, 1)
	check(f.project, 1)

	// Current model writes cannot reuse a previously committed process node or
	// edit one of its links. An independent to-do survives without that endpoint.
	source := processFileReceipt(t, f, "finding", "inspect({})", "Review the published decision.")
	citations := []graph.Citation{{SourceRef: source.Seq, Quote: "Review the published decision."}}
	caller := GraphCaller{ThreadID: f.owner, TurnID: f.turn.ID, AgentID: "manager", CurrentToolCallID: "record",
		ToolReceiptScope: "current", ToolEvidenceOnly: true, RequireItemCitations: true}
	result, _, err := f.s.ApplyGraph(t.Context(), caller, graph.Batch{
		Subjects:  []graph.SubjectInput{{ID: old.Subjects[0].ID, Ref: "old-working", Citations: citations}},
		Links:     []graph.LinkInput{{From: old.Subjects[0].ID, To: old.Subjects[2].ID, Rel: "records", Citations: citations}},
		LinkEdits: []graph.LinkEditInput{{ID: old.Links[0].ID, Version: 1, Status: graph.LinkSuperseded, Citations: citations}},
		Todos:     []graph.TodoInput{{Title: "Review the decision", About: "old-working", Citations: citations}},
	})
	if err != nil || len(result.Subjects) != 0 || len(result.Links) != 0 || len(result.Todos) != 1 {
		t.Fatalf("skipping old process refs discarded a real to-do: %+v, %v", result, err)
	}
	view := f.read(GraphQuery{All: true})
	if todo := view.Todos[1]; todo.ID != result.Todos[0].ID || todo.About != "" {
		t.Fatalf("to-do depends on a hidden subject: %+v", todo)
	}

	// A new project merge must consume the curated graph, including a genuine
	// new item that local replay cannot reconstruct.
	newProject := &Project{Name: "new graph"}
	if err := f.s.CreateProject(newProject); err != nil {
		t.Fatal(err)
	}
	if err := f.s.DB().Model(f.thread).UpdateColumn("project_id", newProject.ID).Error; err != nil {
		t.Fatal(err)
	}
	merged, err := f.s.MergeTaskGraph(t.Context(), f.owner, newProject.ID)
	if err != nil || !merged.Changed {
		t.Fatalf("merge: %+v, %v", merged, err)
	}
	check(newProject.ID, 2)
	for owner, want := range map[string]int64{f.owner: 1, f.project: 1, newProject.ID: 0} {
		var raw int64
		if err := f.s.DB().Model(&GraphSubject{}).Where("kind = 'file' AND owner_id = ?", owner).Count(&raw).Error; err != nil || raw != want {
			t.Fatalf("owner %s: got %d historical file rows, want %d: %v", owner, raw, want, err)
		}
	}
	anchor, err := f.s.EarliestGraphSubjectID(t.Context(), f.owner)
	if err != nil || anchor == "" || anchor == old.Subjects[0].ID {
		t.Fatalf("a hidden file became a replay anchor: %q, %v", anchor, err)
	}
}

func TestProcessFilePolicyUsesTaskBindingAndIndependentObservations(t *testing.T) {
	for _, test := range []struct {
		name         string
		managed      bool
		beforeWrite  string
		human        string
		duplicate    bool
		relative     bool
		ambiguous    bool
		parent       bool
		nonWork      bool
		wantOmission bool
	}{
		{name: "private work", wantOmission: true},
		{name: "relative subject cited a read from the work directory", relative: true, wantOmission: true},
		{name: "two locations cited by a relative subject", relative: true, ambiguous: true},
		{name: "unresolved parent segment in a stored path", parent: true},
		{name: "managed task on the original installation", managed: true, wantOmission: true},
		{name: "successful earlier read", beforeWrite: "read"},
		{name: "successful earlier edit", beforeWrite: "edit"},
		{name: "human named task-relative path", human: "Deliver the file at work/observation.txt."},
		{name: "longer path does not name the file", human: "Read work/observation.txt-copy.", wantOmission: true},
		{name: "directory name with common prefix", nonWork: true},
		{name: "ambiguous tool execution", duplicate: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newGraphFixture(t, false)
			root := filepath.ToSlash(t.TempDir())
			binding := root + "/" + config.TaskDirectory + "/" + f.owner
			taskDir := binding
			if test.managed {
				binding = "workspaces/" + f.owner
				taskDir = root + "/" + binding
			}
			if err := f.s.DB().Model(f.thread).UpdateColumn("task_workspace", binding).Error; err != nil {
				t.Fatal(err)
			}
			work := taskDir + "/" + config.TaskWork
			if test.nonWork {
				work += "-elsewhere"
			}
			file := work + "/observation.txt"
			if test.parent {
				file = work + "/child/../observation.txt"
			}
			appendMessage := func(text string) {
				t.Helper()
				event := &Event{ThreadID: f.owner, TurnID: f.turn.ID, Kind: "user_message", Text: text}
				if err := f.s.AppendEvent(event); err != nil {
					t.Fatal(err)
				}
			}
			if test.human != "" {
				appendMessage(test.human)
			}
			switch test.beforeWrite {
			case "read":
				processFileReceipt(t, f, "original", `read({"file_path":"observation.txt"})`, "encoding=utf-8 path=observation.txt offset=1 limit=2\n1|abc")
			case "edit":
				processFileReceipt(t, f, "original", fmt.Sprintf(`edit({"file_path":%q})`, file), "ok: patched "+file)
			}
			write := processFileReceipt(t, f, "write", fmt.Sprintf(`write({"file_path":%q})`, file), fmt.Sprintf("Updated file %s (3 bytes)", file))
			if test.duplicate {
				write.ID, write.Seq = 0, 0
				if err := f.s.AppendEvent(&write); err != nil {
					t.Fatal(err)
				}
			}
			processFileReceipt(t, f, "later", fmt.Sprintf(`read({"file_path":%q})`, file), fmt.Sprintf("encoding=utf-8 path=%s offset=1 limit=2", file))
			item := graph.SubjectInput{Kind: "file", Ref: "file", Attrs: map[string]any{"path": file}}
			caller := f.caller(f.thread, f.turn, "manager")
			if test.relative {
				result := processFileReceipt(t, f, "relative", fmt.Sprintf(`read({"file_path":"observation.txt","base_dir":%q})`, work),
					"encoding=utf-8 path=observation.txt offset=1 limit=2")
				item.Attrs["path"] = "observation.txt"
				item.Citations = []graph.Citation{{SourceRef: result.Seq, Quote: "observation.txt"}}
				if test.ambiguous {
					second := processFileReceipt(t, f, "different-base", fmt.Sprintf(`read({"file_path":"observation.txt","base_dir":%q})`, root),
						"encoding=utf-8 path=observation.txt offset=1 limit=2")
					item.Citations = append(item.Citations, graph.Citation{SourceRef: second.Seq, Quote: "observation.txt"})
				}
				caller.CurrentToolCallID, caller.ToolReceiptScope = "record", "current"
				caller.RequireItemCitations, caller.ToolEvidenceOnly = true, true
			}
			items := []graph.SubjectInput{item}
			if test.wantOmission && !test.relative {
				// Classifying the same identity twice in a batch must give
				// the same answer even when it has a different local ref.
				item.Ref = "same-file"
				items = append(items, item)
			}
			result, _, err := f.s.ApplyGraph(t.Context(), caller, graph.Batch{Subjects: items})
			if err != nil {
				t.Fatal(err)
			}
			if omitted := len(result.Subjects) == 0; omitted != test.wantOmission {
				t.Fatalf("omitted=%v, want %v: %+v", omitted, test.wantOmission, result)
			}
		})
	}
}

func processFileReceipt(t *testing.T, f *graphFixture, id, call, result string) Event {
	t.Helper()
	base := Event{ThreadID: f.owner, TurnID: f.turn.ID, AgentID: "manager", ToolCallID: id, ToolReceiptScope: "current"}
	event := base
	event.Kind, event.Text = "tool_call", call
	if err := f.s.AppendEvent(&event); err != nil {
		t.Fatal(err)
	}
	event = base
	event.Kind, event.Text = "tool_result", result
	if err := f.s.AppendEvent(&event); err != nil {
		t.Fatal(err)
	}
	return event
}

func TestProcessFilePolicyPropagatesUnverifiedStorageReads(t *testing.T) {
	f := newGraphFixture(t, false)
	binding := filepath.ToSlash(filepath.Join(t.TempDir(), config.TaskDirectory, f.owner))
	file := binding + "/" + config.TaskWork + "/observations.txt"
	legacy := f.apply(graph.Batch{Subjects: []graph.SubjectInput{{Kind: "file", Attrs: map[string]any{"path": file}}}})
	if err := f.s.DB().Model(f.thread).UpdateColumn("task_workspace", binding).Error; err != nil {
		t.Fatal(err)
	}
	processFileReceipt(t, f, "write", fmt.Sprintf(`write({"file_path":%q})`, file), fmt.Sprintf("Updated file %s (2 bytes)", file))

	var failure string
	inject := func(tx *gorm.DB) {
		if failure != "" && strings.Contains(strings.ReplaceAll(tx.Statement.SQL.String(), "`", ""), failure) {
			_ = tx.AddError(errGraphStorage)
		}
	}
	if err := f.s.DB().Callback().Row().After("gorm:row").Register("test:process-file-row", inject); err != nil {
		t.Fatal(err)
	}
	if err := f.s.DB().Callback().Query().After("gorm:query").Register("test:process-file-query", inject); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"task_workspace", "SELECT c.text, CASE", "instr(replace(text", "SELECT id,thread_id,attrs"} {
		failure = query
		if _, err := f.s.ReadGraph(t.Context(), f.owner, GraphQuery{All: true}); !errors.Is(err, errGraphStorage) {
			t.Fatalf("reading a graph with unavailable provenance %q: %v", query, err)
		}
	}
	failure = "SELECT thread_id,attrs"
	caller := f.caller(f.thread, f.turn, "manager")
	batch := graph.Batch{Todos: []graph.TodoInput{{Title: "Verify", About: legacy.Subjects[0].ID}}}
	if _, _, err := f.s.ApplyGraph(t.Context(), caller, batch); !errors.Is(err, errGraphStorage) {
		t.Fatalf("write treated unavailable subject provenance as verified: %v", err)
	}
	failure = ""
	if view := f.read(GraphQuery{All: true}); len(view.Todos) != 0 || len(view.Subjects) != 0 {
		t.Fatalf("read failure left partial graph changes: %+v", view)
	}
}
