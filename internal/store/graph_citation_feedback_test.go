package store

import (
	"encoding/json"
	"errors"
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
