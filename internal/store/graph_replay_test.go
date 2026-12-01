package store

import (
	"context"
	"fmt"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
)

func TestGraphReplayPagesSourceReceiptsAndSkipsCommittedEvidence(t *testing.T) {
	f := newGraphFixture(t, false)
	ctx := t.Context()
	event := func(turn *Turn, kind, id, text string) Event {
		t.Helper()
		row := Event{ThreadID: turn.ThreadID, TurnID: turn.ID, Kind: kind, AgentID: "manager", ToolCallID: id, Text: text}
		if err := f.s.AppendEvent(&row); err != nil {
			t.Fatal(err)
		}
		return row
	}
	answer := event(f.turn, "done", "", "Finished report")
	if err := f.s.FinishTurn(f.turn.ID, TurnDone, answer.Text, ""); err != nil {
		t.Fatal(err)
	}
	job := &Turn{ThreadID: f.owner, GraphReplay: true, GraphTools: true}
	if err := f.s.CreateTurn(job); err != nil {
		t.Fatal(err)
	}
	// A worker can deliver the earlier turn's receipt after a later turn has
	// started. Only the replay's frozen source prefix determines eligibility.
	event(job, "tool_call", "own", "write({})")
	event(job, "tool_result", "own", "same kind from the replay itself")
	for i := 0; i < 2; i++ {
		id := fmt.Sprint(i)
		event(f.turn, "tool_call", id, "write({})")
		event(f.turn, "tool_result", id, "paired")
	}
	rounds, err := f.s.GraphReplayTurns(ctx, job)
	if err != nil || len(rounds) != 1 || rounds[0].ID != f.turn.ID {
		t.Fatalf("source rounds: %+v %v", rounds, err)
	}
	first, err := f.s.GraphReplayReceipts(ctx, job, GraphReplayReceipt{}, []string{"write"}, 1)
	if err != nil || len(first) != 1 || first[0].TurnID != f.turn.ID {
		t.Fatalf("source page: %+v %v", first, err)
	}
	second, err := f.s.GraphReplayReceipts(ctx, job, first[0], []string{"write"}, 2)
	if err != nil || len(second) != 1 || second[0].Seq <= first[0].Seq {
		t.Fatalf("second source page: %+v %v", second, err)
	}
	excerpt, err := f.s.GraphReplayAnswer(ctx, f.owner, f.turn.ID, "manager", 8)
	if err != nil || excerpt.ID != answer.ID || excerpt.Seq != answer.Seq || excerpt.Text != "Finished" {
		t.Fatalf("source excerpt: %+v %v", excerpt, err)
	}
	caller := f.caller(f.thread, job, "manager")
	caller.ReceiptKey, caller.ReceiptHash = first[0].Key(f.owner), "pair-body"
	if _, _, err := f.s.ApplyGraph(ctx, caller, graph.Batch{Todos: []graph.TodoInput{{Title: "Record the direct pair"}}}); err != nil {
		t.Fatal(err)
	}
	pending, err := f.s.GraphReplayReceipts(ctx, job, GraphReplayReceipt{}, []string{"write"}, 2)
	if err != nil || len(pending) != 2 {
		t.Fatalf("pair receipt hid the source before its task link: %+v %v", pending, err)
	}
	for _, key := range []string{first[0].JoinKey(f.owner), fmt.Sprintf("%s%s:%d", GraphSemanticReceiptPrefix, f.owner, answer.ID)} {
		caller.ReceiptKey, caller.ReceiptHash = key, "fixture-body"
		if _, _, err := f.s.ApplyGraph(ctx, caller, graph.Batch{Todos: []graph.TodoInput{{Title: "Record finding"}}}); err != nil {
			t.Fatal(err)
		}
	}
	next, err := f.s.GraphReplayReceipts(ctx, job, GraphReplayReceipt{}, []string{"write"}, 2)
	if err != nil || len(next) != 1 || next[0].ID != second[0].ID {
		t.Fatalf("already recorded receipts returned: %+v %v", next, err)
	}
	if hidden, err := f.s.GraphReplayAnswer(ctx, f.owner, f.turn.ID, "manager", 8); err != nil || hidden.ID != 0 {
		t.Fatalf("already recorded excerpt returned: %+v %v", hidden, err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := f.s.GraphReplayTurns(cancelled, job); err == nil {
		t.Fatal("cancelled round query succeeded")
	}
	if _, err := f.s.GraphReplayReceipts(cancelled, job, GraphReplayReceipt{}, []string{"write"}, 1); err == nil {
		t.Fatal("cancelled receipt query succeeded")
	}
	if _, err := f.s.GraphReplayAnswer(cancelled, f.owner, f.turn.ID, "manager", 8); err == nil {
		t.Fatal("cancelled excerpt query succeeded")
	}
}

func TestGraphReplayAnchorUsesTheCommittedDestination(t *testing.T) {
	f := newGraphFixture(t, false)
	ctx := t.Context()
	if id, err := f.s.GraphReplayAnchor(ctx, f.owner, "recorded_with"); err != nil || id != "" {
		t.Fatalf("empty graph anchor = %q %v", id, err)
	}
	result := f.apply(graph.Batch{
		Subjects: []graph.SubjectInput{
			{Ref: "page", Kind: "url", Attrs: map[string]any{"url": "https://later.example/a"}},
			{Ref: "host", Kind: "domain", Attrs: map[string]any{"domain": "later.example"}},
		},
		Links: []graph.LinkInput{{From: "page", To: "host", Rel: "has_host"}},
	})
	var domainID, pageID string
	for _, subject := range result.Subjects {
		if subject.Kind == "domain" {
			domainID = subject.ID
		}
		if subject.Kind == "url" {
			pageID = subject.ID
		}
	}
	id, err := f.s.GraphReplayAnchor(ctx, f.owner, "recorded_with")
	if err != nil || id != domainID {
		t.Fatalf("anchor = %q, want domain %q (%v)", id, domainID, err)
	}
	caller := f.caller(f.thread, f.turn, "")
	caller.ReceiptKey = (GraphReplayReceipt{ID: 17}).JoinKey(f.owner)
	caller.ReceiptHash = "task-link"
	if _, _, err := f.s.ApplyGraph(ctx, caller, graph.Batch{
		Links: []graph.LinkInput{{From: domainID, To: pageID, Rel: "recorded_with"}},
	}); err != nil {
		t.Fatal(err)
	}
	if anchor, err := f.s.GraphReplayAnchor(ctx, f.owner, "recorded_with"); err != nil || anchor != pageID {
		t.Fatalf("resumed anchor = %q, want committed destination %q (%v)", anchor, pageID, err)
	}
	found, err := f.s.GraphSubjectID(ctx, f.owner, "domain", "domain", "later.example")
	if err != nil || found != domainID {
		t.Fatalf("identity = %q %v", found, err)
	}
	if missing, err := f.s.GraphSubjectID(ctx, f.owner, "domain", "domain", "missing.example"); err != nil || missing != "" {
		t.Fatalf("unknown identity = %q %v", missing, err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := f.s.GraphReplayAnchor(cancelled, f.owner, "recorded_with"); err == nil {
		t.Fatal("cancelled anchor read succeeded")
	}
	if _, err := f.s.GraphSubjectID(cancelled, f.owner, "domain", "domain", "later.example"); err == nil {
		t.Fatal("cancelled identity read succeeded")
	}
}

func TestGraphReplayClearReceiptPreservesWritesOnlyForTheSameReplay(t *testing.T) {
	f := newGraphFixture(t, false)
	ctx := t.Context()
	caller := f.caller(f.thread, f.turn, "manager")
	if err := f.s.ClearGraphForReplay(ctx, caller); err != nil {
		t.Fatal(err)
	}
	f.apply(graph.Batch{Todos: []graph.TodoInput{{Title: "Read the recorded finding"}}})
	if err := f.s.ClearGraphForReplay(ctx, caller); err != nil {
		t.Fatal(err)
	}
	if view := f.read(GraphQuery{All: true}); view.Revision != 2 || len(view.Todos) != 1 {
		t.Fatalf("recovery cleared evidence again: %+v", view)
	}
	next := &Turn{ThreadID: f.owner, GraphReplay: true, GraphTools: true}
	if err := f.s.CreateTurn(next); err != nil {
		t.Fatal(err)
	}
	if err := f.s.ClearGraphForReplay(ctx, f.caller(f.thread, next, "manager")); err != nil {
		t.Fatal(err)
	}
	if view := f.read(GraphQuery{All: true}); view.Revision != 3 || len(view.Todos) != 0 {
		t.Fatalf("a new explicit clear kept old evidence: %+v", view)
	}
}
