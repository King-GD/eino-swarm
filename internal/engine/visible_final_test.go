package engine

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// Claim must refuse Stop, an already consumed receipt, and a deleted turn
// without appending another durable repair allowance.
func TestClaimVisibleFinalRepairHonorsStopDuplicateAndDroppedTurn(t *testing.T) {
	for _, tc := range []struct {
		name string
		prep func(*testing.T, *Engine, *store.Thread, *store.Turn)
		want error
	}{
		{
			name: "stop requested",
			prep: func(t *testing.T, e *Engine, th *store.Thread, turn *store.Turn) {
				if err := e.store.AppendEvent(&store.Event{
					ThreadID: th.ID, TurnID: turn.ID, Kind: KindUserStopRequested, Text: "Stop requested by the user.",
				}); err != nil {
					t.Fatal(err)
				}
			},
			want: context.Canceled,
		},
		{
			name: "duplicate receipt",
			prep: func(t *testing.T, e *Engine, th *store.Thread, turn *store.Turn) {
				if err := e.store.AppendEvent(&store.Event{
					ThreadID: th.ID, TurnID: turn.ID, Kind: KindModelRetry, AgentID: "manager",
					Text: `{"reason":"reasoning_only_final"}`,
				}); err != nil {
					t.Fatal(err)
				}
			},
			want: errEmptyVisibleFinal,
		},
		{
			name: "dropped turn",
			prep: func(t *testing.T, e *Engine, th *store.Thread, turn *store.Turn) {
				e.recordMu.Lock()
				e.droppedTurns[turn.ID] = struct{}{}
				e.recordMu.Unlock()
			},
			want: errEmptyVisibleFinal,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newTestEngine(t)
			th, _ := e.CreateThread("visible final claim", "", "")
			turn := mustStoredTurn(t, e, th.ID, store.Turn{})
			tc.prep(t, e, th, turn)
			before, err := e.store.ListTurnEvents(turn.ID)
			if err != nil {
				t.Fatal(err)
			}
			err = e.runtimeFor(th.ID).claimVisibleFinalRepair(t.Context(), turn)
			if !errors.Is(err, tc.want) {
				t.Fatalf("claim err=%v want %v", err, tc.want)
			}
			after, err := e.store.ListTurnEvents(turn.ID)
			if err != nil {
				t.Fatal(err)
			}
			if len(after) != len(before) {
				t.Fatalf("claim appended another receipt: before=%d after=%d", len(before), len(after))
			}
			for _, event := range after {
				if event.Kind != KindModelRetry {
					continue
				}
				var body struct{ Reason string }
				if json.Unmarshal([]byte(event.Text), &body) == nil && body.Reason == visibleFinalRetryReason &&
					tc.name != "duplicate receipt" {
					t.Fatalf("unexpected repair receipt after refusal: %+v", event)
				}
			}
		})
	}
}
