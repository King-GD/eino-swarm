package store

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
)

func TestGraphEvidenceSourcesAdmitCitableGatewayBuiltinResults(t *testing.T) {
	f := newGraphFixture(t, false)
	caller := f.caller(f.thread, f.turn, "manager")
	caller.ToolEvidenceOnly, caller.CurrentToolCallID = true, "graph-write"
	const (
		tool   = "inventory_lookup"
		result = "Example Org maintains example-service."
		quote  = "Example Org maintains example-service"
	)
	appendBuiltin := func(body string) Event {
		t.Helper()
		ev := Event{ThreadID: f.thread.ID, TurnID: f.turn.ID, AgentID: "manager", Kind: "builtin_tool", Text: body}
		if err := f.s.AppendEvent(&ev); err != nil {
			t.Fatal(err)
		}
		return ev
	}
	started := appendBuiltin(`{"type":"aigateway.tool","request_id":"req","id":"lookup","tool_name":"inventory_lookup","status":"started"}`)
	statusOnly := appendBuiltin(`{"type":"aigateway.tool","request_id":"req","id":"status-only","tool_name":"inventory_lookup","status":"completed"}`)
	completed := appendBuiltin(`{"type":"aigateway.tool","request_id":"req","id":"lookup","tool_name":"inventory_lookup","status":"completed","result":"Example Org maintains example-service."}`)
	_ = statusOnly

	sources, err := f.s.GraphEvidenceSources(t.Context(), caller)
	if err != nil || len(sources) != 1 || sources[0].Ref != completed.Seq ||
		sources[0].CallSeq != started.Seq || sources[0].Tool != tool ||
		strings.Contains(sources[0].Tool, "Example Org") {
		t.Fatalf("gateway sources=%+v err=%v", sources, err)
	}
	if _, _, err := f.s.ApplyGraph(t.Context(), caller, graph.Batch{
		Subjects: []graph.SubjectInput{{
			Kind: "company", Attrs: map[string]any{"name": "Example Org"}, Status: graph.StatusConfirmed,
			Citations: []graph.Citation{{SourceRef: statusOnly.Seq, Quote: quote}},
		}},
	}); !errors.Is(err, graph.ErrInvalid) {
		t.Fatalf("status-only completion must not become a citation source: %v", err)
	}

	batch := graph.Batch{
		Subjects: []graph.SubjectInput{
			{
				Ref: "org", Kind: "company", Attrs: map[string]any{"name": "Example Org"},
				Status:    graph.StatusConfirmed,
				Citations: []graph.Citation{{SourceRef: completed.Seq, Quote: quote}},
			},
			{
				Ref: "svc", Kind: "other", Attrs: map[string]any{"name": "example-service"},
				Citations: []graph.Citation{{SourceRef: completed.Seq, Quote: "example-service"}},
			},
		},
		Links: []graph.LinkInput{{
			From: "org", To: "svc", Rel: "maintains",
			Citations: []graph.Citation{{SourceRef: completed.Seq, Quote: quote}},
		}},
	}
	accepted, replayed, err := f.s.ApplyGraph(t.Context(), caller, batch)
	if err != nil || replayed || len(accepted.Subjects) != 2 || len(accepted.Links) != 1 {
		t.Fatalf("gateway citation write=%+v replay=%v err=%v", accepted, replayed, err)
	}
	view := f.read(GraphQuery{All: true})
	if view.Revision != 1 || len(view.Subjects) != 2 || len(view.Links) != 1 {
		t.Fatalf("graph did not update from gateway evidence: %+v", view)
	}
	for _, subject := range view.Subjects {
		if len(subject.Evidence) != 1 || subject.Evidence[0].Seq != completed.Seq || subject.Evidence[0].Span == nil {
			t.Fatalf("%s evidence=%+v", subject.Name, subject.Evidence)
		}
		span := subject.Evidence[0].Span
		wantQuote := "example-service"
		if subject.Name == "Example Org" {
			wantQuote = quote
		}
		if span.EventSHA256 != graphTextSHA(result) || span.Start < 0 || span.End > len(result) ||
			result[span.Start:span.End] != wantQuote || span.SHA256 != graphTextSHA(wantQuote) {
			t.Fatalf("%s citation did not bind the gateway result body: %+v", subject.Name, span)
		}
	}
}

