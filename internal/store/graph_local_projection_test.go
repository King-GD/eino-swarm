package store

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
)

func TestAutomaticLocalGraphSelectsOnlyBoundedNewPairedReceipts(t *testing.T) {
	f := newGraphFixture(t, false)
	ctx := t.Context()
	appendEvent := func(turn *Turn, kind, callID string, generation int, scope string) Event {
		t.Helper()
		ev := Event{ThreadID: turn.ThreadID, TurnID: turn.ID, AgentID: "manager", Kind: kind,
			ToolCallID: callID, WorkerGeneration: generation, ToolReceiptScope: scope, Text: "write({})"}
		if err := f.s.AppendEvent(&ev); err != nil {
			t.Fatal(err)
		}
		return ev
	}
	makeTurn := func(pending bool, status string) *Turn {
		t.Helper()
		turn := &Turn{ThreadID: f.owner, GraphTools: true, GraphLocalPending: pending, Status: status}
		if err := f.s.CreateTurn(turn); err != nil {
			t.Fatal(err)
		}
		return turn
	}
	legacy := makeTurn(false, TurnDone)
	appendEvent(legacy, "done", "", 0, "")
	failed := makeTurn(true, TurnError)
	appendEvent(failed, "done", "", 0, "")
	_ = makeTurn(true, TurnDone) // A terminal row without a published completion.
	turn := makeTurn(true, TurnDone)
	appendEvent(turn, "tool_call", "unique", 1, "bound")
	valid := appendEvent(turn, "tool_result", "unique", 1, "bound")
	appendEvent(turn, "tool_result", "unique", 1, "other-attempt")
	appendEvent(turn, "tool_result", "unique", 2, "bound")
	appendEvent(turn, "tool_call", "ambiguous", 1, "bound")
	appendEvent(turn, "tool_result", "ambiguous", 1, "bound")
	appendEvent(turn, "tool_call", "reused", 1, "bound")
	appendEvent(turn, "tool_result", "reused", 1, "bound")
	appendEvent(turn, "tool_call", "reused", 1, "bound")
	appendEvent(turn, "tool_result", "backwards", 1, "bound")
	appendEvent(turn, "tool_call", "backwards", 1, "bound")
	appendEvent(turn, "tool_call", "no-result", 1, "bound")
	appendEvent(turn, "tool_call", "no-result", 1, "bound")
	appendEvent(turn, "tool_result", "ambiguous", 1, "bound")
	terminal := appendEvent(turn, "done", "", 0, "")
	appendEvent(turn, "tool_result", "unique", 1, "bound")
	appendEvent(turn, "tool_call", "late", 1, "bound")
	appendEvent(turn, "tool_result", "late", 1, "bound")

	source, err := f.s.NextGraphLocalSource(ctx, GraphLocalSource{}, "manager")
	if err != nil || source.TurnID != turn.ID || source.TurnSeq != turn.Seq || source.TerminalSeq != terminal.Seq {
		t.Fatalf("unexpected source: %+v err=%v", source, err)
	}
	receipts, err := f.s.GraphLocalReceipts(ctx, source, GraphReplayReceipt{}, []string{"write"}, 32)
	if err != nil || len(receipts) != 1 || receipts[0].Seq != valid.Seq {
		t.Fatalf("unexpected automatic receipts: %+v err=%v", receipts, err)
	}
	if err := f.s.FinishGraphLocalProjection(ctx, source); err != nil {
		t.Fatal(err)
	}
	if pending, err := f.s.NextGraphLocalSource(ctx, GraphLocalSource{}, "manager"); err != nil || pending.TurnID != "" {
		t.Fatalf("finished projection was rediscovered: %+v err=%v", pending, err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if pending, err := f.s.NextGraphLocalSource(cancelled, GraphLocalSource{}, "manager"); !errors.Is(err, context.Canceled) || pending.TurnID != "" {
		t.Fatalf("cancelled scan returned work: %+v err=%v", pending, err)
	}
	if rows, err := f.s.GraphLocalReceipts(ctx, source, GraphReplayReceipt{}, []string{"write"}, 32); err != nil || len(rows) != 0 {
		t.Fatalf("retired source returned receipts: %d, %v", len(rows), err)
	}
	if _, err := f.s.GraphLocalReceipts(cancelled, source, GraphReplayReceipt{}, []string{"write"}, 32); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled receipt scan: %v", err)
	}
}

func TestAutomaticGraphPagesKeepAllPairsAcrossAWorkerFanout(t *testing.T) {
	fixture := newGraphFixture(t, false)
	turn := &Turn{ThreadID: fixture.owner, GraphTools: true, GraphLocalPending: true, Status: TurnDone}
	if err := fixture.s.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	var events []Event
	var expected []int64
	for index := range 829 {
		name := "other"
		if index%7 == 0 {
			name = "read"
			expected = append(expected, int64(2*index+2))
		}
		for _, kind := range []string{"tool_call", "tool_result"} {
			events = append(events, Event{ThreadID: turn.ThreadID, TurnID: turn.ID,
				Seq: int64(len(events) + 1), AgentID: fmt.Sprint(index / 20), WorkerGeneration: index % 2,
				ToolCallID: fmt.Sprint(index % 5), ToolReceiptScope: fmt.Sprint(index / 10), Kind: kind, Text: name + "({})"})
		}
	}
	if err := fixture.s.db.CreateInBatches(events, 64).Error; err != nil {
		t.Fatal(err)
	}
	source := GraphLocalSource{ThreadID: turn.ThreadID, TurnID: turn.ID, TurnSeq: turn.Seq, TerminalSeq: int64(len(events) + 1)}
	var cursor GraphReplayReceipt
	for {
		rows, err := fixture.s.GraphLocalReceipts(t.Context(), source, cursor, []string{"read"}, 8)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			if len(expected) == 0 || row.Seq != expected[0] || row.TurnSeq != turn.Seq || row.CallText != "read({})" {
				t.Fatalf("missing, repeated or mispaired receipt: %+v", row)
			}
			expected, cursor = expected[1:], row
		}
		if len(rows) < 8 {
			break
		}
	}
	if len(expected) != 0 {
		t.Fatalf("missing %d results", len(expected))
	}
}

func TestGraphClearRevokesAnAlreadySelectedAutomaticWrite(t *testing.T) {
	f := newGraphFixture(t, false)
	turn := &Turn{ThreadID: f.owner, Status: TurnDone, GraphTools: true, GraphLocalPending: true}
	if err := f.s.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	caller := GraphCaller{ThreadID: f.owner, TurnID: turn.ID, AutomaticLocal: true}
	if err := f.s.ClearGraph(t.Context(), f.caller(f.thread, f.turn, "manager")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.s.ApplyGraph(t.Context(), caller, graph.Batch{Todos: []graph.TodoInput{{Title: "Late change"}}}); !errors.Is(err, ErrGraphLocalProjectionClosed) {
		t.Fatalf("the old selection could repopulate a cleared graph: %v", err)
	}
}
