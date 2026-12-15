package engine

import (
	"errors"
	"reflect"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

// Changing mode after the last read must leave replay and its current
// worker owner intact. Refusing a later model request is already too late.
func TestEditingAfterPlanningChangesKeepsHistoryAndWaitingWork(t *testing.T) {
	for _, tc := range []struct {
		name     string
		planning bool
	}{{"leave", true}, {"enter", false}} {
		t.Run(tc.name, func(t *testing.T) {
			e := newTestEngine(t)
			th, rt, parked, original := parkedRewindSource(t, e)
			if err := e.SetPlanMode(th.ID, tc.planning); err != nil {
				t.Fatal(err)
			}
			s := e.Store()
			row, err := s.EnqueueFollowupInput(th.ID, "Pending message", nil, nil, tc.planning)
			if err != nil {
				t.Fatal(err)
			}
			before, err := s.ListEvents(th.ID, 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			messages, err := s.ListMessages(th.ID)
			if err != nil {
				t.Fatal(err)
			}
			sub := e.Subscribe(th.ID)
			defer sub.Close()
			var reads atomic.Int32
			var switched atomic.Bool
			if err := s.DB().Callback().Query().After("gorm:query").Register("test:change_mode_after_edit_read", func(tx *gorm.DB) {
				current, ok := tx.Statement.Dest.(*store.Thread)
				if !ok || current.ID != th.ID || reads.Add(1) != 2 {
					return
				}
				if err := e.SetPlanMode(th.ID, !tc.planning); err != nil {
					_ = tx.AddError(err)
					return
				}
				switched.Store(true)
			}); err != nil {
				t.Fatal(err)
			}
			next, startErr := e.StartTurnInput(th.ID, UserInput{FromEventSeq: original.Seq, Text: "Review this item once more."})
			if !switched.Load() {
				t.Fatalf("did not switch after preparing the edit: reads=%d err=%v", reads.Load(), startErr)
			}
			if next != nil {
				waitSettled(t, e, th.ID)
			}
			recorded, err := s.ListEvents(th.ID, 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			left, err := s.ListFollowups(th.ID)
			if err != nil {
				t.Fatal(err)
			}
			markers := 0
			for _, ev := range recorded {
				if ev.Kind == KindRewound {
					markers++
				}
			}
			_, retainedErr := s.GetTurn(original.TurnID)
			if next != nil || !errors.Is(startErr, store.ErrPlanChanged) || retainedErr != nil || markers != 0 || len(left) != 1 || left[0].ID != row.ID {
				t.Fatalf("accepted=%v err=%v retained=%v rewinds=%d queue=%d", next != nil, startErr, retainedErr == nil, markers, len(left))
			}
			if len(recorded) != len(before)+1 || !reflect.DeepEqual(before, recorded[:len(before)]) {
				t.Fatal("lost the original transcript or omitted the mode change")
			}
			if got, err := s.ListMessages(th.ID); err != nil || !reflect.DeepEqual(got, messages) {
				t.Fatal("changed replay", err)
			}
			expected := KindPlan
			if tc.planning {
				expected = KindPlanCancelled
			}
			if last := recorded[len(before)]; last.Kind != expected {
				t.Fatalf("last event %s", last.Kind)
			}
			select {
			case ev := <-sub.C:
				if ev.Kind != expected {
					t.Fatalf("unexpected event %s", ev.Kind)
				}
			default:
				t.Fatal("missing mode change")
			}
			select {
			case ev := <-sub.C:
				t.Fatalf("unexpected publication %s", ev.Kind)
			default:
			}
			rt.mu.Lock()
			same := rt.parked == parked && rt.turnID == original.TurnID
			rt.mu.Unlock()
			if !same {
				t.Fatal("lost the parked worker owner")
			}
			// A fresh edit using the current mode remains possible.
			retry, err := e.StartTurnInput(th.ID, UserInput{FromEventSeq: original.Seq, Text: "A new replacement."})
			if err != nil || retry == nil || retry.PlanModeAtStart == nil || *retry.PlanModeAtStart == tc.planning {
				t.Fatal("fresh edit", retry, err)
			}
			if done := waitForTurn(t, e, retry.ID); done.Status != store.TurnDone {
				t.Fatal(done.Status, done.Error)
			}
			waitSettled(t, e, th.ID)
		})
	}
}
