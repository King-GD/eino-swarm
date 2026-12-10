package engine

import (
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

// Once Chat has opened a running check, closing or switching the view before
// the model finishes must retain the result for its next conversation replay.
func TestAutomaticQuietCheckRemembersAnOpenTranscript(t *testing.T) {
	for _, test := range []struct {
		name                  string
		viewBefore, viewLate  bool
		closeBefore, keepView bool
		secondView            bool
		wantQuiet             bool
	}{
		{name: "opened before fire", viewBefore: true},
		{name: "opened after report", viewLate: true},
		{name: "view still open", viewBefore: true, keepView: true},
		{name: "another client remains open", viewBefore: true, closeBefore: true, secondView: true},
		{name: "closed before fire", viewBefore: true, closeBefore: true, wantQuiet: true},
		{name: "ordinary subscription only", wantQuiet: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			postReport, finish := make(chan struct{}), make(chan struct{})
			var release sync.Once
			releaseModel := func() { release.Do(func() { close(finish) }) }
			e, _ := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, r *http.Request, step int, req scheduleCompletionRequest) {
				if step == 1 {
					writeScheduleCompletionTool(w, req, ToolReportSchedule, `{"findings":""}`)
					return
				}
				if step == 2 {
					acknowledged := false
					for _, message := range req.Messages {
						acknowledged = acknowledged || (message.ToolCallID == "scheduled-completion-call" && strings.Contains(message.Content, `"quiet":true`))
					}
					if !acknowledged {
						t.Error("model did not receive its quiet report tool result")
					}
					close(postReport)
					select {
					case <-finish:
					case <-r.Context().Done():
						return
					}
				}
				writeContextFlowReply(w, req.Stream, map[string]any{"content": "Verification completed."}, "stop")
			})
			defer releaseModel()
			clock := newScheduleClock()
			e.now = clock.Now
			thread, err := e.CreateThread("Verification", "", "")
			if err != nil {
				t.Fatal(err)
			}
			// Replay/diagnostic streams must not imply that a human opened Chat.
			sub := e.Subscribe(thread.ID)
			defer sub.Close()
			closeView := func() {}
			if test.viewBefore {
				closeView = e.ObserveTranscript(thread.ID)
				defer closeView()
			}
			if test.secondView {
				closeSecond := e.ObserveTranscript(thread.ID)
				defer closeSecond()
			}
			if test.closeBefore {
				closeView()
				closeView()
			}
			armDueWake(t, e, clock, thread.ID, 60)
			e.fireDueSchedules()
			turn := onlyContextFlowTurn(t, e, thread.ID)
			select {
			case <-postReport:
			case <-time.After(5 * time.Second):
				t.Fatal("check did not reach the model round after reporting")
			}
			if !e.Status(thread.ID).Running {
				t.Fatal("an empty report ended the running check")
			}
			if test.viewLate {
				closeView = e.ObserveTranscript(thread.ID)
				defer closeView()
			}
			if !test.keepView {
				closeView()
			}
			releaseModel()
			run := waitForScheduleRun(t, e, turn.ScheduleRunID)
			settled := waitForTurn(t, e, turn.ID)
			if settled.Quiet != test.wantQuiet || settled.ScheduleResultVisible == test.wantQuiet || run.Status != store.ScheduleRunQuiet || run.Unread {
				t.Fatalf("turn visibility or run outcome incorrect: turn=%+v run=%+v", settled, run)
			}
			if !hasKind(t, e, thread.ID, KindScheduleReport) {
				t.Fatal("the tool report was not published before the scheduled terminal")
			}
			// A cold open after completion must not retroactively expose a
			// background run. Compare the replay decision to the terminal delivered live.
			closeReplay := e.ObserveTranscript(thread.ID)
			defer closeReplay()
			assertScheduleTerminal(t, e, sub, settled, test.wantQuiet)
			updated, err := e.Store().GetTurn(turn.ID)
			if err != nil || updated.ScheduleResultVisible == test.wantQuiet || updated.Quiet != test.wantQuiet {
				t.Fatalf("opening history changed the completed check: turn=%+v err=%v", updated, err)
			}
		})
	}
}

func assertScheduleTerminal(t *testing.T, e *Engine, sub *Subscription, turn *store.Turn, wantQuiet bool) {
	t.Helper()
	var delivered store.Event
	deadline := time.After(5 * time.Second)
	for delivered.Seq == 0 {
		select {
		case ev := <-sub.C:
			if ev.TurnID == turn.ID && ev.Kind == swarm.NotifyDone.String() && isManagerAgent(ev.AgentID) {
				delivered = ev
			}
		case <-deadline:
			t.Fatal("did not receive the scheduled terminal")
		}
	}
	if delivered.ScheduleQuiet == nil || *delivered.ScheduleQuiet != wantQuiet || delivered.Completion {
		t.Fatalf("unexpected delivered terminal: %+v", delivered)
	}
	stored, err := e.Replay(turn.ThreadID, delivered.Seq-1)
	if err != nil || len(stored) == 0 || stored[0].Seq != delivered.Seq || stored[0].ScheduleQuiet == nil || *stored[0].ScheduleQuiet != wantQuiet || stored[0].Completion {
		t.Fatalf("replay changed terminal visibility: events=%+v err=%v", stored, err)
	}
}

