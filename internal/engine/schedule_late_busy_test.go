package engine

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestOneShotScheduleStaysDueWhenAConversationStartsAfterItsClaim(t *testing.T) {
	for _, tc := range []struct {
		name, kind string
		manual     bool
	}{
		{name: "automatic wake", kind: store.ScheduleThread},
		{name: "run now wake", kind: store.ScheduleThread, manual: true},
		{name: "automatic standalone", kind: store.ScheduleStandalone},
		{name: "run now standalone", kind: store.ScheduleStandalone, manual: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const result = "The recorded result is available."
			humanStarted := make(chan struct{})
			e, fixture := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, r *http.Request, attempt int, request scheduleCompletionRequest) {
				if attempt == 1 {
					close(humanStarted)
					<-r.Context().Done()
					return
				}
				writeContextFlowReply(w, request.Stream, map[string]any{"content": result}, "stop")
			})
			e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false
			clock := newScheduleClock()
			e.now = clock.Now
			thread, err := e.CreateThread("Assigned work", "", "")
			if err != nil {
				t.Fatal(err)
			}
			input := ScheduleInput{
				Kind: tc.kind, ThreadID: thread.ID, CreatedBy: store.ScheduleCreatedHuman,
				Title: "One-shot check", Prompt: "Check the result when ready.", DelayS: 90,
			}
			if tc.kind == store.ScheduleStandalone {
				origin, err := e.CreateThread("Schedule origin", "", "")
				if err != nil {
					t.Fatal(err)
				}
				input.ThreadID, input.OriginThreadID, input.ProviderID = "", origin.ID, thread.ProviderID
			}
			wait, err := e.CreateSchedule(input)
			if err != nil {
				t.Fatal(err)
			}
			due := clock.Now().Add(90 * time.Second)
			fields := map[string]any{"next_run_at": due}
			var priorRun *store.ScheduleRun
			var priorTime time.Time
			priorCount := 0
			if tc.kind == store.ScheduleStandalone {
				// A previously repeating job can retain its results conversation
				// when changed to one-shot. The late busy hit must keep that history.
				priorCount, priorTime = 1, clock.Now().Add(-time.Minute)
				priorRun = &store.ScheduleRun{
					ScheduleID: wait.ID, ThreadID: thread.ID, Kind: store.ScheduleStandalone,
					Status: store.ScheduleRunFindings, Summary: "Earlier result", Unread: true, EndedAt: &priorTime,
				}
				if err := e.Store().CreateRun(priorRun); err != nil {
					t.Fatal(err)
				}
				fields["run_count"], fields["last_run_at"] = priorCount, priorTime
			}
			if err := e.Store().UpdateSchedule(wait.ID, fields); err != nil {
				t.Fatal(err)
			}
			// Use the actual claim and start boundaries to place a real ordinary
			// turn between them without relying on request timing.
			var claimed claimedFire
			if tc.manual {
				claim, err := e.claimRunNow(wait.ID)
				if err != nil || claim == nil {
					t.Fatalf("claim Run now: claim=%+v err=%v", claim, err)
				}
				if !claim.row.NextRunAt.After(clock.Now()) {
					t.Fatal("Run now fixture must start before the scheduled time")
				}
				claimed = *claim
				claimed.manual = true
			} else {
				clock.Advance(due.Sub(clock.Now()))
				claims := e.claimDueSchedules()
				if len(claims) != 1 || claims[0].row.ID != wait.ID {
					t.Fatalf("tick did not claim its due one-shot: %+v", claims)
				}
				claimed = claims[0]
			}
			human, err := e.StartTurn(thread.ID, "Inspect the assigned work.")
			if err != nil {
				t.Fatal(err)
			}
			select {
			case <-humanStarted:
			case <-time.After(10 * time.Second):
				t.Fatal("ordinary turn did not enter its model request")
			}
			if turn, err := e.startAdmittedFire(claimed); !errors.Is(err, ErrSkippedBusy) || turn != nil {
				t.Fatalf("expected the human turn to win admission, turn=%+v err=%v", turn, err)
			}
			current, err := e.Store().GetSchedule(wait.ID)
			if err != nil {
				t.Fatal(err)
			}
			runs := scheduleRuns(t, e, wait.ID)
			if len(runs) != priorCount+1 {
				t.Fatalf("late busy changed the number of receipts: %+v", runs)
			}
			if skipped := runs[priorCount]; skipped.Status != store.ScheduleRunSkippedBusy || skipped.TurnID != "" ||
				skipped.ThreadID != thread.ID || skipped.Kind != tc.kind {
				t.Fatalf("late busy changed or started its run: %+v", runs)
			}
			var lastRunAt time.Time
			if current.LastRunAt != nil {
				lastRunAt = *current.LastRunAt
			}
			if current.Status != store.ScheduleActive || current.RunCount != priorCount || !lastRunAt.Equal(priorTime) || !current.NextRunAt.Equal(clock.Now()) {
				t.Fatalf("busy race consumed the one-shot without starting it: %+v", current)
			}
			if err := e.Interrupt(thread.ID); err != nil {
				t.Fatal(err)
			}
			if stopped := waitForTurn(t, e, human.ID); stopped.Status != store.TurnCancelled {
				t.Fatalf("ordinary turn was not stopped: %+v", stopped)
			}
			e.fireDueSchedules()
			turns, err := e.Store().ListTurns(thread.ID)
			if err != nil || len(turns) != 2 {
				t.Fatalf("the next idle tick did not fire the original one-shot: turns=%+v err=%v", turns, err)
			}
			runs = scheduleRuns(t, e, wait.ID)
			current, err = e.Store().GetSchedule(wait.ID)
			if err != nil || len(runs) != priorCount+2 || runs[priorCount+1].TurnID == "" || current.Status != store.ScheduleDone || current.RunCount != priorCount+1 ||
				current.LastRunAt == nil || !current.LastRunAt.Equal(clock.Now()) {
				t.Fatalf("after the idle tick, expected exactly one actual fire: schedule=%+v runs=%+v err=%v", current, runs, err)
			}
			last := runs[priorCount+1]
			retried := waitForTurn(t, e, last.TurnID)
			finding := waitForScheduleRun(t, e, last.ID)
			if !retried.ScheduleContinue || retried.ThreadID != thread.ID || retried.ScheduleRunID != finding.ID || retried.Status != store.TurnDone || retried.Final != result ||
				finding.Status != store.ScheduleRunFindings || !finding.Unread || finding.Summary != result {
				t.Fatalf("the retried one-shot did not deliver its findings: turn=%+v run=%+v", retried, finding)
			}
			if priorRun != nil {
				preserved, err := e.Store().GetRun(priorRun.ID)
				if err != nil || preserved.Status != priorRun.Status || preserved.Summary != priorRun.Summary || !preserved.Unread {
					t.Fatalf("retry changed the existing standalone findings: run=%+v err=%v", preserved, err)
				}
			}
			e.fireDueSchedules()
			if got, calls := scheduleRuns(t, e, wait.ID), len(fixture.snapshot()); len(got) != priorCount+2 || calls != 2 {
				t.Fatalf("one-shot fired again or sent extra requests: runs=%+v requests=%d", got, calls)
			}
		})
	}
}
