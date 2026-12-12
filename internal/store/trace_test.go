package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestTraceMaintainsOrderAndOnlyRedactsItsPublicCopies(t *testing.T) {
	st := open(t)
	thread := &Thread{Title: "History"}
	if err := st.CreateThread(thread); err != nil {
		t.Fatal(err)
	}
	turn := &Turn{ThreadID: thread.ID, Status: TurnDone, GraphTools: true}
	if err := st.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	const payload = `{"kind":"repo","attrs":{"credential":"private-attribute","path":"public-path"}}`
	for _, row := range []Event{
		{Kind: "user_message", Text: "ordinary"},
		{Kind: "tool_result", WorkRecordPayload: true, Text: payload},
		{Kind: "engine_restart_checkpoint", Text: payload},
		{Kind: "engine_restart_checkpoint"},
	} {
		row.ThreadID, row.TurnID = thread.ID, turn.ID
		if err := st.AppendEvent(&row); err != nil {
			t.Fatal(err)
		}
	}
	for _, generation := range []int{2, 0, 1} {
		if err := st.AppendLLMCall(&LLMCall{ThreadID: thread.ID, TurnID: turn.ID, AgentID: "worker", WorkerGeneration: generation}); err != nil {
			t.Fatal(err)
		}
	}
	trace, err := st.ReadTurnTrace(t.Context(), turn.ID)
	if err != nil || trace.Turn.ID != turn.ID || len(trace.Events) != 4 || len(trace.Calls) != 3 ||
		trace.GraphUnrecorded == nil || *trace.GraphUnrecorded != 0 {
		t.Fatalf("incomplete trace: %v", err)
	}
	for index, event := range trace.Events {
		if event.Seq != int64(index+1) {
			t.Fatalf("out-of-order event %d at %d", event.Seq, index)
		}
	}
	for index, generation := range []int{2, 0, 1} {
		if trace.Calls[index].WorkerGeneration != generation {
			t.Fatalf("wrong generation at %d", index)
		}
	}
	raw, err := json.Marshal(trace)
	if err != nil || strings.Contains(string(raw), "private-attribute") || strings.Count(string(raw), "public-path") != 2 ||
		!strings.Contains(string(raw), "ordinary") || strings.Count(string(raw), `"generation"`) != 2 {
		t.Errorf("diagnostic serialization lost public fields or disclosed private data: %v", err)
	}
	if trace.Events[1].Text != payload || trace.Events[2].Text != payload || trace.Events[3].DiagnosticText() != "" {
		t.Error("public serialization modified the source or expanded a hidden checkpoint")
	}
	rows, err := st.ListTurnEvents(turn.ID)
	if err != nil || len(rows) != 4 || rows[1].Text != payload || rows[2].Text != payload {
		t.Errorf("trace changed recovery inputs: %v", err)
	}
}

func TestTraceNeverReturnsPartialDataAfterAReadFailure(t *testing.T) {
	for _, target := range []string{"missing", "cancelled", "turns", "events", "calls", "graph", "ordinary"} {
		t.Run(target, func(t *testing.T) {
			st := open(t)
			thread := &Thread{Title: "Private store"}
			if err := st.CreateThread(thread); err != nil {
				t.Fatal(err)
			}
			turn := &Turn{ThreadID: thread.ID, GraphTools: target != "ordinary"}
			if err := st.CreateTurn(turn); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var want error
			switch target {
			case "missing":
				turn.ID, want = "missing", ErrNotFound
			case "cancelled":
				cancel()
				want = context.Canceled
			case "turns", "events", "calls":
				table := map[string]any{"turns": &Turn{}, "events": &Event{}, "calls": &LLMCall{}}[target]
				if err := st.DB().Migrator().DropTable(table); err != nil {
					t.Fatal(err)
				}
			case "graph":
				if err := st.DB().Exec("ALTER TABLE events RENAME COLUMN graph_write TO missing_write").Error; err != nil {
					t.Fatal(err)
				}
			}
			trace, err := st.ReadTurnTrace(ctx, turn.ID)
			if target == "ordinary" {
				if err != nil || trace.GraphUnrecorded != nil || len(trace.Events) != 0 || len(trace.Calls) != 0 {
					t.Errorf("empty trace invented graph results: %v", err)
				}
				return
			}
			if trace != nil || err == nil || (want != nil && !errors.Is(err, want)) {
				t.Errorf("trace available=%v, error=%v, expected=%v", trace != nil, err, want)
			}
		})
	}
}
