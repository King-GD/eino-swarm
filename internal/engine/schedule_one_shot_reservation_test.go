package engine

import (
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestReplacementCanFireAnUnboundOneShotWithoutReplayingAReceipt(t *testing.T) {
	dir := t.TempDir()
	original := newTestEngineAt(t, dir)
	clock := newScheduleClock()
	original.now = clock.Now
	wake := createReservationFixtureWake(t, original, "Restore an armed check")
	clock.Advance(wake.NextRunAt.Sub(clock.Now()))
	claims := original.claimDueSchedules()
	if len(claims) != 1 || claims[0].row.ID != wake.ID {
		t.Fatalf("expected the original process to prepare its due check: %+v", claims)
	}
	assertUnboundWakeIsUnchanged(t, original, wake)

	// A discarded Engine and a separately opened Store cannot carry an
	// in-memory claim into startup. Let the replacement's real ticker fire.
	original.Shutdown()
	if err := original.Store().Close(); err != nil {
		t.Fatal(err)
	}
	next := newTestEngineAt(t, dir)
	next.now = clock.Now
	next.cfg.Swarm.ScheduleTickMS = 3_600_000
	next.BeginRestore()
	if err := next.Restore(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	assertUnboundWakeIsUnchanged(t, next, wake)
	next.FinishRestore()
	var fired *store.ScheduleRun
	ordinaryEventually(t, func() bool {
		runs := scheduleRuns(t, next, wake.ID)
		if len(runs) != 1 || runs[0].TurnID == "" || runs[0].Status == store.ScheduleRunRunning {
			return false
		}
		fired = &runs[0]
		return true
	}, "the replacement scheduler did not complete exactly one fire")
	next.StopScheduler()
	settled, err := next.GetSchedule(wake.ID)
	if err != nil || settled.Status != store.ScheduleDone || settled.RunCount != 1 || fired.ID == claims[0].run.ID || fired.ThreadID != wake.ThreadID ||
		(fired.Status != store.ScheduleRunFindings && fired.Status != store.ScheduleRunQuiet) {
		t.Fatalf("replacement did not settle a fresh owned fire: schedule=%+v run=%+v err=%v", settled, fired, err)
	}
	turns, err := next.Store().ListTurns(wake.ThreadID)
	if err != nil || len(turns) != 1 || turns[0].ID != fired.TurnID || turns[0].ScheduleRunID != fired.ID || turns[0].Status != store.TurnDone {
		t.Fatalf("receipt does not identify the replacement's actual check: turns=%+v run=%+v err=%v", turns, fired, err)
	}
}

func TestOneShotReservationKeepsItsActiveScheduleSlotUntilBinding(t *testing.T) {
	e := newTestEngine(t)
	e.cfg.Swarm.ScheduleMaxActive = 1
	wake := createReservationFixtureWake(t, e, "Hold the active schedule slot")
	finish := pauseRunNowWhileOneShotIsReserved(t, e, wake)
	assertUnboundWakeIsUnchanged(t, e, wake)
	if turn, err := e.RunScheduleNow(wake.ID); turn != nil || !errors.Is(err, ErrSkippedBusy) {
		t.Fatalf("second Run now reused the outstanding reservation: turn=%+v err=%v", turn, err)
	}
	other, err := e.CreateThread("Other schedule target", "", "")
	if err != nil {
		t.Fatal(err)
	}
	competing := ScheduleInput{Kind: store.ScheduleThread, ThreadID: other.ID, Title: "Competing check", Prompt: "Inspect the other result.", DelayS: 60}
	if extra, err := e.CreateSchedule(competing); extra != nil || err == nil || !strings.Contains(err.Error(), "too many active schedules") {
		t.Fatalf("the reservation prematurely freed the active slot: schedule=%+v err=%v", extra, err)
	}
	turn, err := finish()
	if err != nil || turn == nil || !turn.ScheduleContinue {
		t.Fatalf("reserved check did not bind: turn=%+v err=%v", turn, err)
	}
	if _, err := e.CreateSchedule(competing); err != nil {
		t.Fatalf("binding did not free the armed schedule slot: %v", err)
	}
	waitForTurn(t, e, turn.ID)
	waitForScheduleRun(t, e, turn.ScheduleRunID)
}

func TestAutomaticOneShotReservationsCountAgainstConcurrentCapacity(t *testing.T) {
	e := newTestEngine(t)
	clock := newScheduleClock()
	e.now = clock.Now
	first := createReservationFixtureWake(t, e, "First check")
	second := createReservationFixtureWake(t, e, "Second check")
	for i, wake := range []*store.Schedule{first, second} {
		due := clock.Now().Add(time.Duration(i-1) * time.Second)
		if err := e.Store().UpdateSchedule(wake.ID, map[string]any{"next_run_at": due}); err != nil {
			t.Fatal(err)
		}
	}
	// Existing waits admitted before lowering the limit are still active. A
	// due batch must reserve only the oldest before it writes any run rows.
	e.cfg.Swarm.ScheduleMaxActive = 1
	claims := e.claimDueSchedules()
	if len(claims) != 1 || claims[0].row.ID != first.ID || len(scheduleRuns(t, e, second.ID)) != 0 {
		t.Fatalf("the due batch overbooked a provisional slot: %+v", claims)
	}
	if again := e.claimDueSchedules(); len(again) != 0 {
		t.Fatalf("another tick overbooked the same in-flight slot: %+v", again)
	}
	turn, err := e.startClaimedFire(claims[0])
	if err != nil || turn == nil {
		t.Fatalf("could not start the oldest due check: turn=%+v err=%v", turn, err)
	}
	waitForTurn(t, e, turn.ID)
	waitForScheduleRun(t, e, turn.ScheduleRunID)
	e.fireDueSchedules()
	runs := scheduleRuns(t, e, second.ID)
	if len(runs) != 1 || runs[0].TurnID == "" {
		t.Fatalf("the newer due check lost its next available slot: %+v", runs)
	}
	waitForTurn(t, e, runs[0].TurnID)
	waitForScheduleRun(t, e, runs[0].ID)
}

func TestOneShotReservationCannotBindAfterTheHumanChangesTheWait(t *testing.T) {
	for _, action := range []string{"cancel", "edit"} {
		t.Run(action, func(t *testing.T) {
			e := newTestEngine(t)
			wake := createReservationFixtureWake(t, e, "Human owns the pending wait")
			finish := pauseRunNowWhileOneShotIsReserved(t, e, wake)
			if action == "cancel" {
				if err := e.CancelSchedule(wake.ID); err != nil {
					t.Fatal(err)
				}
			} else {
				prompt := "Inspect the replacement result."
				if _, err := e.PatchScheduleFields(wake.ID, ScheduleFields{Prompt: &prompt}); err != nil {
					t.Fatal(err)
				}
			}
			changed, err := e.GetSchedule(wake.ID)
			if err != nil {
				t.Fatal(err)
			}
			if turn, err := finish(); turn != nil || !errors.Is(err, store.ErrScheduleFireChanged) {
				t.Fatalf("old reservation ignored the human's change: turn=%+v err=%v", turn, err)
			}
			assertUnboundWakeIsUnchanged(t, e, changed)
			if action == "cancel" {
				policy, _, err := e.Store().ReadThreadWakePolicy(wake.ThreadID)
				if err != nil || changed.Status != store.ScheduleCancelled || !policy.Denied {
					t.Fatalf("cancellation lost its stored authority: schedule=%+v policy=%+v err=%v", changed, policy, err)
				}
				return
			}
			turn, err := e.RunScheduleNow(wake.ID)
			if err != nil || turn == nil || turn.UserText != ScheduleContinueText(changed.Prompt) {
				t.Fatalf("revised wait could not run with its new instruction: turn=%+v err=%v", turn, err)
			}
			waitForTurn(t, e, turn.ID)
			waitForScheduleRun(t, e, turn.ScheduleRunID)
		})
	}
}

func createReservationFixtureWake(t *testing.T, e *Engine, title string) *store.Schedule {
	t.Helper()
	thread, err := e.CreateThread(title, "", "")
	if err != nil {
		t.Fatal(err)
	}
	wake, err := e.CreateSchedule(ScheduleInput{
		Kind: store.ScheduleThread, ThreadID: thread.ID, CreatedBy: store.ScheduleCreatedHuman,
		Title: title, Prompt: "Inspect the assigned result.", DelayS: 60,
	})
	if err != nil {
		t.Fatal(err)
	}
	return wake
}

func pauseRunNowWhileOneShotIsReserved(t *testing.T, e *Engine, wake *store.Schedule) func() (*store.Turn, error) {
	t.Helper()
	// Block turn preparation after the real Run now path reserves the schedule.
	rt := e.runtimeFor(wake.ThreadID)
	rt.editAdmission.Lock()
	release := sync.OnceFunc(rt.editAdmission.Unlock)
	done := make(chan struct{})
	var turn *store.Turn
	var err error
	go func() {
		defer close(done)
		turn, err = e.RunScheduleNow(wake.ID)
	}()
	join := func() {
		release()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("the Run now request did not finish after releasing preparation")
		}
	}
	t.Cleanup(join)
	ordinaryEventually(t, func() bool {
		e.fireMu.Lock()
		defer e.fireMu.Unlock()
		return e.oneShotClaims[wake.ID] != ""
	}, "Run now did not reserve the one-shot before turn preparation")
	return func() (*store.Turn, error) {
		join()
		return turn, err
	}
}

func assertUnboundWakeIsUnchanged(t *testing.T, e *Engine, wake *store.Schedule) {
	t.Helper()
	current, err := e.GetSchedule(wake.ID)
	if err != nil || !reflect.DeepEqual(current, wake) {
		t.Fatalf("unbound work changed the schedule: got=%+v want=%+v err=%v", current, wake, err)
	}
	turns, err := e.Store().ListTurns(wake.ThreadID)
	if runs := scheduleRuns(t, e, wake.ID); err != nil || len(turns) != 0 || len(runs) != 0 {
		t.Fatalf("unbound work left a durable turn or receipt: turns=%+v runs=%+v err=%v", turns, runs, err)
	}
}
