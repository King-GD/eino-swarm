package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
)

func TestGraphCitationRepairReturnsOnlyTheVerifiedSourceAndRollsBack(t *testing.T) {
	f := newGraphFixture(t, false)
	caller := GraphCaller{ThreadID: f.owner, TurnID: f.turn.ID, AgentID: "manager", CurrentToolCallID: "update",
		ToolEvidenceOnly: true, RequireItemCitations: true}
	const body = `{"command":"inspect register","stdout":"register reviewed, private marker 932"}`
	ref := f.toolCitation("scan", body, "register")[0].SourceRef
	parts, err := f.s.GraphSourcePassages(t.Context(), caller, ref)
	if err != nil || len(parts) != 2 {
		t.Fatal("expected the original pair of excerpts", err)
	}
	write := func(who GraphCaller, citation graph.Citation) error {
		_, _, err := f.s.ApplyGraph(t.Context(), who, graph.Batch{Todos: []graph.TodoInput{
			{Title: "Inspect register", Citations: []graph.Citation{{Passage: parts[0].ID}}},
			{Title: "Review outcome", Citations: []graph.Citation{{Passage: parts[0].ID}, citation}},
		}})
		return err
	}
	for _, invalid := range []graph.Citation{
		{SourceRef: ref}, {SourceRef: ref, Quote: "register"}, {SourceRef: ref, Quote: "missing"},
		{Passage: parts[1].ID + "X"}, {Passage: parts[0].ID, Quote: "reviewed"},
	} {
		err := write(caller, invalid)
		var advice *GraphCitationError
		if !errors.Is(err, graph.ErrInvalid) || !errors.As(err, &advice) || advice.SourceRef != ref || !slices.Equal(advice.Passages, parts) {
			t.Errorf("expected the choices from the scoped read: %v", err)
			continue
		}
		raw, marshalErr := json.Marshal(advice)
		if marshalErr != nil || strings.Contains(string(raw), "private marker") || strings.Contains(err.Error(), "private marker") ||
			!strings.Contains(err.Error(), "todos[1]") || !strings.Contains(err.Error(), "citations[1]") || !strings.Contains(err.Error(), "read_graph") {
			t.Errorf("expected a private, indexed refusal, got %v and %s", err, raw)
		}
	}
	for _, change := range []func(*GraphCaller){
		func(c *GraphCaller) { c.AgentID = "unrelated" },
		func(c *GraphCaller) { c.CurrentToolCallID = "scan" },
		func(c *GraphCaller) { c.ToolReceiptScope = "unrelated" },
		func(c *GraphCaller) { c.Generation++ },
	} {
		other := caller
		change(&other)
		var advice *GraphCitationError
		if err := write(other, graph.Citation{SourceRef: ref, Quote: "register"}); !errors.Is(err, graph.ErrInvalid) ||
			errors.As(err, &advice) || strings.Contains(err.Error(), "private marker") || strings.Contains(err.Error(), "source_refs") {
			t.Errorf("wrong receipt scope: %v", err)
		}
	}
	if v := f.read(GraphQuery{All: true}); v.Revision != 0 || len(v.Todos) != 0 {
		t.Fatal("a refusal left partial writes")
	}
	if err := write(caller, graph.Citation{Passage: parts[1].ID}); err != nil {
		t.Fatal(err)
	}
	v := f.read(GraphQuery{All: true})
	if v.Revision != 1 || len(v.Todos) != 2 || len(v.Todos[1].OriginEvidence) != 2 {
		t.Fatal("the corrected write must commit exactly once")
	}
	span := v.Todos[1].OriginEvidence[1].Span
	if span == nil || span.Start != parts[1].Start || span.End != parts[1].Start+len(parts[1].Text) ||
		span.SHA256 != graphTextSHA(parts[1].Text) || span.EventSHA256 != graphTextSHA(body) {
		t.Fatal("the corrected citation did not select the original bytes")
	}
}

