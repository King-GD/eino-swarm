package engine

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

// Reopen the database between the private deferral and its public receipt.
// Older engines could also save a Continue checkpoint in this state.
func TestBlockedAnswerCrashRecovery(t *testing.T) {
	for _, tc := range []struct {
		name                                      string
		checkpoint, worker, scheduled, executed   bool
		lastAttempt, exhausted, collected, closed bool
		capDetail, wantPause                      string
	}{
		{name: "ordinary"},
		{name: "refused on last attempt", lastAttempt: true},
		{name: "empty checkpoint", checkpoint: true},
		{name: "named checkpoint", checkpoint: true, capDetail: "security_guard"},
		{name: "uncollected worker", worker: true, wantPause: "forbidden"},
		{name: "worker with checkpoint", worker: true, checkpoint: true, wantPause: "forbidden"},
		{name: "collected worker", worker: true, checkpoint: true, collected: true},
		{name: "closed worker", worker: true, checkpoint: true, closed: true},
		{name: "preserve named refusal", worker: true, checkpoint: true, capDetail: "content_filter", wantPause: "content_filter"},
		{name: "scheduled without execution", scheduled: true, checkpoint: true},
		{name: "scheduled with execution", scheduled: true, executed: true, checkpoint: true, wantPause: "forbidden"},
		{name: "request budget exhausted", exhausted: true, wantPause: "unavailable"},
		{name: "exhausted checkpoint", exhausted: true, checkpoint: true, capDetail: "unavailable", wantPause: "unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, managers, checks := newScheduleAnswerTimingFixture(t, 5, 5, func(w http.ResponseWriter, _ *http.Request, _ int32) {
				w.WriteHeader(http.StatusForbidden)
			})
			th, err := e.CreateThread("interrupted verification", "", "")
			if err != nil {
				t.Fatal(err)
			}
			if tc.scheduled {
				mustCreateWake(t, e, th.ID)
			}
			turn := mustStoredTurn(t, e, th.ID, store.Turn{ScheduleContinue: tc.scheduled})
			record := func(kind, agent, role, text string) {
				t.Helper()
				if err := e.store.AppendEvent(&store.Event{ThreadID: th.ID, TurnID: turn.ID, Kind: kind, AgentID: agent, Role: role, Text: text}); err != nil {
					t.Fatal(err)
				}
			}
			if tc.worker {
				record("spawned", "worker-1", "worker", "check")
				record("finished", "worker-1", "worker", "done")
			}
			if tc.executed {
				record("tool_result", swarm.DefaultManagerID, "", "observed")
			}
			reg := swarm.NewRegistry()
			_, release := ownManagerTestFixture(t.Context(), e.runtimeFor(th.ID), turn.ID, reg)
			const id = "interrupted-verification"
			row, failure := e.savePendingScheduleAnswer(turn, "answer", id, pendingScheduleAnswer{AnswerID: id, Text: []string{timingFixtureAnswer}})
			release()
			reg.Close()
			if failure != nil {
				t.Fatal(failure)
			}
			attempts, failures := 1, 0
			var retry time.Time
			if tc.lastAttempt {
				attempts = config.DefaultScheduleAnswerAttempts
			}
			if tc.exhausted {
				attempts, failures = config.DefaultScheduleAnswerFailures, config.DefaultScheduleAnswerFailures
				retry = time.Now().Add(time.Hour)
			}
			if err := e.store.SetScheduleAnswerRecovery(row.ID, attempts, failures, 0, retry, true); err != nil {
				t.Fatal(err)
			}
			if tc.checkpoint {
				pause, _ := json.Marshal(iterationPause{Extend: 20, Reason: "classification_deferred", Detail: tc.capDetail, PauseID: "previous"})
				record(KindMaxIterations, swarm.DefaultManagerID, "", string(pause))
				checkpoint := restartCheckpoint{Version: 1, Pause: "cap", CapReason: "classification_deferred", CapDetail: tc.capDetail}
				if tc.worker {
					checkpoint.Workers = []swarm.WorkerCheckpoint{{ID: "worker-1", Role: "worker", Finished: true, Generation: 1, Result: "done", Collected: tc.collected, CloseRequested: tc.closed}}
				}
				cp, _ := json.Marshal(checkpoint)
				record(KindRestartCheckpoint, "", "", string(cp))
			}
			e.Shutdown()
			if err := e.store.Close(); err != nil {
				t.Fatal(err)
			}
			next := openRestartReplayEngine(t, e.cfg)
			if count, err := next.ResumeOrphanedTurns(); err != nil || count != 1 {
				t.Fatalf("resume=%d error=%v", count, err)
			}
			defer func() { _ = next.Interrupt(th.ID) }()
			waitRestartState(t, func() bool {
				got, err := next.store.GetTurn(turn.ID)
				if err != nil {
					t.Fatal(err)
				}
				return next.Status(th.ID).AwaitingContinue || got.Status != store.TurnRunning
			})
			if managers.Load() != 0 || checks.Load() != 0 {
				t.Fatalf("managers=%d checks=%d", managers.Load(), checks.Load())
			}
			status := next.Status(th.ID)
			if tc.wantPause == "" {
				got, err := next.store.GetTurn(turn.ID)
				if err != nil || got.Status != store.TurnError || got.Error != modelRequestBlocked || got.Final != "" || status.AwaitingContinue {
					t.Fatalf("turn=%+v status=%+v error=%v", got, status, err)
				}
				saved, err := next.store.GetPendingScheduleAnswer(id)
				if err != nil || saved.State != "rejected" || saved.Payload != "" {
					t.Fatalf("unsettled candidate=%+v error=%v", saved, err)
				}
				return
			}
			if !status.AwaitingContinue || status.ContinuePauseID == "" || status.ContinuePauseID == "previous" {
				t.Fatalf("missing new pause: %+v", status)
			}
			waitRestartState(t, func() bool {
				events, err := next.store.ListTurnEvents(turn.ID)
				if err != nil {
					t.Fatal(err)
				}
				for _, ev := range events {
					var pause iterationPause
					if ev.Kind == KindMaxIterations && json.Unmarshal([]byte(ev.Text), &pause) == nil && pause.PauseID == status.ContinuePauseID {
						if pause.Reason != "classification_deferred" || pause.Detail != tc.wantPause {
							t.Fatalf("pause=%+v want %s", pause, tc.wantPause)
						}
						return true
					}
				}
				return false
			})
		})
	}
}

