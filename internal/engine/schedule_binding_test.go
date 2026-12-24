package engine

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"gorm.io/gorm"
)

func TestStandaloneErrorConversationSurvivesAQuietTickAndManualRetry(t *testing.T) {
	e := newTestEngine(t)
	clock := newScheduleClock()
	e.now = clock.Now
	row, err := e.CreateSchedule(ScheduleInput{
		Kind: store.ScheduleStandalone, Title: "Recurring inspection",
		Prompt: scheduleWaitPrompt, EveryS: 60,
	})
	if err != nil {
		t.Fatal(err)
	}
	provider.SetMockFailure(errors.New("chat model refused the request"))
	t.Cleanup(func() {
		provider.SetMockFailure(nil)
		provider.SetMockScheduleQuiet(false)
		provider.SetMockScheduleFindings(false)
	})
	first, err := e.RunScheduleNow(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	failed := waitForScheduleRun(t, e, first.ScheduleRunID)
	if failed.Status != store.ScheduleRunError || !failed.Unread || failed.ThreadID != first.ThreadID {
		t.Fatalf("failed model turn lost its receipt: %+v", failed)
	}
	e.runtimeFor(first.ThreadID).waitIdle(5 * time.Second)
	provider.SetMockFailure(nil)
	provider.SetMockScheduleQuiet(true)
	if err := e.Store().UpdateSchedule(row.ID, map[string]any{"next_run_at": clock.Now()}); err != nil {
		t.Fatal(err)
	}
	e.fireDueSchedules()
	runs := scheduleRuns(t, e, row.ID)
	if len(runs) != 2 {
		t.Fatalf("automatic fire has no receipt: %+v", runs)
	}
	quiet := waitForScheduleRun(t, e, runs[1].ID)
	thread, err := e.Store().GetThread(first.ThreadID)
	if err != nil || quiet.ThreadID != first.ThreadID || quiet.Status != store.ScheduleRunQuiet || quiet.Unread || thread.Archived {
		t.Fatalf("quiet tick changed the failed result destination: run=%+v thread=%+v err=%v", quiet, thread, err)
	}
	e.runtimeFor(first.ThreadID).waitIdle(5 * time.Second)
	provider.SetMockScheduleQuiet(false)
	provider.SetMockScheduleFindings(true)
	retry, err := e.RunScheduleNow(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	found := waitForScheduleRun(t, e, retry.ScheduleRunID)
	if found.Status != store.ScheduleRunFindings || !found.Unread || retry.ThreadID != first.ThreadID || retry.ID == first.ID {
		t.Fatalf("manual retry lost the original conversation: turn=%+v run=%+v", retry, found)
	}
	threads, err := e.Store().ListThreads(true, "")
	if err != nil || len(threads) != 1 {
		t.Fatalf("schedule created duplicate conversations: %+v, %v", threads, err)
	}
}

func TestScheduleWakePersistsTheConversationProjectOnArmAndReplace(t *testing.T) {
	e := newTestEngine(t)
	project, err := e.CreateProject("Inspection workspace", "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	thread, err := e.CreateThread("Work conversation", "", project.ID)
	if err != nil {
		t.Fatal(err)
	}
	var scheduleID string
	for i, args := range []string{
		`{"title":"Run inspection","prompt":"Inspect the current state.","every_s":60}`,
		`{"title":"Run inspection","prompt":"Inspect the current state.","every_s":120}`,
	} {
		result, err := e.scheduleWakeJSON(thread.ID, "", args)
		rows, listErr := e.ListSchedules()
		if err != nil || listErr != nil || len(rows) != 1 || rows[0].ThreadID != thread.ID ||
			rows[0].OriginThreadID != thread.ID || rows[0].ProjectID != project.ID || rows[0].EveryS != 60*(i+1) {
			t.Fatalf("wake lost its project or cadence: tool=%s rows=%+v err=%v listErr=%v", result, rows, err, listErr)
		}
		if i == 0 {
			scheduleID = rows[0].ID
			if err := e.Store().UpdateSchedule(scheduleID, map[string]any{"project_id": ""}); err != nil {
				t.Fatal(err)
			}
		} else if rows[0].ID != scheduleID {
			t.Fatalf("replacing the legacy wake minted a new row: %+v", rows[0])
		}
	}
}

func TestResumingOverdueSchedulesUsesTheirCadence(t *testing.T) {
	for _, tc := range []struct {
		name  string
		every int
		delay int
		cron  string
		due   time.Duration
		next  time.Duration
	}{
		{name: "interval at now", every: 90, next: 90 * time.Second},
		{name: "cron missed", cron: "* * * * *", due: -time.Hour, next: time.Minute},
		{name: "interval in future", every: 60, due: time.Hour, next: time.Hour},
		{name: "delay missed", delay: 60, due: -time.Hour, next: -time.Hour},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newTestEngine(t)
			now := time.Date(2026, 10, 6, 8, 0, 0, 0, time.UTC)
			e.now = func() time.Time { return now }
			row := &store.Schedule{
				Kind: store.ScheduleStandalone, Status: store.SchedulePaused,
				Title: "Preserved title", Prompt: scheduleWaitPrompt,
				EveryS: tc.every, DelayS: tc.delay, Cron: tc.cron, NextRunAt: now.Add(tc.due),
			}
			if err := e.Store().CreateSchedule(row); err != nil {
				t.Fatal(err)
			}
			status := store.ScheduleActive
			got, err := e.PatchScheduleFields(row.ID, ScheduleFields{Status: &status})
			if err != nil || got.Status != status || !got.NextRunAt.Equal(now.Add(tc.next)) || got.Title != row.Title {
				t.Fatalf("resumed %+v, err=%v, want next=%s", got, err, now.Add(tc.next))
			}
		})
	}
}

func TestScheduleResumeRejectsBrokenCadenceWithoutWritingOtherFields(t *testing.T) {
	e := newTestEngine(t)
	row := &store.Schedule{
		Kind: store.ScheduleStandalone, Status: store.SchedulePaused, Title: "Original label",
		Prompt: scheduleWaitPrompt, Cron: "invalid saved cadence",
	}
	if err := e.Store().CreateSchedule(row); err != nil {
		t.Fatal(err)
	}
	status, title := store.ScheduleActive, "Edited label"
	if got, err := e.PatchScheduleFields(row.ID, ScheduleFields{Status: &status, Title: &title}); got != nil || err == nil {
		t.Fatalf("invalid cadence was resumed: %+v, %v", got, err)
	}
	got, err := e.GetSchedule(row.ID)
	if err != nil || got.Status != store.SchedulePaused || got.Title != row.Title || !got.UpdatedAt.Equal(row.UpdatedAt) {
		t.Fatalf("failed resume partially wrote the patch: %+v, %v", got, err)
	}
}

func TestPromptAndCadenceEditsFenceABlockedCreationNamer(t *testing.T) {
	for _, name := range []string{"same prompt", "new prompt", "cadence"} {
		t.Run(name, func(t *testing.T) {
			e := newTestEngine(t)
			original := titleGenerate
			started := make(chan struct{})
			release := make(chan struct{})
			unblock := sync.OnceFunc(func() { close(release) })
			t.Cleanup(func() { titleGenerate = original })
			titleGenerate = func(ctx context.Context, _ model.BaseChatModel, _ []*schema.Message) (*schema.Message, error) {
				close(started)
				select {
				case <-release:
					return &schema.Message{Content: "Generated label"}, nil
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}
			row, err := e.CreateSchedule(ScheduleInput{
				Kind: store.ScheduleStandalone, Prompt: scheduleWaitPrompt, EveryS: 60,
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				unblock()
				waitForScheduleNamerIdle(t, e, row.ID)
			})
			select {
			case <-started:
			case <-time.After(5 * time.Second):
				t.Fatal("creation namer did not start")
			}
			prompt, every := scheduleWaitPrompt, 120
			patch := ScheduleFields{Prompt: &prompt}
			switch name {
			case "new prompt":
				prompt = "Recheck the current state."
			case "cadence":
				patch = ScheduleFields{EveryS: &every}
			}
			edited, err := e.PatchScheduleFields(row.ID, patch)
			if err != nil || edited.Title != row.Title || edited.TitleAuto || edited.Prompt != prompt ||
				(patch.EveryS != nil && edited.EveryS != every) {
				t.Fatalf("edit changed the label or left the namer enabled: %+v, %v", edited, err)
			}
			unblock()
			waitForScheduleNamerIdle(t, e, row.ID)
			stored, err := e.GetSchedule(row.ID)
			if err != nil || stored.Title != row.Title || stored.TitleAuto {
				t.Fatalf("late creation namer changed the label: %+v, %v", stored, err)
			}
		})
	}
}

func TestScheduleReadStateIncludesOneShotReservationBeforeItsRunExists(t *testing.T) {
	e := newTestEngine(t)
	wake := createReservationFixtureWake(t, e, "Read state during preparation")
	finish := pauseRunNowWhileOneShotIsReserved(t, e, wake)
	assertUnboundWakeIsUnchanged(t, e, wake)
	if rows, err := e.ListSchedulesWithState(); err != nil || len(rows) != 1 ||
		!rows[0].Running || rows[0].TargetThreadID != wake.ThreadID {
		t.Fatalf("list missed the preparing one-shot: %+v, %v", rows, err)
	}
	if row, err := e.GetScheduleWithState(wake.ID); err != nil || !row.Running || row.TargetThreadID != wake.ThreadID {
		t.Fatalf("detail missed the preparing one-shot: %+v, %v", row, err)
	}
	turn, err := finish()
	if err != nil {
		t.Fatal(err)
	}
	waitForTurn(t, e, turn.ID)
	waitForScheduleRun(t, e, turn.ScheduleRunID)
	ordinaryEventually(t, func() bool {
		row, err := e.GetScheduleWithState(wake.ID)
		return err == nil && row.Status == store.ScheduleDone && !row.Running
	}, "settled one-shot still appears to be running")
}

func TestScheduleWakeRefusesToArmForAMissingConversation(t *testing.T) {
	e := newTestEngine(t)
	result, err := e.scheduleWakeJSON("th_missing", "", `{"title":"Inspection","prompt":"Inspect the current state.","every_s":60}`)
	rows, listErr := e.ListSchedules()
	if err != nil || listErr != nil || len(rows) != 0 || !strings.Contains(result, `"ok":false`) {
		t.Fatalf("created a wake without a conversation: tool=%s rows=%+v err=%v listErr=%v", result, rows, err, listErr)
	}
}

func TestScheduleReadStateDistinguishesMissingRowsFromStorageFailure(t *testing.T) {
	e := newTestEngineAt(t, t.TempDir())
	if row, err := e.GetScheduleWithState("sch_missing"); row != nil || !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing schedule: %+v, %v", row, err)
	}
	if err := e.Store().DB().Migrator().DropTable(&store.ScheduleRun{}); err != nil {
		t.Fatal(err)
	}
	if row, err := e.GetScheduleWithState("sch_missing"); row != nil || err == nil || errors.Is(err, store.ErrNotFound) {
		t.Fatalf("failed projection looked like an absent schedule: %+v, %v", row, err)
	}
}

func TestScheduleReadStateIncludesAnOrdinaryTurnOnTheWakeTarget(t *testing.T) {
	e := newTestEngine(t)
	wake := createReservationFixtureWake(t, e, "Read wake target activity")
	provider.SetMockAskUser(true)
	t.Cleanup(func() { provider.SetMockAskUser(false) })
	turn, err := e.StartTurn(wake.ThreadID, scheduleWaitPrompt)
	if err != nil {
		t.Fatal(err)
	}
	ordinaryEventually(t, func() bool {
		return e.Status(wake.ThreadID).AwaitingAnswer
	}, "the ordinary turn did not pause for a reply")
	row, err := e.GetScheduleWithState(wake.ID)
	if err != nil || row.TargetThreadID != wake.ThreadID || !row.Running || len(scheduleRuns(t, e, wake.ID)) != 0 {
		t.Fatalf("the wake projection missed an ordinary turn: %+v, %v", row, err)
	}
	waitForTurn(t, e, turn.ID)
}

func TestStandaloneBusyResultPreservesTheLastRunSlot(t *testing.T) {
	for _, trigger := range []string{"automatic while planning", "manual during a turn"} {
		t.Run(trigger, func(t *testing.T) {
			e := newTestEngine(t)
			clock := newScheduleClock()
			e.now = clock.Now
			row, err := e.CreateSchedule(ScheduleInput{
				Kind: store.ScheduleStandalone, Title: "Limited inspection",
				Prompt: scheduleWaitPrompt, EveryS: 60, MaxRuns: 2,
			})
			if err != nil {
				t.Fatal(err)
			}
			provider.SetMockFailure(errors.New("chat model refused the request"))
			t.Cleanup(func() {
				provider.SetMockFailure(nil)
				provider.SetMockAskUser(false)
				provider.SetMockScheduleFindings(false)
			})
			first, err := e.RunScheduleNow(row.ID)
			if err != nil {
				t.Fatal(err)
			}
			if run := waitForScheduleRun(t, e, first.ScheduleRunID); run.Status != store.ScheduleRunError {
				t.Fatalf("first attempt must fail on the result conversation: %+v", run)
			}
			e.runtimeFor(first.ThreadID).waitIdle(5 * time.Second)
			provider.SetMockFailure(nil)

			if trigger == "automatic while planning" {
				if err := e.SetPlanMode(first.ThreadID, true); err != nil {
					t.Fatal(err)
				}
			} else {
				provider.SetMockAskUser(true)
				ordinary, err := e.StartTurn(first.ThreadID, scheduleWaitPrompt)
				if err != nil {
					t.Fatal(err)
				}
				ordinaryEventually(t, func() bool { return e.Status(first.ThreadID).AwaitingAnswer }, "ordinary turn did not pause")
				t.Cleanup(func() {
					waitForTurn(t, e, ordinary.ID)
				})
			}
			before, err := e.GetScheduleWithState(row.ID)
			if err != nil || before.TargetThreadID != first.ThreadID || before.RunCount != 1 || before.Running != (trigger != "automatic while planning") {
				t.Fatalf("unexpected state before busy tick: %+v, %v", before, err)
			}
			clock.Advance(before.NextRunAt.Sub(clock.Now()))
			if trigger == "automatic while planning" {
				e.fireDueSchedules()
			} else if turn, err := e.RunScheduleNow(row.ID); turn != nil || !errors.Is(err, ErrSkippedBusy) {
				t.Fatalf("busy Run now accepted: %+v, %v", turn, err)
			}
			after, err := e.GetSchedule(row.ID)
			runs := scheduleRuns(t, e, row.ID)
			if err != nil || after.Status != store.ScheduleActive || after.RunCount != 1 ||
				!reflect.DeepEqual(after.LastRunAt, before.LastRunAt) || !after.NextRunAt.Equal(clock.Now().Add(time.Minute)) ||
				len(runs) != 2 || runs[1].Status != store.ScheduleRunSkippedBusy || runs[1].ThreadID != first.ThreadID || runs[1].TurnID != "" || runs[1].Unread {
				t.Fatalf("busy skip consumed the last slot or lost its receipt: schedule=%+v runs=%+v err=%v", after, runs, err)
			}

			if trigger == "automatic while planning" {
				if err := e.SetPlanMode(first.ThreadID, false); err != nil {
					t.Fatal(err)
				}
				provider.SetMockScheduleFindings(true)
				last, err := e.RunScheduleNow(row.ID)
				if err != nil {
					t.Fatal(err)
				}
				run := waitForScheduleRun(t, e, last.ScheduleRunID)
				final, err := e.GetSchedule(row.ID)
				if err != nil || last.ThreadID != first.ThreadID || run.Status != store.ScheduleRunFindings ||
					final.Status != store.ScheduleDone || final.RunCount != 2 {
					t.Fatalf("idle retry could not use the remaining slot: turn=%+v run=%+v schedule=%+v err=%v", last, run, final, err)
				}
			}
		})
	}
}

func TestRetargetingASchedulePersistsAndClearsTheWakeProject(t *testing.T) {
	e := newTestEngine(t)
	project, err := e.CreateProject("Inspection workspace", "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	projectThread, err := e.CreateThread("Project inspection", "", project.ID)
	if err != nil {
		t.Fatal(err)
	}
	personalThread, err := e.CreateThread("Personal inspection", "", "")
	if err != nil {
		t.Fatal(err)
	}
	row, err := e.CreateSchedule(ScheduleInput{
		Kind: store.ScheduleStandalone, Title: "Inspection", Prompt: scheduleWaitPrompt, EveryS: 60,
	})
	if err != nil {
		t.Fatal(err)
	}
	kind := store.ScheduleThread
	for _, thread := range []*store.Thread{projectThread, personalThread} {
		got, err := e.PatchScheduleFields(row.ID, ScheduleFields{Kind: &kind, ThreadID: &thread.ID})
		if err != nil || got.ThreadID != thread.ID || got.ProjectID != thread.ProjectID || !got.NextRunAt.Equal(row.NextRunAt) {
			t.Fatalf("retarget did not preserve project membership and cadence: %+v, %v", got, err)
		}
	}
}

func TestStandaloneTargetLookupFailurePreservesRunBudget(t *testing.T) {
	e := newTestEngineAt(t, t.TempDir())
	row, err := e.CreateSchedule(ScheduleInput{
		Kind: store.ScheduleStandalone, Title: "Limited inspection",
		Prompt: scheduleWaitPrompt, EveryS: 60, MaxRuns: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	cause := errors.New("private result lookup fault")
	if err := e.Store().DB().Callback().Query().Before("gorm:query").Register("test_result_lookup_failure", func(tx *gorm.DB) {
		if tx.Statement.Schema != nil && tx.Statement.Schema.Name == "Thread" && tx.Statement.Table == "schedule" {
			tx.AddError(cause)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if turn, err := e.RunScheduleNow(row.ID); turn != nil || !errors.Is(err, cause) {
		t.Fatalf("failed result lookup accepted a fire: %+v, %v", turn, err)
	}
	got, err := e.GetSchedule(row.ID)
	if err != nil || got.Status != store.ScheduleActive || got.RunCount != 0 ||
		len(scheduleRuns(t, e, row.ID)) != 0 {
		t.Fatalf("result lookup failure consumed an attempt: %+v, %v", got, err)
	}
}

func TestStandaloneRunNowPreservesFutureNextRunAndAdvancesWhenDue(t *testing.T) {
	t.Run("cron", func(t *testing.T) {
		e := newTestEngineAt(t, t.TempDir())
		cronRow, err := e.CreateSchedule(ScheduleInput{
			Kind: store.ScheduleStandalone, Title: "Daily check",
			Prompt: scheduleWaitPrompt, Cron: "0 2 * * *",
			CreatedBy: store.ScheduleCreatedHuman,
		})
		if err != nil {
			t.Fatal(err)
		}
		originalCronNext := cronRow.NextRunAt
		if originalCronNext.IsZero() {
			t.Fatal("expected non-zero cron slot")
		}
		// Seed the fake clock a full hour before the scheduled slot so the two
		// one-minute advances remain before originalCronNext regardless of wall-clock time.
		clk := &fakeClock{t: originalCronNext.Add(-time.Hour)}
		e.now = clk.Now

		// Repeated manual runs before the scheduled slot must not skip upcoming days.
		for attempt := 1; attempt <= 2; attempt++ {
			clk.Advance(time.Minute)
			turn, err := e.RunScheduleNow(cronRow.ID)
			if err != nil {
				t.Fatalf("manual run %d failed: %v", attempt, err)
			}
			waitForScheduleRun(t, e, turn.ScheduleRunID)
			e.runtimeFor(turn.ThreadID).waitIdle(5 * time.Second)
			got, err := e.GetSchedule(cronRow.ID)
			if err != nil {
				t.Fatal(err)
			}
			if !got.NextRunAt.Equal(originalCronNext) {
				t.Fatalf("manual run %d shifted standalone cron next_run_at: got %s, want %s", attempt, got.NextRunAt, originalCronNext)
			}
			if got.RunCount != attempt || got.LastRunAt == nil || !got.LastRunAt.Equal(clk.Now()) {
				t.Fatalf("manual run %d did not record execution metadata: %+v", attempt, got)
			}
		}

		// Automatic fire at the scheduled slot still advances normally to the next slot.
		clk.Advance(originalCronNext.Sub(clk.Now()))
		e.fireDueSchedules()
		got, err := e.GetSchedule(cronRow.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !got.NextRunAt.After(originalCronNext) {
			t.Fatalf("due automatic tick did not advance standalone cron: orig=%s got=%s", originalCronNext, got.NextRunAt)
		}
		runs := scheduleRuns(t, e, cronRow.ID)
		if len(runs) != 3 {
			t.Fatalf("expected 3 runs after due automatic tick, got %d", len(runs))
		}
		waitForScheduleRun(t, e, runs[2].ID)
		e.runtimeFor(mustStandaloneThreadID(t, e, cronRow.ID)).waitIdle(5 * time.Second)
	})

	t.Run("interval_and_overdue", func(t *testing.T) {
		e := newTestEngineAt(t, t.TempDir())
		intervalRow, err := e.CreateSchedule(ScheduleInput{
			Kind: store.ScheduleStandalone, Title: "Hourly check",
			Prompt: scheduleWaitPrompt, EveryS: 3600,
			CreatedBy: store.ScheduleCreatedHuman,
		})
		if err != nil {
			t.Fatal(err)
		}
		originalIntervalNext := intervalRow.NextRunAt
		if originalIntervalNext.IsZero() {
			t.Fatal("expected non-zero interval slot")
		}
		clk := &fakeClock{t: originalIntervalNext.Add(-30 * time.Minute)}
		e.now = clk.Now

		clk.Advance(5 * time.Minute)
		turn, err := e.RunScheduleNow(intervalRow.ID)
		if err != nil {
			t.Fatal(err)
		}
		waitForScheduleRun(t, e, turn.ScheduleRunID)
		e.runtimeFor(turn.ThreadID).waitIdle(5 * time.Second)
		gotInterval, err := e.GetSchedule(intervalRow.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !gotInterval.NextRunAt.Equal(originalIntervalNext) {
			t.Fatalf("manual run shifted standalone interval next_run_at: got %s, want %s", gotInterval.NextRunAt, originalIntervalNext)
		}

		// Manual Run now on an already-overdue standalone schedule advances past now so the ticker will not double-fire.
		clk.Advance(originalIntervalNext.Add(10 * time.Minute).Sub(clk.Now()))
		turn, err = e.RunScheduleNow(intervalRow.ID)
		if err != nil {
			t.Fatal(err)
		}
		waitForScheduleRun(t, e, turn.ScheduleRunID)
		e.runtimeFor(turn.ThreadID).waitIdle(5 * time.Second)
		gotOverdue, err := e.GetSchedule(intervalRow.ID)
		if err != nil {
			t.Fatal(err)
		}
		wantAfterOverdue := clk.Now().Add(time.Hour)
		if !gotOverdue.NextRunAt.Equal(wantAfterOverdue) {
			t.Fatalf("overdue manual run next_run_at=%s, want %s", gotOverdue.NextRunAt, wantAfterOverdue)
		}
	})
}

func mustStandaloneThreadID(t *testing.T, e *Engine, scheduleID string) string {
	t.Helper()
	th, err := e.Store().StandaloneFindingsThread(scheduleID, "")
	if err != nil || th == nil {
		t.Fatalf("missing standalone thread for %s: %v", scheduleID, err)
	}
	return th.ID
}
