package engine

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/schema"
)

func TestScheduledEmptyReplyCorrectionSurvivesEngineReplacement(t *testing.T) {
	testScheduledCorrectionReplacement(t, " ", scheduledNoActivityReason, "without returning text")
}

func TestScheduledToolProseCorrectionSurvivesEngineReplacement(t *testing.T) {
	testScheduledCorrectionReplacement(t, "<function=probe></function>", scheduledToolProseReason, errScheduledToolProse.Error())
}

func testScheduledCorrectionReplacement(t *testing.T, content, reason, wantError string) {
	t.Helper()
	correcting := make(chan struct{})
	e, fixture := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, r *http.Request, step int, request scheduleCompletionRequest) {
		if step == 2 {
			close(correcting)
			<-r.Context().Done()
			return
		}
		writeContextFlowReply(w, request.Stream, map[string]any{"content": content}, "stop")
	})
	e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview, e.cfg.Memory.AutoDream = false, false, false
	schedule, turn := startScheduleCompletionTurn(t, e, "run now")
	select {
	case <-correcting:
	case <-time.After(5 * time.Second):
		t.Fatalf("manager never dispatched %s correction", reason)
	}
	if got := countScheduledCorrections(t, e, turn.ID, reason); got != 1 {
		t.Fatalf("correction reached HTTP with %d committed allowances", got)
	}
	replacement := coldRestartReplayEngine(t, e)
	if n, err := replacement.ResumeOrphanedTurns(); err != nil || n != 1 {
		t.Fatalf("replacement did not resume the same scheduled turn: count=%d err=%v", n, err)
	}
	finished := waitRestartReplayTurn(t, replacement, turn.ID)
	run := waitForScheduleRun(t, replacement, turn.ScheduleRunID)
	if finished.Status != store.TurnError || finished.Final != "" ||
		!strings.Contains(finished.Error, wantError) ||
		run.Status != store.ScheduleRunError || !run.Unread {
		t.Fatalf("resumption lost its original result: turn=%+v run=%+v", finished, run)
	}
	if got := countScheduledCorrections(t, replacement, turn.ID, reason); got != 1 {
		t.Errorf("replacement granted a fresh correction: %d receipts", got)
	}
	if got := len(fixture.snapshot()); got != 3 {
		t.Fatalf("want original, its correction, and one resumed request, got %d", got)
	}
	if runs := scheduleRuns(t, replacement, schedule.ID); len(runs) != 1 || runs[0].ID != run.ID {
		t.Fatalf("recovery created another run: %+v", runs)
	}
	if reason == scheduledToolProseReason {
		for _, msg := range fixture.snapshot()[2].Messages {
			if strings.Contains(msg.Content, content) {
				t.Fatal("rejected markup leaked into the resumed request")
			}
		}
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
	if receipts := countScheduledCorrections(t, e, turn.ID, scheduledNoActivityReason); receipts != 0 {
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
	if err := e.runtimeFor(thread.ID).recordScheduledCorrection(t.Context(), turn, scheduledNoActivityReason); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("old turn did not refuse the correction: %v", err)
	}
	if got := countScheduledCorrections(t, e, turn.ID, scheduledNoActivityReason); got != 0 {
		t.Fatalf("late correction recreated %d receipts for the removed turn", got)
	}
}

func countScheduledCorrections(t *testing.T, e *Engine, turnID, reason string) int {
	t.Helper()
	events, err := e.Store().ListTurnEvents(turnID)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, ev := range events {
		var receipt struct{ Reason string }
		if ev.Kind == KindModelRetry && json.Unmarshal([]byte(ev.Text), &receipt) == nil &&
			receipt.Reason == reason {
			count++
		}
	}
	return count
}

// Older engines could persist a private candidate and restart while its
// claims were waiting for verification. Recovery cannot bypass the gate.
func TestScheduledToolProseRejectsAPendingLegacyAnswerOnRecovery(t *testing.T) {
	t.Run("legacy candidate", func(t *testing.T) { testLegacyToolProseRecovery(t, false) })
	t.Run("refused decision and terminal cleanup", func(t *testing.T) { testLegacyToolProseRecovery(t, true) })
}