func TestManualStandaloneEmptyCheckStaysAccessible(t *testing.T) {
	provider.SetMockScheduleQuiet(true)
	t.Cleanup(func() { provider.SetMockScheduleQuiet(false) })
	e := newTestEngine(t)
	row, err := e.CreateSchedule(ScheduleInput{
		Kind: store.ScheduleStandalone, Title: "Verification", Prompt: scheduleWaitPrompt,
		EveryS: 60, CreatedBy: store.ScheduleCreatedHuman,
	})
	if err != nil {
		t.Fatal(err)
	}
	turn, err := e.RunScheduleNow(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	run := waitForScheduleRun(t, e, turn.ScheduleRunID)
	settled := waitForTurn(t, e, turn.ID)
	thread, err := e.Store().GetThread(turn.ThreadID)
	if err != nil || thread.Archived || thread.CompletedSeq != 0 || settled.Quiet || run.Status != store.ScheduleRunQuiet || run.Unread {
		t.Fatalf("manual result became inaccessible or added attention: thread=%+v turn=%+v run=%+v err=%v", thread, settled, run, err)
	}
}

func TestScheduleRestorationKeepsObservedAndSettledChatDecisions(t *testing.T) {
	for _, test := range []struct {
		name         string
		observed     bool
		terminal     bool
		openRecovery bool
		wantQuiet    bool
	}{
		{name: "resumed after an observer left", observed: true},
		{name: "converged an observed terminal", observed: true, terminal: true},
		{name: "cold open cannot change stored terminal", terminal: true, openRecovery: true, wantQuiet: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			provider.SetMockScheduleQuiet(true)
			t.Cleanup(func() { provider.SetMockScheduleQuiet(false) })
			dir := t.TempDir()
			before := newTestEngineAt(t, dir)
			thread, err := before.CreateThread("Verification", "", "")
			if err != nil {
				t.Fatal(err)
			}
			row, err := before.CreateSchedule(ScheduleInput{
				Kind: store.ScheduleThread, Title: "Verification", Prompt: scheduleWaitPrompt,
				ThreadID: thread.ID, EveryS: 60, CreatedBy: store.ScheduleCreatedHuman,
			})
			if err != nil {
				t.Fatal(err)
			}
			run := &store.ScheduleRun{ScheduleID: row.ID, ThreadID: thread.ID}
			if err := before.Store().CreateRun(run); err != nil {
				t.Fatal(err)
			}
			turn := &store.Turn{ThreadID: thread.ID, ProviderID: thread.ProviderID,
				ScheduleContinue: true, ScheduleRunID: run.ID, UserText: ScheduleContinueText(row.Prompt)}
			if err := before.withScheduleTurnVisibility(turn, false, func() error { return before.Store().CreateTurn(turn) }); err != nil {
				t.Fatal(err)
			}
			if err := before.Store().BindRunIfUnbound(thread.ID, turn.ID, run.ID); err != nil {
				t.Fatal(err)
			}
			if err := before.Store().AppendMessages(thread.ID, turn.ID, []store.Message{
				{Role: "user", Source: "schedule", Content: turn.UserText},
			}); err != nil {
				t.Fatal(err)
			}
			if test.observed {
				closeView := before.ObserveTranscript(thread.ID)
				closeView()
			}
			if test.terminal {
				// This receipt is durable, while the crash leaves FinishTurn
				// and the run's disposition unwritten.
				before.record(store.Event{ThreadID: thread.ID, TurnID: turn.ID, Kind: KindScheduleReport, Text: `{"findings":"","quiet":true}`})
				before.recordTurnTerminal(turn, &store.Event{ThreadID: thread.ID, TurnID: turn.ID, Kind: swarm.NotifyDone.String(), Text: "Verification completed."})
			}
			before.Shutdown()
			after := newTestEngineAt(t, dir)
			if test.openRecovery {
				closeView := after.ObserveTranscript(thread.ID)
				defer closeView()
			}
			count, err := after.ResumeOrphanedTurns()
			wantCount := 1
			if test.terminal {
				wantCount = 0
			}
			if err != nil || count != wantCount {
				t.Fatalf("unexpected restored turns=%d err=%v", count, err)
			}
			settledRun := waitForScheduleRun(t, after, run.ID)
			settled := waitForTurn(t, after, turn.ID)
			if settled.Quiet != test.wantQuiet || settled.ScheduleResultVisible != test.observed || settledRun.Status != store.ScheduleRunQuiet || settledRun.Unread {
				t.Fatalf("restore changed the recorded visibility: turn=%+v run=%+v", settled, settledRun)
			}
		})
	}
}

func TestScheduledVisibilityLookupFailureKeepsTheTerminalVisible(t *testing.T) {
	e := newTestEngineAt(t, t.TempDir())
	thread, err := e.CreateThread("Verification", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := &store.Turn{ThreadID: thread.ID, ScheduleContinue: true}
	if err := e.withScheduleTurnVisibility(turn, false, func() error { return e.Store().CreateTurn(turn) }); err != nil {
		t.Fatal(err)
	}
	// Losing the visibility read cannot establish that a check went unwatched.
	db := e.Store().DB()
	if err := db.Callback().Query().Before("gorm:query").Register(t.Name(), func(tx *gorm.DB) {
		if tx.Statement.Table == "turns" {
			tx.AddError(errors.New("visibility read unavailable"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	e.record(store.Event{ThreadID: thread.ID, TurnID: turn.ID, Kind: KindScheduleReport, Text: `{"findings":"","quiet":true}`})
	terminal := store.Event{ThreadID: thread.ID, TurnID: turn.ID, Kind: swarm.NotifyDone.String(), Text: "Verification completed."}
	e.recordTurnTerminal(turn, &terminal)
	rows, err := e.Replay(thread.ID, 0)
	if err != nil || len(rows) != 2 || rows[1].ScheduleQuiet == nil || *rows[1].ScheduleQuiet || rows[1].Completion {
		t.Fatalf("unknown visibility hid the check or created attention: events=%+v err=%v", rows, err)
	}
}
