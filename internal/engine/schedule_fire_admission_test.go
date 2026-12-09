package engine

import (
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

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