func testLegacyToolProseRecovery(t *testing.T, refuse bool) {
	t.Helper()
	const raw = "<function=inspect><parameter=scope>private-legacy-argument</parameter></function>"
	const final = "No changes found."
	started := make(chan struct{})
	e, fixture := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, r *http.Request, step int, request scheduleCompletionRequest) {
		if step == 1 {
			close(started)
			<-r.Context().Done()
			return
		}
		writeContextFlowReply(w, request.Stream, map[string]any{"content": final}, "stop")
	})
	e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview, e.cfg.Memory.AutoDream = false, false, false
	_, turn := startScheduleCompletionTurn(t, e, "run now")
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("original manager did not reach the loopback adapter")
	}
	id := storeAnswerID()
	event := store.Event{ThreadID: turn.ThreadID, TurnID: turn.ID, Kind: "agent_message", AgentID: "manager", MessageID: "old-output", Text: raw}
	message := markPendingAnswer(schema.AssistantMessage(raw, nil), id)
	if _, failure := e.savePendingScheduleAnswer(turn, "answer", id, pendingScheduleAnswer{
		AnswerID: id, Final: raw, Text: []string{raw}, Events: []store.Event{event},
		Transcript: []*schema.Message{schema.UserMessage(turn.UserText), message},
	}); failure != nil {
		t.Fatal(failure)
	}
	next := coldRestartReplayEngine(t, e)
	if refuse {
		if err := next.store.DB().Exec(`CREATE TRIGGER deny_legacy_rejection BEFORE UPDATE ON pending_schedule_answers
			WHEN NEW.state = 'rejected' BEGIN SELECT RAISE(ABORT, 'private decision unavailable'); END`).Error; err != nil {
			t.Fatal(err)
		}
	}
	if n, err := next.ResumeOrphanedTurns(); err != nil || n != 1 {
		t.Fatalf("resumed=%d err=%v", n, err)
	}
	if refuse {
		next = recoverBlockedToolProseDecision(t, next, turn, id, raw)
	}
	done := waitRestartReplayTurn(t, next, turn.ID)
	run := waitForScheduleRun(t, next, turn.ScheduleRunID)
	row, err := next.store.GetPendingScheduleAnswer(id)
	if refuse {
		if err != nil || row.State != "rejected" || row.Payload != "" || done.Status != store.TurnError || done.Final != "" ||
			run.Status != store.ScheduleRunError || !run.Unread || run.Summary != done.Error || len(fixture.snapshot()) != 1 {
			t.Fatalf("failed decision published or retried: turn=%+v run=%+v row=%+v err=%v", done, run, row, err)
		}
		return
	}
	if err != nil || row.State != "rejected" || done.Status != store.TurnDone || done.Final != final || run.Summary != final {
		t.Fatalf("legacy candidate not replaced: turn=%+v run=%+v row=%+v err=%v", done, run, row, err)
	}
	requests := fixture.snapshot()
	if len(requests) != 2 || countScheduledCorrections(t, next, turn.ID, scheduledToolProseReason) != 1 {
		t.Fatalf("manager requests=%d", len(requests))
	}
	for _, m := range requests[1].Messages {
		if strings.Contains(m.Content, "private-legacy-argument") {
			t.Fatal("legacy call was replayed into the new manager request")
		}
	}
	trace, err := next.store.ReadTurnTrace(t.Context(), turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range trace.Events {
		if ev.Kind == scheduledToolProseRejected && ev.MessageID == event.MessageID && ev.Text == raw {
			return
		}
	}
	t.Fatal("missing original output identity or text in Trace")
}

// The trigger also prevents FinishTurn from clearing the private candidate.
// The terminal event and failed run must survive the rolled-back turn update.
func recoverBlockedToolProseDecision(t *testing.T, e *Engine, turn *store.Turn, id, raw string) *Engine {
	t.Helper()
	run := waitForScheduleRun(t, e, turn.ScheduleRunID)
	if run.Status != store.ScheduleRunError || !run.Unread || run.Summary == "" || strings.Contains(run.Summary, raw) {
		t.Fatalf("private refusal did not fail the run: %+v", run)
	}
	trace, err := e.store.ReadTurnTrace(t.Context(), turn.ID)
	if err != nil || trace.Turn.Status != store.TurnRunning || trace.Turn.Final != "" {
		t.Fatalf("failed terminal transaction did not roll back: %v", err)
	}
	row, err := e.store.GetPendingScheduleAnswer(id)
	if err != nil || row.State != "pending" || row.Payload == "" {
		t.Fatalf("failed transaction lost recovery state: %+v err=%v", row, err)
	}
	var diagnostics, failures int
	for _, ev := range trace.Events {
		switch ev.Kind {
		case scheduledToolProseRejected:
			if ev.Text == raw && ev.MessageID == "old-output" {
				diagnostics++
			}
		case "error":
			if ev.Err == run.Summary && ev.Text == "" {
				failures++
			}
		case KindModelRetry, "agent_message", "done", "tool_call", "tool_result":
			t.Fatalf("failed private decision published or ran a call: %+v", ev)
		}
	}
	if diagnostics != 1 || failures != 1 {
		t.Fatalf("diagnostics=%d terminal errors=%d", diagnostics, failures)
	}
	recovered := coldRestartReplayEngine(t, e)
	if err := recovered.store.DB().Exec("DROP TRIGGER deny_legacy_rejection").Error; err != nil {
		t.Fatal(err)
	}
	if n, err := recovered.ResumeOrphanedTurns(); err != nil || n != 0 {
		t.Fatalf("terminal recovery re-executed the turn: resumed=%d err=%v", n, err)
	}
	return recovered
}
