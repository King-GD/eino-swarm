package engine

import (
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
)

func TestGraphBatchIdentityRequiresOneWholeUnmodifiedKey(t *testing.T) {
	company := func(name string) graph.SubjectInput {
		return graph.SubjectInput{Kind: "company", Attrs: map[string]any{"name": name}}
	}
	for _, tc := range []struct {
		name     string
		subjects []graph.SubjectInput
		endpoint string
	}{
		{"duplicate", []graph.SubjectInput{company("Elm"), company("Elm"), company("Elm")}, "Elm"},
		{"two kinds", []graph.SubjectInput{company("Elm"), {Kind: "other", Attrs: map[string]any{"name": "Elm"}}}, "Elm"},
		{"existing id", []graph.SubjectInput{{ID: "sj_own", Kind: "company", Attrs: map[string]any{"name": "Elm"}}}, "Elm"},
		{"existing and new", []graph.SubjectInput{company("Elm"), {ID: "sj_own", Attrs: map[string]any{"name": "Elm"}}}, "Elm"},
		{"two possible names", []graph.SubjectInput{company("Elm"), {Kind: "company", Attrs: map[string]any{"name": "Elm", "reg_no": "A0048"}}}, "Elm"},
		{"reserved target ref", []graph.SubjectInput{{Kind: "company", Ref: "sj_own", Attrs: map[string]any{"name": "Elm"}}}, "Elm"},
		{"foreign id", []graph.SubjectInput{company("sj_own")}, "sj_own"},
		{"todo id", []graph.SubjectInput{company("td_other")}, "td_other"},
		{"relationship id", []graph.SubjectInput{company("lk_other")}, "lk_other"},
		{"ref namespace", []graph.SubjectInput{company("ref:other")}, "ref:other"},
		{"already declared", []graph.SubjectInput{company("Elm"), {Ref: "Elm", Kind: "other", Attrs: map[string]any{"name": "Birch"}}}, "Elm"},
		{"case change", []graph.SubjectInput{company("Elm")}, "elm"},
		{"trim change", []graph.SubjectInput{company(" Elm")}, "Elm"},
		{"unknown", []graph.SubjectInput{{Kind: "absent"}}, "Elm"},
		{"note", []graph.SubjectInput{{Kind: "company", Attrs: map[string]any{"name": "Birch", "note": "Elm"}}}, "Elm"},
		{"partial compound key", []graph.SubjectInput{{Kind: "asset", Attrs: map[string]any{"ip": "192.0.2.70", "port": 8443}}}, "192.0.2.70"},
		{"weaker key", []graph.SubjectInput{{Kind: "company", Attrs: map[string]any{"name": "Elm", "reg_no": "A0048"}}}, "Elm"},
		{"invalid attrs", []graph.SubjectInput{{Kind: "company", Attrs: map[string]any{"name": true}}}, "Elm"},
		{"missing identity", []graph.SubjectInput{{Kind: "company", Attrs: map[string]any{"note": "Elm"}}}, "Elm"},
		{"credential", []graph.SubjectInput{{Kind: "repo", Attrs: map[string]any{"url": "https://private@example.test/org/one"}}}, "https://private@example.test/org/one"},
		{"address userinfo", []graph.SubjectInput{{Kind: "url", Attrs: map[string]any{"url": "https://private@example.test/page"}}}, "https://private@example.test/page"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			batch := graph.Batch{Subjects: tc.subjects, Links: []graph.LinkInput{{From: tc.endpoint, To: "sj_elsewhere"}}, Todos: []graph.TodoInput{{About: tc.endpoint}}}
			if inferred, changed := bindGraphBatchIdentities(&batch); changed || len(inferred) != 0 ||
				batch.Links[0].From != tc.endpoint || batch.Todos[0].About != tc.endpoint {
				t.Errorf("invented a ref: %+v, %v", batch, inferred)
			}
		})
	}
}

func TestGraphBatchFormalIDsAndEditsAreNotLocalNames(t *testing.T) {
	e := &Engine{graphRefs: map[string]map[string]string{"owner": {"sj_target": "sj_wrong"}}}
	batch := graph.Batch{
		Subjects: []graph.SubjectInput{{Kind: "company", Attrs: map[string]any{"name": "Elm"}}},
		Links:    []graph.LinkInput{{ID: "lk_existing", From: "Elm", To: "sj_target"}},
		Todos:    []graph.TodoInput{{About: "sj_target"}},
	}
	e.relaxGraphBatch("owner", &batch)
	if inferred, changed := bindGraphBatchIdentities(&batch); changed || len(inferred) != 0 ||
		batch.Links[0].To != "sj_target" || batch.Todos[0].About != "sj_target" {
		t.Fatalf("a formal ID or an edit was redirected: %+v", batch)
	}
}

func TestGraphInferredNamesStayInTheirBatch(t *testing.T) {
	e := &Engine{}
	batch := graph.Batch{
		Subjects: []graph.SubjectInput{
			{Kind: "file", Attrs: map[string]any{"path": "indexes/manual.txt"}},
			{Kind: "company", Ref: "publisher", Attrs: map[string]any{"name": "Archive Press"}},
		},
		Links: []graph.LinkInput{{From: "Archive Press", To: "indexes/manual.txt"}},
		Todos: []graph.TodoInput{{About: "Archive Press"}, {About: "indexes/manual.txt"}},
	}
	inferred, changed := bindGraphBatchIdentities(&batch)
	if !changed || len(inferred) != 1 || !inferred["indexes/manual.txt"] || batch.Subjects[0].Ref != batch.Links[0].To ||
		batch.Links[0].From != "publisher" || batch.Todos[0].About != "publisher" || batch.Todos[1].About != batch.Subjects[0].Ref {
		t.Fatalf("mismatched subjects: %+v, %v", batch, inferred)
	}
	e.rememberGraphRefs("owner", graph.Result{Subjects: []graph.SubjectResult{
		{ID: "sj_file", Ref: batch.Subjects[0].Ref}, {ID: "sj_press", Ref: "publisher"},
	}}, inferred)
	later := graph.Batch{Todos: []graph.TodoInput{{About: "ref:publisher"}, {About: "indexes/manual.txt"}}}
	e.relaxGraphBatch("owner", &later)
	if later.Todos[0].About != "sj_press" || later.Todos[1].About != "indexes/manual.txt" {
		t.Fatalf("later calls should resolve only declared refs: %+v", later)
	}
}