func TestGraphEvidenceSourcesIgnoreStatusOnlyGatewayCompletion(t *testing.T) {
	f := newGraphFixture(t, false)
	caller := f.caller(f.thread, f.turn, "manager")
	caller.ToolEvidenceOnly, caller.CurrentToolCallID = true, "graph-write"
	for _, body := range []string{
		`{"type":"aigateway.tool","request_id":"req","id":"a","tool_name":"lookup","status":"started"}`,
		`{"type":"aigateway.tool","request_id":"req","id":"a","tool_name":"lookup","status":"completed"}`,
		`{"type":"aigateway.tool","request_id":"req","id":"b","tool_name":"lookup","status":"completed","result":"completed"}`,
		`{"type":"aigateway.tool","request_id":"req","id":"c","agent":true,"tool_name":"Review","status":"completed","result":"Delegation prose is not a tool receipt."}`,
	} {
		ev := Event{ThreadID: f.thread.ID, TurnID: f.turn.ID, AgentID: "manager", Kind: "builtin_tool", Text: body}
		if err := f.s.AppendEvent(&ev); err != nil {
			t.Fatal(err)
		}
	}
	sources, err := f.s.GraphEvidenceSources(t.Context(), caller)
	if err != nil || len(sources) != 0 {
		t.Fatalf("status-only or non-citable gateway receipts leaked into sources: %+v err=%v", sources, err)
	}
}

func TestGraphEvidenceSourcesAdmitCompletedMCPCallOutput(t *testing.T) {
	f := newGraphFixture(t, false)
	caller := f.caller(f.thread, f.turn, "manager")
	caller.ToolEvidenceOnly, caller.CurrentToolCallID = true, "graph-write"
	const output = `{"relation":"Example Org maintains example-service."}`
	details, err := json.Marshal(map[string]any{
		"id": "mcp_1", "type": "mcp_call", "name": "inventory_lookup", "status": "completed", "output": output,
	})
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]any{
		"id": "mcp_1", "type": "mcp_call", "status": "completed", "details": json.RawMessage(details),
	})
	if err != nil {
		t.Fatal(err)
	}
	started := Event{ThreadID: f.thread.ID, TurnID: f.turn.ID, AgentID: "manager", Kind: "builtin_tool",
		Text: `{"id":"mcp_1","type":"mcp_call","status":"in_progress"}`}
	completed := Event{ThreadID: f.thread.ID, TurnID: f.turn.ID, AgentID: "manager", Kind: "builtin_tool", Text: string(body)}
	for _, ev := range []*Event{&started, &completed} {
		if err := f.s.AppendEvent(ev); err != nil {
			t.Fatal(err)
		}
	}
	sources, err := f.s.GraphEvidenceSources(t.Context(), caller)
	if err != nil || len(sources) != 1 || sources[0].Ref != completed.Seq || sources[0].CallSeq != started.Seq ||
		sources[0].Tool != "inventory_lookup" {
		t.Fatalf("mcp_call sources=%+v err=%v", sources, err)
	}
	batch := graph.Batch{Subjects: []graph.SubjectInput{{
		Kind: "company", Attrs: map[string]any{"name": "Example Org"}, Status: graph.StatusConfirmed,
		Citations: []graph.Citation{{SourceRef: completed.Seq, Quote: "Example Org maintains example-service."}},
	}}}
	if _, _, err := f.s.ApplyGraph(t.Context(), caller, batch); err != nil {
		t.Fatalf("mcp_call output should be citable: %v", err)
	}
}
