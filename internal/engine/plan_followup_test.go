package engine

import (
	"errors"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

// This is also the path after a successful implementation or failed check.
// A plan's approval covers its body, not the other messages left by Stop.
func TestPlanningFollowupStaysQueuedAfterLeavingPlanning(t *testing.T) {
	for _, status := range []string{store.TurnDone, store.TurnError} {
		t.Run(status, func(t *testing.T) {
			e := newTestEngine(t)
			th, err := e.CreateThread("Pending work", "", "")
			if err != nil {
				t.Fatal(err)
			}
			id := th.ID
			if err := e.SetPlanMode(id, true); err != nil {
				t.Fatal(err)
			}
			pending, err := e.Store().EnqueueFollowup(id, "Compare the remaining records.")
			if err != nil {
				t.Fatal(err)
			}
			if err := e.SetPlanMode(id, false); err != nil {
				t.Fatal(err)
			}
			next, err := e.Store().EnqueueFollowup(id, "Ordinary later request.")
			if err != nil {
				t.Fatal(err)
			}
			rt := e.runtimeFor(id)
			if rt.flushFollowup(status, "") {
				t.Fatal("a planning-only request automatically started with execution tools")
			}
			turns, err := e.Store().ListTurns(id)
			if err != nil || len(turns) != 0 {
				t.Fatalf("unexpected starts: %+v %v", turns, err)
			}
			items, err := e.ListFollowups(id)
			if err != nil || len(items) != 2 || items[0].ID != pending.ID || items[1].ID != next.ID {
				t.Fatalf("queue order changed: %+v %v", items, err)
			}
			if err := e.DeleteFollowup(id, pending.ID); err != nil {
				t.Fatal(err)
			}
			if !rt.flushFollowup(status, "") {
				t.Fatal("ordinary queued work was blocked")
			}
			turns, err = e.Store().ListTurns(id)
			if err != nil || len(turns) != 1 || turns[0].UserText != next.Text {
				t.Fatalf("wrong input: %+v %v", turns, err)
			}
			waitForTurn(t, e, turns[0].ID)
		})
	}
}

// When the requested queue is already idle, delivery falls back to starting
// a new turn. Switch mode after the first snapshot and before that fallback.
func TestPlanningFollowupDoesNotGainExecutionWhileFallingBackToIdle(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("Concurrent delivery", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.SetPlanMode(th.ID, true); err != nil {
		t.Fatal(err)
	}
	var fired atomic.Bool
	db := e.Store().DB()
	if err := db.Callback().Query().After("gorm:query").Register("test:leave_planning_during_idle_queue", func(tx *gorm.DB) {
		current, ok := tx.Statement.Dest.(*store.Thread)
		if !ok || current.ID != th.ID || !current.PlanMode || !fired.CompareAndSwap(false, true) {
			return
		}
		if err := e.SetPlanMode(th.ID, false); err != nil {
			_ = tx.AddError(err)
		}
	}); err != nil {
		t.Fatal(err)
	}
	got, err := e.DeliverComposerInput(th.ID, DeliveryQueue, "", "", UserInput{Text: "Inspect the remaining entries."})
	if !fired.Load() || !errors.Is(err, store.ErrFollowupPlanning) || got.Turn != nil || got.Followup != nil {
		t.Fatalf("widened request: %+v %v changed=%t", got, err, fired.Load())
	}
	if rows, err := e.Store().ListTurns(th.ID); err != nil || len(rows) != 0 {
		t.Fatalf("unexpected turn: %+v %v", rows, err)
	}
}

func TestPlanningFollowupValidatesTheThreadAndInputBeforeQueuing(t *testing.T) {
	e := newTestEngine(t)
	if _, err := e.EnqueueFollowup("missing", "Check records"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing thread: %v", err)
	}
	th, err := e.CreateThread("Validate planning input", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.SetPlanMode(th.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := e.EnqueueFollowup(th.ID, " "); err == nil || errors.Is(err, ErrIdle) {
		t.Fatalf("empty input: %v", err)
	}
	if items, err := e.ListFollowups(th.ID); err != nil || len(items) != 0 {
		t.Fatalf("invalid input queued: %v %v", items, err)
	}
}

// An ordinary queued message can be rewritten during planning. The mode
// can change between the initial read and the update of that same row.
func TestPlanningFollowupEditCannotGainExecutionWhenPlanningEndsDuringSave(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("Editing while planning", "", "")
	if err != nil {
		t.Fatal(err)
	}
	original, err := e.Store().EnqueueFollowup(th.ID, "First request")
	if err != nil || !original.ExecutionAllowed {
		t.Fatalf("initial request: %+v %v", original, err)
	}
	if err := e.SetPlanMode(th.ID, true); err != nil {
		t.Fatal(err)
	}
	var fired atomic.Bool
	if err := e.Store().DB().Callback().Query().After("gorm:query").Register("test:leave_planning_during_queue_edit", func(tx *gorm.DB) {
		current, ok := tx.Statement.Dest.(*store.Followup)
		if !ok || current.ID != original.ID || !fired.CompareAndSwap(false, true) {
			return
		}
		if err := e.SetPlanMode(th.ID, false); err != nil {
			_ = tx.AddError(err)
		}
	}); err != nil {
		t.Fatal(err)
	}
	revised, err := e.RequeueFollowup(th.ID, original.ID, "Revised during planning")
	if err != nil || !fired.Load() || revised.Seq <= original.Seq {
		t.Fatalf("edit: %+v %v changed=%t", revised, err, fired.Load())
	}
	if turn, err := e.SteerFollowup(th.ID, original.ID); turn != nil || !errors.Is(err, store.ErrFollowupPlanning) {
		t.Fatalf("updated request gained execution=%t, started=%t err=%v", revised.ExecutionAllowed, turn != nil, err)
	}
	if kept, err := e.Store().GetFollowup(th.ID, original.ID); err != nil || kept.ExecutionAllowed || kept.Text != revised.Text {
		t.Fatalf("missing edit: %+v %v", kept, err)
	}
}
