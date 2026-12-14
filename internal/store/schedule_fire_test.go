package store

import (
	"testing"
	"time"
)

func TestScheduleTickCommitsOnlyTheObservedActiveRow(t *testing.T) {
	for _, tc := range []struct {
		name        string
		beforeTick  string
		wantError   bool
		wantSuccess bool
	}{
		{name: "matching revision", wantSuccess: true},
		{name: "edited", beforeTick: "UPDATE schedules SET prompt = 'new instruction'"},
		{name: "renamed", beforeTick: "UPDATE schedules SET title = 'new title'", wantSuccess: true},
		{name: "cancelled", beforeTick: "UPDATE schedules SET status = 'cancelled'"},
		{name: "missing", beforeTick: "DELETE FROM schedules"},
		{name: "unreadable", beforeTick: "DROP TABLE schedules", wantError: true},
		{
			name: "advance silently ignored", wantError: true,
			beforeTick: "CREATE TRIGGER ignore_tick BEFORE UPDATE ON schedules BEGIN SELECT RAISE(IGNORE); END",
		},
		{
			name: "receipt silently ignored", wantError: true,
			beforeTick: "CREATE TRIGGER ignore_run BEFORE INSERT ON schedule_runs BEGIN SELECT RAISE(IGNORE); END",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := openTestStore(t)
			start := time.Now().UTC()
			row := Schedule{Kind: ScheduleStandalone, Status: ScheduleActive, NextRunAt: start}
			if err := s.CreateSchedule(&row); err != nil {
				t.Fatal(err)
			}
			if tc.beforeTick != "" {
				if err := s.DB().Exec(tc.beforeTick).Error; err != nil {
					t.Fatal(err)
				}
			}
			run := ScheduleRun{ScheduleID: row.ID, Kind: row.Kind}
			ok, err := s.CommitScheduleTick(&row, map[string]any{"run_count": 1}, &run)
			if ok != tc.wantSuccess || (err != nil) != tc.wantError {
				t.Fatalf("committed=%v err=%v", ok, err)
			}
			runs, err := s.ListRuns(row.ID)
			if err != nil || (len(runs) == 1) != tc.wantSuccess || len(runs) > 1 {
				t.Fatalf("runs=%+v err=%v", runs, err)
			}
			updated, err := s.GetSchedule(row.ID)
			if err == nil && (updated.RunCount == 1) != tc.wantSuccess {
				t.Fatalf("persisted wrong cadence: %+v", updated)
			}
			if tc.name == "renamed" && row.Title != "new title" {
				t.Fatalf("claim did not retain current title: %q", row.Title)
			}
		})
	}
}

func TestScheduleRearmCannotOverrideAnExhaustedLimit(t *testing.T) {
	past := time.Now().Add(-time.Minute)
	for _, row := range []Schedule{
		{MaxRuns: 1, RunCount: 1},
		{UntilAt: &past},
	} {
		s := openTestStore(t)
		row.Status = ScheduleDone
		if err := s.CreateSchedule(&row); err != nil {
			t.Fatal(err)
		}
		if err := s.RearmScheduleForTurn(nil, row.ID, 10, map[string]any{"every_s": 60}); err == nil {
			t.Fatal("rearm bypassed the persisted limit")
		}
		got, err := s.GetSchedule(row.ID)
		if err != nil || got.Status != ScheduleDone || got.EveryS != 0 {
			t.Fatalf("refused rearm changed schedule: %+v, %v", got, err)
		}
	}
}
