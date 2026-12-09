package store

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
)

func TestGraphSemanticCitationKeepsFullEventDigest(t *testing.T) {
	f := newGraphFixture(t, false)
	const suffix = "第一份核对。第二份核对。"
	const body = "归档结果：\n" + suffix
	const quote = "核对"
	event := f.citationEvent(f.turn, "user_message", "", body)
	if err := f.s.FinishTurn(f.turn.ID, TurnDone, "", ""); err != nil {
		t.Fatal(err)
	}
	job := &Turn{ThreadID: f.owner, GraphReplay: true}
	if err := f.s.CreateTurn(job); err != nil {
		t.Fatal(err)
	}
	ref := -event.Seq
	window := GraphCitationSource{ThreadID: f.owner, TurnID: f.turn.ID, Seq: event.Seq, Start: len(body) - len(suffix), Text: suffix}
	options := GraphCitationPassages(window, ref)
	if len(options) < 2 {
		t.Fatalf("expected offered suffix passages: %+v", options)
	}
	caller := GraphCaller{ThreadID: f.owner, TurnID: job.ID, CitationSources: map[int64]GraphCitationSource{ref: window, -ref: window}}
	batch := graph.Batch{Todos: []graph.TodoInput{{Title: "检查两份归档", Citations: []graph.Citation{{SourceRef: ref, Quote: quote, Passage: options[1].ID}}}}}
	f.citedApply(caller, batch, nil)
	evidence := f.read(GraphQuery{Todos: true}).Todos[0].OriginEvidence[0]
	if evidence.Unavailable || evidence.Span == nil || evidence.Span.EventSHA256 != graphTextSHA(body) {
		t.Fatalf("semantic citation must keep the full-event digest available: %+v", evidence)
	}
}

func TestGraphEvidenceSourcesRejectQueryOnlyHostedSearch(t *testing.T) {
	f := newGraphFixture(t, false)
	caller := f.caller(f.thread, f.turn, "manager")
	caller.ToolEvidenceOnly, caller.CurrentToolCallID = true, "graph-write"
	details, err := json.Marshal(map[string]any{
		"type": "web_search_call", "id": "web", "status": "completed",
		"action": map[string]any{"type": "search", "query": "public reference"},
	})
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]any{
		"id": "web", "type": "web_search_call", "status": "completed", "details": json.RawMessage(details),
	})
	if err != nil {
		t.Fatal(err)
	}
	ev := Event{ThreadID: f.thread.ID, TurnID: f.turn.ID, AgentID: "manager", Kind: "builtin_tool", Text: string(body)}
	if err := f.s.AppendEvent(&ev); err != nil {
		t.Fatal(err)
	}
	sources, err := f.s.GraphEvidenceSources(t.Context(), caller)
	if err != nil || len(sources) != 0 {
		t.Fatalf("query-only web_search_call leaked into sources: %+v err=%v", sources, err)
	}
	if _, _, err := f.s.ApplyGraph(t.Context(), caller, graph.Batch{
		Subjects: []graph.SubjectInput{{
			Kind: "company", Attrs: map[string]any{"name": "Example Org"}, Status: graph.StatusConfirmed,
			Citations: []graph.Citation{{SourceRef: ev.Seq, Quote: "public reference"}},
		}},
	}); !errors.Is(err, graph.ErrInvalid) {
		t.Fatalf("query-only hosted search must not settle a citation: %v", err)
	}
}

func TestGraphEvidenceSourcesAdmitCodeInterpreterOutputs(t *testing.T) {
	f := newGraphFixture(t, false)
	caller := f.caller(f.thread, f.turn, "manager")
	caller.ToolEvidenceOnly, caller.CurrentToolCallID = true, "graph-write"
	const logs = "Example Org maintains example-service."
	details, err := json.Marshal(map[string]any{
		"type": "code_interpreter_call", "id": "code", "status": "completed",
		"code": "print(1)", "outputs": []map[string]any{{"type": "logs", "logs": logs}},
	})
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]any{
		"id": "code", "type": "code_interpreter_call", "status": "completed", "details": json.RawMessage(details),
	})
	if err != nil {
		t.Fatal(err)
	}
	started := Event{ThreadID: f.thread.ID, TurnID: f.turn.ID, AgentID: "manager", Kind: "builtin_tool",
		Text: `{"id":"code","type":"code_interpreter_call","status":"in_progress"}`}
	completed := Event{ThreadID: f.thread.ID, TurnID: f.turn.ID, AgentID: "manager", Kind: "builtin_tool", Text: string(body)}
	for _, ev := range []*Event{&started, &completed} {
		if err := f.s.AppendEvent(ev); err != nil {
			t.Fatal(err)
		}
	}
	sources, err := f.s.GraphEvidenceSources(t.Context(), caller)
	if err != nil || len(sources) != 1 || sources[0].Ref != completed.Seq || sources[0].CallSeq != started.Seq {
		t.Fatalf("code_interpreter outputs=%+v err=%v", sources, err)
	}
	if _, _, err := f.s.ApplyGraph(t.Context(), caller, graph.Batch{Subjects: []graph.SubjectInput{{
		Kind: "company", Attrs: map[string]any{"name": "Example Org"}, Status: graph.StatusConfirmed,
		Citations: []graph.Citation{{SourceRef: completed.Seq, Quote: "Example Org maintains example-service."}},
	}}}); err != nil {
		t.Fatalf("code_interpreter outputs should be citable: %v", err)
	}
	view := f.read(GraphQuery{All: true})
	span := view.Subjects[0].Evidence[0].Span
	wantBody := string(mustJSON(t, []map[string]any{{"type": "logs", "logs": logs}}))
	if span == nil || span.EventSHA256 != graphTextSHA(wantBody) || !strings.Contains(wantBody, logs) {
		t.Fatalf("ordinary builtin citation must digest the extracted output: %+v want=%s", span, graphTextSHA(wantBody))
	}
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
