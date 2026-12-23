package engine

import (
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

func TestRecurringScheduleRestoresBudgetWhenTargetGetsBusyAfterClaim(t *testing.T) {
	for _, tc := range []struct {
		name, status, kind string
		admissionErr       error
	}{
		{"ordinary turn", store.ScheduleActive, store.ScheduleStandalone, ErrBusy},
		{"planning starts during admission", store.ScheduleActive, store.ScheduleStandalone, store.ErrPlanChanged},
		{"human cancelled before rollback", store.ScheduleCancelled, store.ScheduleStandalone, ErrBusy},
		{"paused before rollback", store.SchedulePaused, store.ScheduleStandalone, ErrBusy},
		{"bound wake enters planning before admission", store.ScheduleActive, store.ScheduleThread, ErrBusy},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newTestEngineAt(t, t.TempDir())
			clock := newScheduleClock()
			e.now = clock.Now
			thread, err := e.CreateThread("Check results", "", "")
			if err != nil {
				t.Fatal(err)
			}
			input := ScheduleInput{
				Kind: tc.kind, Title: "Limited check",
				Prompt: scheduleWaitPrompt, EveryS: 60, MaxRuns: 2,
			}
			if tc.kind == store.ScheduleThread {
				input.ThreadID = thread.ID
			}
			row, err := e.CreateSchedule(input)
			if err != nil {
				t.Fatal(err)
			}
			last := clock.Now().Add(-time.Minute)
			prior := &store.ScheduleRun{
				ScheduleID: row.ID, ThreadID: thread.ID, Kind: tc.kind,
				Status: store.ScheduleRunFindings, EndedAt: &last,
			}
			if err := e.Store().CreateRun(prior); err != nil {
				t.Fatal(err)
			}
			if err := e.Store().UpdateSchedule(row.ID, map[string]any{
				"next_run_at": clock.Now(), "last_run_at": last, "run_count": 1, "last_check_id": prior.ID,
			}); err != nil {
				t.Fatal(err)
			}
			claims := e.claimDueSchedules()
			if len(claims) != 1 || claims[0].threadID != thread.ID {
				t.Fatalf("expected a claim on the existing result conversation: %+v", claims)
			}
			claimed, err := e.GetSchedule(row.ID)
			if err != nil || claimed.Status != store.ScheduleDone || claimed.RunCount != 2 {
				t.Fatalf("fixture did not claim the last attempt: %+v, %v", claimed, err)
			}

			if tc.admissionErr == store.ErrPlanChanged {
				var reads atomic.Int32
				err := e.Store().DB().Callback().Query().After("gorm:query").Register("test_plan_after_schedule_snapshot", func(tx *gorm.DB) {
					got, ok := tx.Statement.Dest.(*store.Thread)
					// Leave the actual admission snapshot stale. Its transaction will
					// read the new planning state before binding the run or saving input.
					if ok && got.ID == thread.ID && reads.Add(1) == 2 {
						if err := e.SetPlanMode(thread.ID, true); err != nil {
							tx.AddError(err)
						}
					}
				})
				if err != nil {
					t.Fatal(err)
				}
			} else if tc.kind == store.ScheduleThread {
				if err := e.SetPlanMode(thread.ID, true); err != nil {
					t.Fatal(err)
				}
			} else {
				provider.SetMockAskUser(true)
				t.Cleanup(func() { provider.SetMockAskUser(false) })
				ordinary, err := e.StartTurn(thread.ID, scheduleWaitPrompt)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if e.Status(thread.ID).Running {
						_ = e.Interrupt(thread.ID)
					}
					waitForTurn(t, e, ordinary.ID)
					e.runtimeFor(thread.ID).waitIdle(5 * time.Second)
				})
				ordinaryEventually(t, func() bool { return e.Status(thread.ID).AwaitingAnswer }, "ordinary turn did not reach its ask")
			}
			switch tc.status {
			case store.ScheduleCancelled:
				if err := e.CancelSchedule(row.ID); err != nil {
					t.Fatal(err)
				}
			case store.SchedulePaused:
				if err := e.Store().UpdateSchedule(row.ID, map[string]any{"status": store.SchedulePaused}); err != nil {
					t.Fatal(err)
				}
			}

			turn, startErr := e.startClaimedFire(claims[0])
			run, runErr := e.Store().GetRun(claims[0].run.ID)
			if turn != nil || !errors.Is(startErr, ErrSkippedBusy) || runErr != nil || run.Status != store.ScheduleRunSkippedBusy ||
				run.Unread || run.TurnID != "" || run.EndedAt == nil || !strings.HasSuffix(run.Summary, tc.admissionErr.Error()) {
				t.Fatalf("refused admission left the wrong receipt: turn=%+v start=%v run=%+v fetch=%v", turn, startErr, run, runErr)
			}
			got, err := e.GetSchedule(row.ID)
			if err != nil || got.Status != tc.status || got.RunCount != 1 || got.LastRunAt == nil || !got.LastRunAt.Equal(last) {
				t.Fatalf("busy claim consumed the attempt or changed a human decision: %+v, %v", got, err)
			}
			if tc.status == store.ScheduleActive && (!got.NextRunAt.Equal(clock.Now().Add(time.Minute)) || got.LastCheckID != prior.ID) {
				t.Fatalf("busy claim lost its future slot or previous check: %+v", got)
			}
			if n := countThreadKind(t, e, thread.ID, KindScheduleSkipped); n != 1 {
				t.Fatalf("refused admission recorded %d skip events", n)
			}
			if tc.admissionErr == store.ErrPlanChanged {
				if err := e.SetPlanMode(thread.ID, false); err != nil {
					t.Fatal(err)
				}
				retry, err := e.RunScheduleNow(row.ID)
				if err != nil || retry.ThreadID != thread.ID {
					t.Fatalf("retry did not use the preserved conversation and budget: %+v, %v", retry, err)
				}
				waitForTurn(t, e, retry.ID)
				waitForScheduleRun(t, e, retry.ScheduleRunID)
				final, err := e.GetSchedule(row.ID)
				if err != nil || final.Status != store.ScheduleDone || final.RunCount != 2 {
					t.Fatalf("retry did not consume the last attempt: %+v, %v", final, err)
				}
			}
		})
	}
}

func TestPatchScheduleResumesOverdueRecurringWaitAtItsNextSlot(t *testing.T) {
	e := newTestEngine(t)
	clock := newScheduleClock()
	e.now = clock.Now
	row, err := e.CreateSchedule(ScheduleInput{
		Kind: store.ScheduleStandalone, Title: "Recurring check",
		Prompt: scheduleWaitPrompt, EveryS: 60,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Store().UpdateSchedule(row.ID, map[string]any{"next_run_at": clock.Now().Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if _, err = e.PatchSchedule(row.ID, store.SchedulePaused); err != nil {
		t.Fatal(err)
	}
	clock.Advance(2 * time.Minute)
	got, err := e.PatchSchedule(row.ID, store.ScheduleActive)
	if err != nil || got.Status != store.ScheduleActive || !got.NextRunAt.Equal(clock.Now().Add(time.Minute)) {
		t.Fatalf("direct resume kept an overdue due time: %+v, %v", got, err)
	}
	again, err := e.PatchSchedule(row.ID, store.ScheduleActive)
	if err != nil || !again.UpdatedAt.Equal(got.UpdatedAt) {
		t.Fatalf("resuming an active schedule changed its revision: %+v, %v", again, err)
	}
}