func TestGraphCitationRepairChecksOnlyBoundedVerifiedAlternatives(t *testing.T) {
	f := newGraphFixture(t, false)
	caller := GraphCaller{ThreadID: f.owner, TurnID: f.turn.ID, AgentID: "manager", CurrentToolCallID: "write", ToolEvidenceOnly: true, RequireItemCitations: true}
	first := f.toolCitation("first", "marker A. marker B.", "marker")[0]
	next := f.toolCitation("second", "limited excerpt.", "missing")[0]
	private := f.toolCitation("write", "never reveal.", "missing")[0]
	invalid := graph.Citation{Passage: fmt.Sprintf("%d:p_unavailable", next.SourceRef)}
	batch := graph.Batch{
		Subjects:  []graph.SubjectInput{{Citations: []graph.Citation{first, first}}},
		Todos:     []graph.TodoInput{{Citations: []graph.Citation{private, invalid}}},
		Links:     []graph.LinkInput{{Citations: []graph.Citation{next}}},
		LinkEdits: []graph.LinkEditInput{{Citations: []graph.Citation{next}}},
	}
	check := func(batch graph.Batch) *GraphCitationError {
		t.Helper()
		_, _, err := f.s.ApplyGraph(t.Context(), caller, batch)
		var advice *GraphCitationError
		if !errors.As(err, &advice) || !errors.Is(err, graph.ErrInvalid) {
			t.Fatalf("expected citation refusal: %v", err)
		}
		raw, _ := json.Marshal(advice)
		if strings.Contains(string(raw), "excerpt") || strings.Contains(err.Error(), "excerpt") {
			t.Fatal("excerpts in diagnostic")
		}
		return advice
	}
	a := check(batch)
	if len(a.AlsoCheck) != 3 || a.AlsoCheck[0].Path != "subjects[0].citations[1]" || len(a.AlsoCheck[0].Passages) != 0 ||
		a.AlsoCheck[1].Path != "todos[0].citations[1]" || a.AlsoCheck[1].SourceRef != next.SourceRef ||
		len(a.AlsoCheck[1].Passages) != 1 || a.AlsoCheck[1].Passages[0].Text != "limited excerpt." ||
		a.AlsoCheck[2].Path != "links[0].citations[0]" || len(a.AlsoCheck[2].Passages) != 0 {
		t.Fatalf("wrong scope, duplicates or unbounded feedback: %+v", a.AlsoCheck)
	}
	batch.Subjects = nil
	batch.Todos = []graph.TodoInput{{Citations: []graph.Citation{first}}}
	batch.Links = nil
	if more := check(batch).AlsoCheck; len(more) != 1 || more[0].Path != "link_edits[0].citations[0]" {
		t.Fatalf("wrong later collection: %+v", more)
	}
	batch.Todos = append(batch.Todos, make([]graph.TodoInput, graph.MaxOwnToolCalls)...)
	if len(check(batch).AlsoCheck) != 0 {
		t.Fatal("unbounded scan past empty items")
	}
	batch.Todos = nil
	batch.Links = []graph.LinkInput{{Citations: []graph.Citation{first}}}
	if len(check(batch).AlsoCheck) != 1 {
		t.Fatal("missed link edit after refused link")
	}
	batch.Links = nil
	if len(check(batch).AlsoCheck) != 0 {
		t.Fatal("last refusal reported twice")
	}
	if v := f.read(GraphQuery{All: true}); v.Revision != 0 || len(v.Subjects)+len(v.Todos)+len(v.Links) != 0 {
		t.Fatal("diagnostics committed a partial batch")
	}
}

func TestGraphCitationRepairWarnsWhenTheOfferedSourcePredatesTheTodo(t *testing.T) {
	f := newGraphFixture(t, false)
	caller := GraphCaller{ThreadID: f.owner, TurnID: f.turn.ID, AgentID: "manager", CurrentToolCallID: "update",
		ToolEvidenceOnly: true, RequireItemCitations: true}
	earlier := f.toolCitation("early", "Inventory created.", "Inventory")
	origin := f.toolCitation("source", "Inspection started.", "Inspection started.")
	seed := f.citedApply(caller, graph.Batch{Todos: []graph.TodoInput{
		{Title: "Check inventory", Status: graph.TodoDoing, Citations: origin},
	}}, nil).Todos[0]
	todo := graph.TodoInput{ID: seed.ID, Version: seed.Version, Status: graph.TodoDone,
		Citations: []graph.Citation{{SourceRef: earlier[0].SourceRef, Quote: "no such text"}}}
	hint := fmt.Sprintf("newer than source ref %d", origin[0].SourceRef)
	write := func(in graph.TodoInput, prior ...graph.SubjectInput) error {
		_, _, err := f.s.ApplyGraph(t.Context(), caller, graph.Batch{Subjects: prior, Todos: []graph.TodoInput{in}})
		return err
	}
	if err := write(todo); !errors.Is(err, graph.ErrInvalid) || !strings.Contains(err.Error(), hint) {
		t.Fatalf("missing threshold on first refusal: %v", err)
	}
	var feedback *GraphCitationError
	if err := write(todo, graph.SubjectInput{Citations: todo.Citations}); !errors.As(err, &feedback) || len(feedback.AlsoCheck) != 1 || !strings.Contains(feedback.AlsoCheck[0].Reason, hint) {
		t.Fatalf("missing threshold in additional issues: %v", err)
	}
	for _, in := range []graph.TodoInput{
		{ID: seed.ID, Status: graph.TodoDoing, Citations: todo.Citations},
		{ID: "unavailable", Status: graph.TodoDone, Citations: todo.Citations},
		{ID: seed.ID, Status: graph.TodoDone, Citations: f.toolCitation("later", "Finished inspection.", "absent")},
	} {
		if err := write(in); !errors.Is(err, graph.ErrInvalid) || strings.Contains(err.Error(), hint) {
			t.Fatalf("inapplicable warning: %v", err)
		}
	}
	todo.Citations = earlier
	if err := write(todo); !errors.Is(err, graph.ErrConflict) || !strings.Contains(err.Error(), hint) {
		t.Fatalf("valid but stale citation: %v", err)
	}
	if v := f.read(GraphQuery{All: true}); v.Revision != 1 || v.Todos[0].Status != graph.TodoDoing {
		t.Fatal("stale evidence changed the task")
	}
	todo.Citations = f.toolCitation("verified", "Check completed.", "Check completed.")
	if err := write(todo); err != nil {
		t.Fatal(err)
	}
	if v := f.read(GraphQuery{All: true}); v.Revision != 2 || v.Todos[0].Status != graph.TodoDone {
		t.Fatal("missing verified change")
	}
}
