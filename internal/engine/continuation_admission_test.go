package engine

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

func TestFailedContinuationInputCannotBecomeRecoverableWork(t *testing.T) {
	for _, kind := range []string{"explicit goal", "scheduled check"} {
		t.Run(kind, func(t *testing.T) {
			var modelCalls atomic.Int32
			endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				modelCalls.Add(1)
				http.Error(w, "refused work must not reach a model", http.StatusBadRequest)
			}))
			defer endpoint.Close()
			e := newTestEngineAt(t, t.TempDir())
			e.cfg.Memory.Enabled = false
			e.cfg.Models.Providers[0].BaseURL = endpoint.URL
			e.cfg.Models.Providers[0].Model = "offline-continuation-admission"
			e.pool = provider.New(e.cfg)
			thread, err := e.CreateThread("Continuation admission", "", "")
			if err != nil {
				t.Fatal(err)
			}
			var start func() (*store.Turn, error)
			var schedule *store.Schedule
			if kind == "explicit goal" {
				if err := e.SetThreadGoal(thread.ID, "Confirm the persisted result"); err != nil {
					t.Fatal(err)
				}
				if err := e.BlockThreadGoal(thread.ID, "Waiting for a decision"); err != nil {
					t.Fatal(err)
				}
				start = func() (*store.Turn, error) { return e.ResumeThreadGoal(thread.ID) }
			} else {
				schedule, err = e.CreateSchedule(ScheduleInput{Kind: store.ScheduleThread, ThreadID: thread.ID,
					Title: "Continue the check", Prompt: "Read the persisted progress", EveryS: 60, CreatedBy: store.ScheduleCreatedHuman})
				if err != nil || schedule.TitleAuto {
					t.Fatalf("create explicitly titled schedule: %+v, %v", schedule, err)
				}
				start = func() (*store.Turn, error) { return e.RunScheduleNow(schedule.ID) }
			}
			fault := errors.New("injected continuation input write failure")
			if err := e.store.DB().Callback().Create().Before("gorm:create").Register("refuse-continuation-input", func(tx *gorm.DB) {
				if tx.Statement.Table == "messages" {
					_ = tx.AddError(fault)
				}
			}); err != nil {
				t.Fatal(err)
			}
			if turn, err := start(); turn != nil || !errors.Is(err, fault) {
				t.Fatalf("start returned %+v, %v", turn, err)
			}
			if e.Status(thread.ID).Running {
				t.Error("failed input write occupied the runtime")
			}
			if turns, err := e.store.ListTurns(thread.ID); err != nil || len(turns) != 0 {
				t.Errorf("failed input write left a durable turn: %+v, %v", turns, err)
			}
			if schedule != nil {
				runs, err := e.store.ListRuns(schedule.ID)
				if err != nil || len(runs) != 1 || runs[0].Status != store.ScheduleRunError || runs[0].TurnID != "" || !runs[0].Unread {
					t.Errorf("failed check must retain an unread error without a turn: %+v, %v", runs, err)
				}
			} else {
				goal, err := e.store.GetThread(thread.ID)
				if err != nil || !goal.GoalBlocked || goal.GoalBlockReason != "Waiting for a decision" || hasKind(t, e, thread.ID, KindGoalResumed) {
					t.Errorf("failed goal Play changed the paused goal or published a resume: %+v, %v", goal, err)
				}
			}
			candidates, err := e.store.StartupRecoveryCandidates(t.Context(), time.Now(), 3)
			if err != nil || len(candidates) != 0 {
				t.Fatalf("startup selected refused work: %+v, %v", candidates, err)
			}
			if err := e.Restore(t.Context(), nil); err != nil || modelCalls.Load() != 0 {
				t.Fatalf("startup restored refused work: %v, model calls=%d", err, modelCalls.Load())
			}
		})
	}
}

func TestAutomaticGoalChargesOnlyAnAdmittedContinuation(t *testing.T) {
	e := newTestEngineAt(t, t.TempDir())
	thread, err := e.CreateThread("Automatic continuation admission", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.SetThreadGoal(thread.ID, "Confirm the persisted result"); err != nil {
		t.Fatal(err)
	}
	previous := &store.Turn{ThreadID: thread.ID, Status: store.TurnDone}
	if err := e.store.CreateTurn(previous); err != nil {
		t.Fatal(err)
	}
	fault := errors.New("injected automatic continuation input write failure")
	var refused atomic.Bool
	if err := e.store.DB().Callback().Create().Before("gorm:create").Register("refuse-auto-goal-input", func(tx *gorm.DB) {
		if tx.Statement.Table == "messages" && refused.CompareAndSwap(false, true) {
			_ = tx.AddError(fault)
		}
	}); err != nil {
		t.Fatal(err)
	}

	rt := e.runtimeFor(thread.ID)
	rt.continueGoal(store.TurnDone)
	thread, err = e.store.GetThread(thread.ID)
	if err != nil || !refused.Load() || thread.GoalAutoTurns != 0 {
		t.Fatalf("failed input must leave the previous budget available: %+v, %v", thread, err)
	}
	turns, err := e.store.ListTurns(thread.ID)
	if err != nil || len(turns) != 1 || turns[0].ID != previous.ID {
		t.Fatalf("failed input left another turn: %+v, %v", turns, err)
	}

	rt.continueGoal(store.TurnDone)
	turns, err = e.store.ListTurns(thread.ID)
	if err != nil || len(turns) != 2 || !turns[1].GoalContinue {
		t.Fatalf("retry did not admit exactly one continuation: %+v, %v", turns, err)
	}
	thread, err = e.store.GetThread(thread.ID)
	if err != nil || thread.GoalAutoTurns != 1 {
		t.Fatalf("the accepted continuation did not consume one budget: %+v, %v", thread, err)
	}
	waitSettled(t, e, thread.ID)
}
