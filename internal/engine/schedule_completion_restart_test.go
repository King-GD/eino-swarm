package engine

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestScheduledEmptyReplyCorrectionSurvivesEngineReplacement(t *testing.T) {
	correcting := make(chan struct{})
	e, fixture := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, r *http.Request, step int, request scheduleCompletionRequest) {
		if step == 2 {
			close(correcting)
			<-r.Context().Done()
			return
		}
		writeContextFlowReply(w, request.Stream, map[string]any{"content": " "}, "stop")
	})
	e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview, e.cfg.Memory.AutoDream = false, false, false
	schedule, turn := startScheduleCompletionTurn(t, e, "run now")
	select {
	case <-correcting:
	case <-time.After(5 * time.Second):
		t.Fatal("manager never dispatched its one empty-reply correction")
	}
	if got := countScheduledEmptyCorrections(t, e, turn.ID); got != 1 {
		t.Fatalf("correction reached HTTP with %d committed allowances", got)
	}
	replacement := coldRestartReplayEngine(t, e)
	if n, err := replacement.ResumeOrphanedTurns(); err != nil || n != 1 {
		t.Fatalf("replacement did not resume the same scheduled turn: count=%d err=%v", n, err)
	}
	finished := waitRestartReplayTurn(t, replacement, turn.ID)
	run := waitForScheduleRun(t, replacement, turn.ScheduleRunID)
	if finished.Status != store.TurnError || finished.Final != "" ||
		!strings.Contains(finished.Error, "without returning text") ||
		run.Status != store.ScheduleRunError || !run.Unread {
		t.Fatalf("empty resumption lost its original result: turn=%+v run=%+v", finished, run)
	}
	if got := countScheduledEmptyCorrections(t, replacement, turn.ID); got != 1 {
		t.Errorf("replacement granted a fresh correction: %d receipts", got)
	}
	if got := len(fixture.snapshot()); got != 3 {
		t.Errorf("want original, its correction, and one resumed request, got %d", got)
	}
	if runs := scheduleRuns(t, replacement, schedule.ID); len(runs) != 1 || runs[0].ID != run.ID {
		t.Fatalf("recovery created another run: %+v", runs)
	}
}

func TestScheduledEmptyReplyCorrectionRequiresDurableReceipt(t *testing.T) {
	e, fixture := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, request scheduleCompletionRequest) {
		content := ""
		if step > 1 {
			content = "The fixture check is complete."
		}
		writeContextFlowReply(w, request.Stream, map[string]any{"content": content}, "stop")
	})
	e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview, e.cfg.Memory.AutoDream = false, false, false
	if err := e.Store().DB().Exec(`CREATE TRIGGER refuse_empty_correction BEFORE INSERT ON events
		WHEN NEW.kind = 'model_retry' AND instr(NEW.text, 'scheduled_no_activity') > 0
		BEGIN SELECT RAISE(ABORT, 'empty correction storage unavailable'); END`).Error; err != nil {
		t.Fatal(err)
	}
	_, turn := startScheduleCompletionTurn(t, e, "run now")
	got := waitForTurn(t, e, turn.ID)
	run := waitForScheduleRun(t, e, turn.ScheduleRunID)
	if got.Status != store.TurnError || got.Final != "" ||
		!strings.Contains(got.Error, "empty correction storage unavailable") ||
		run.Status != store.ScheduleRunError || !run.Unread {
		t.Errorf("receipt failure did not stop before completion: turn=%+v run=%+v", got, run)
	}
	if requests := len(fixture.snapshot()); requests != 1 {
		t.Errorf("issued %d manager requests when the first correction receipt could not be written", requests)
	}
	if receipts := countScheduledEmptyCorrections(t, e, turn.ID); receipts != 0 {
		t.Errorf("reported %d durable receipts after the store refused the insert", receipts)
	}
}

func TestScheduledEmptyReplyCorrectionCannotFollowARewoundTurn(t *testing.T) {
	e := newTestEngine(t)
	thread, err := e.CreateThread("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := plantUnfinishedTurn(t, e, thread.ID, "Inspect the current state.")
	user := store.Event{ThreadID: thread.ID, TurnID: turn.ID, Kind: KindUser, Text: turn.UserText}
	if err := e.store.AppendEvent(&user); err != nil {
		t.Fatal(err)
	}
	if err := e.applyRewind(thread.ID, user.Seq); err != nil {
		t.Fatal(err)
	}
	if err := e.runtimeFor(thread.ID).recordScheduledEmptyCorrection(t.Context(), turn); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("old turn did not refuse the correction: %v", err)
	}
	if got := countScheduledEmptyCorrections(t, e, turn.ID); got != 0 {
		t.Fatalf("late correction recreated %d receipts for the removed turn", got)
	}
}

func countScheduledEmptyCorrections(t *testing.T, e *Engine, turnID string) int {
	t.Helper()
	events, err := e.Store().ListTurnEvents(turnID)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, ev := range events {
		var receipt struct{ Reason string }
		if ev.Kind == KindModelRetry && json.Unmarshal([]byte(ev.Text), &receipt) == nil &&
			receipt.Reason == "scheduled_no_activity" {
			count++
		}
	}
	return count
}
