package engine

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestOneShotStandalonePublishesItsFirstConversationOnlyWhenTheTurnCommits(t *testing.T) {
	e := newTestEngine(t)
	project, err := e.CreateProject("Scheduled results", "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	wake, err := e.CreateSchedule(ScheduleInput{
		Kind: store.ScheduleStandalone, ProjectID: project.ID, Title: "Check the independent result",
		Prompt: "Inspect the recorded result.", DelayS: 60,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Store().DB().Exec("CREATE TRIGGER refuse_standalone_input BEFORE INSERT ON messages BEGIN SELECT RAISE(IGNORE); END").Error; err != nil {
		t.Fatal(err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		if turn, err := e.RunScheduleNow(wake.ID); err == nil || turn != nil {
			t.Fatalf("refused input returned a running turn: turn=%+v err=%v", turn, err)
		}
	}
	threads, err := e.Store().ListThreads(true, "")
	if err != nil || len(threads) != 0 {
		t.Fatalf("failed one-shots published result conversations: threads=%+v err=%v", threads, err)
	}
	workspaces, err := os.ReadDir(filepath.Join(e.ProjectWorkdir(project), config.TaskDirectory))
	if err != nil || len(workspaces) != 0 {
		t.Fatalf("failed one-shots left workspaces: workspaces=%v err=%v", workspaces, err)
	}
	untouched, err := e.Store().GetProject(project.ID)
	if err != nil || !untouched.UpdatedAt.Equal(project.UpdatedAt) {
		t.Fatalf("failed one-shots moved the project in Recents: project=%+v err=%v", untouched, err)
	}
	if err := e.Store().DB().Exec("DROP TRIGGER refuse_standalone_input").Error; err != nil {
		t.Fatal(err)
	}
	turn, err := e.RunScheduleNow(wake.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := waitForTurn(t, e, turn.ID); got.Status != store.TurnDone {
		t.Fatalf("standalone check did not complete: %+v", got)
	}
	run := waitForScheduleRun(t, e, turn.ScheduleRunID)
	threads, err = e.Store().ListThreads(true, "")
	if err != nil || len(threads) != 1 || threads[0].ID != turn.ThreadID || threads[0].ProjectID != project.ID ||
		run.Kind != store.ScheduleStandalone || run.ThreadID != turn.ThreadID || run.TurnID != turn.ID {
		t.Fatalf("the first admitted result did not publish its exact conversation: threads=%+v run=%+v err=%v", threads, run, err)
	}
	updated, err := e.Store().GetProject(project.ID)
	if err != nil || !updated.UpdatedAt.After(untouched.UpdatedAt) {
		t.Fatalf("the admitted result did not update the project's recency: project=%+v err=%v", updated, err)
	}
}

func TestOneShotStartFailureStaysEligibleAndRecordsTheErrorOnce(t *testing.T) {
	e := newTestEngine(t)
	thread, err := e.CreateThread("Scheduled conversation", "", "")
	if err != nil {
		t.Fatal(err)
	}
	wake, err := e.CreateSchedule(ScheduleInput{
		Kind: store.ScheduleThread, ThreadID: thread.ID,
		Title: "Check the result", Prompt: "Inspect the recorded result.", DelayS: 60,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Store().DB().Exec("CREATE TRIGGER refuse_fire_input BEFORE INSERT ON messages BEGIN SELECT RAISE(IGNORE); END").Error; err != nil {
		t.Fatal(err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		if turn, err := e.RunScheduleNow(wake.ID); err == nil || turn != nil {
			t.Fatalf("refused input returned a running turn: turn=%+v err=%v", turn, err)
		}
	}
	runs := scheduleRuns(t, e, wake.ID)
	current, err := e.GetSchedule(wake.ID)
	if err != nil || current.Status != store.ScheduleActive || current.RunCount != 0 || current.LastRunAt != nil ||
		len(runs) != 1 || runs[0].Status != store.ScheduleRunError || !runs[0].Unread || runs[0].TurnID != "" {
		t.Fatalf("failure changed the trigger or its error receipt: schedule=%+v runs=%+v err=%v", current, runs, err)
	}
	if err := e.Store().DB().Exec("DROP TRIGGER refuse_fire_input").Error; err != nil {
		t.Fatal(err)
	}
	turn, err := e.RunScheduleNow(wake.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := waitForTurn(t, e, turn.ID); got.Status != store.TurnDone {
		t.Fatalf("the same check did not complete after storage recovered: %+v", got)
	}
	current, err = e.GetSchedule(wake.ID)
	runs = scheduleRuns(t, e, wake.ID)
	if err != nil || current.Status != store.ScheduleDone || current.RunCount != 1 ||
		len(runs) != 2 || runs[1].ID != turn.ScheduleRunID || runs[1].TurnID != turn.ID {
		t.Fatalf("retry did not bind exactly one admitted check: schedule=%+v runs=%+v err=%v", current, runs, err)
	}
}

func TestStaleDueSnapshotCannotChangeEditedSchedule(t *testing.T) {
	for _, busy := range []bool{false, true} {
		name := "would fire"
		if busy {
			name = "would skip"
		}
		t.Run(name, func(t *testing.T) {
			e := newTestEngine(t)
			clock := newScheduleClock()
			e.now = clock.Now
			original, _ := e.CreateThread("", "", "")
			replacement, _ := e.CreateThread("", "", "")
			if busy {
				if err := e.Store().UpdateThread(original.ID, map[string]any{"plan_mode": true}); err != nil {
					t.Fatal(err)
				}
			}
			wake := armDueWake(t, e, clock, original.ID, 60)
			observed, err := e.Store().ListDue(clock.Now())
			if err != nil || len(observed) != 1 {
				t.Fatalf("observed=%+v err=%v", observed, err)
			}
			kind, every := store.ScheduleThread, 120
			edited, err := e.PatchScheduleFields(wake.ID, ScheduleFields{
				Kind: &kind, ThreadID: &replacement.ID, EveryS: &every,
			})
			if err != nil {
				t.Fatal(err)
			}
			claim := e.claimDueSchedule(observed[0], clock.Now())
			current, err := e.Store().GetSchedule(wake.ID)
			if err != nil {
				t.Fatal(err)
			}
			if claim != nil || !current.NextRunAt.Equal(edited.NextRunAt) ||
				current.RunCount != 0 || current.ThreadID != replacement.ID ||
				len(scheduleRuns(t, e, wake.ID)) != 0 {
				t.Fatalf("old observation changed edited schedule: claim=%+v schedule=%+v", claim, current)
			}
		})
	}
}

func TestScheduleTickWriteFailureKeepsCadenceAndReceiptTogether(t *testing.T) {
	for _, tc := range []struct {
		name, statement string
		busy            bool
	}{
		{"advance rejected", "BEFORE UPDATE OF run_count ON schedules BEGIN SELECT RAISE(ABORT, 'fixture'); END", false},
		{"running run ignored", "BEFORE INSERT ON schedule_runs BEGIN SELECT RAISE(IGNORE); END", false},
		{"busy receipt rejected", "BEFORE INSERT ON schedule_runs BEGIN SELECT RAISE(ABORT, 'fixture'); END", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newTestEngine(t)
			clock := newScheduleClock()
			e.now = clock.Now
			thread, _ := e.CreateThread("", "", "")
			if tc.busy {
				if err := e.Store().UpdateThread(thread.ID, map[string]any{"plan_mode": true}); err != nil {
					t.Fatal(err)
				}
			}
			wake := armDueWake(t, e, clock, thread.ID, 60)
			if err := e.Store().DB().Exec("CREATE TRIGGER refuse_tick " + tc.statement).Error; err != nil {
				t.Fatal(err)
			}
			if claim := e.claimDueSchedule(*wake, clock.Now()); claim != nil {
				t.Fatalf("failed transaction returned a claimed fire: %+v", claim)
			}
			got, err := e.Store().GetSchedule(wake.ID)
			runs := scheduleRuns(t, e, wake.ID)
			if err != nil || got.RunCount != 0 || !got.NextRunAt.Equal(wake.NextRunAt) || len(runs) != 0 {
				t.Fatalf("partial tick: schedule=%+v runs=%+v err=%v", got, runs, err)
			}
			if err := e.Store().DB().Exec("DROP TRIGGER refuse_tick").Error; err != nil {
				t.Fatal(err)
			}
			claim := e.claimDueSchedule(*got, clock.Now())
			runs = scheduleRuns(t, e, wake.ID)
			if tc.busy {
				if claim != nil || len(runs) != 1 || runs[0].Status != store.ScheduleRunSkippedBusy {
					t.Fatalf("busy retry: claim=%+v runs=%+v", claim, runs)
				}
			} else if claim == nil || len(runs) != 1 || runs[0].Status != store.ScheduleRunRunning {
				t.Fatalf("fire retry: claim=%+v runs=%+v", claim, runs)
			}
		})
	}
}

func TestScheduleFireHonorsPersistedRunLimitAndDeadline(t *testing.T) {
	for _, tc := range []struct {
		name    string
		maxRuns int
		expired bool
	}{
		{name: "last permitted run", maxRuns: 1},
		{name: "expired automatic wait", expired: true},
		{name: "expired Run now", expired: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newTestEngine(t)
			clock := newScheduleClock()
			e.now = clock.Now
			thread, _ := e.CreateThread("", "", "")
			wake := armDueWake(t, e, clock, thread.ID, 60)
			fields := map[string]any{"max_runs": tc.maxRuns}
			if tc.expired {
				fields["until_at"] = clock.Now()
				fields["next_run_at"] = clock.Now().Add(time.Hour)
			}
			if err := e.Store().UpdateSchedule(wake.ID, fields); err != nil {
				t.Fatal(err)
			}
			wantRuns := 0
			switch {
			case tc.name == "expired Run now":
				if turn, err := e.RunScheduleNow(wake.ID); err == nil || turn != nil {
					t.Fatalf("Run now admitted expired schedule: turn=%+v err=%v", turn, err)
				}
			case tc.expired:
				e.fireDueSchedules()
			default:
				turn, err := e.RunScheduleNow(wake.ID)
				if err != nil {
					t.Fatal(err)
				}
				waitForTurn(t, e, turn.ID)
				wantRuns = 1
				if turn, err := e.RunScheduleNow(wake.ID); err == nil || turn != nil {
					t.Fatalf("Run now exceeded the cap: turn=%+v err=%v", turn, err)
				}
			}
			current, err := e.Store().GetSchedule(wake.ID)
			runs := scheduleRuns(t, e, wake.ID)
			if err != nil || current.Status != store.ScheduleDone || current.RunCount != wantRuns || len(runs) != wantRuns {
				t.Fatalf("schedule=%+v runs=%+v err=%v want %d fires", current, runs, err, wantRuns)
			}
		})
	}
}