func TestDeferredAnswerOwnerReportsUnreadableExecution(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("execution read failure", "", "")
	if err != nil {
		t.Fatal(err)
	}
	mustCreateWake(t, e, th.ID)
	turn := mustStoredTurn(t, e, th.ID, store.Turn{ScheduleContinue: true})
	fault := errors.New("execution evidence unreadable")
	if err := e.store.DB().Callback().Row().Before("gorm:row").Register("refuse_scheduled_execution", func(tx *gorm.DB) {
		if tx.Statement.Table == "events" {
			tx.AddError(fault)
		}
	}); err != nil {
		t.Fatal(err)
	}
	reg := swarm.NewRegistry()
	defer reg.Close()
	pause := &restartCheckpoint{Pause: "cap", CapReason: "classification_deferred"}
	if drop, err := e.runtimeFor(th.ID).restoreBlockedAnswerPause(turn, pause, "forbidden", reg); drop || !errors.Is(err, fault) {
		t.Fatalf("drop=%v error=%v", drop, err)
	}
}

func TestRestoredAnswerDetailRequiresBlockedState(t *testing.T) {
	for _, row := range []store.PendingScheduleAnswer{
		{State: "pending", Attempts: 1},
		{State: "deferred"},
		{State: "deferred", Attempts: 1, ClassificationFailures: 1},
		{State: "deferred", Attempts: 1, ClassificationInvalids: 1},
		{State: "deferred", Attempts: 1, RetryAt: time.Now()},
	} {
		if got := restoredAnswerDetail(&row, nil); got != "" {
			t.Fatalf("row=%+v recovered as %q", row, got)
		}
	}
}
