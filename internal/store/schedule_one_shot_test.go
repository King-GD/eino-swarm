package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"
)

func TestOneShotFireAdmissionCommitsScheduleRunTurnAndInputTogether(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(*testing.T, *Store, *OneShotFireAdmission)
		want  error
	}{
		{name: "unchanged"},
		{name: "title only", setup: func(t *testing.T, s *Store, fire *OneShotFireAdmission) {
			if err := s.db.Model(&Schedule{}).Where("id = ?", fire.Schedule.ID).Update("title", "New title").Error; err != nil {
				t.Fatal(err)
			}
		}},
		{name: "expired", want: ErrScheduleFireChanged, setup: func(t *testing.T, _ *Store, fire *OneShotFireAdmission) {
			fire.Clock = func() time.Time { return *fire.Schedule.UntilAt }
		}},
		{name: "wrong thread", want: ErrScheduleRunConflict, setup: func(t *testing.T, _ *Store, fire *OneShotFireAdmission) {
			fire.Run.ThreadID = "other"
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := openTestStore(t)
			turn, fire := prepareOneShotTurnAdmission(t, s)
			if tc.setup != nil {
				tc.setup(t, s, fire)
			}
			err := createOneShotTurn(s, turn, fire)
			if !errors.Is(err, tc.want) {
				t.Fatalf("admission error = %v, want %v", err, tc.want)
			}
			assertOneShotAdmission(t, s, turn, fire, tc.want == nil)
		})
	}
}

func TestOneShotFireChecksTheDeadlineAtTheAdmissionRead(t *testing.T) {
	s := openTestStore(t)
	turn, fire := prepareOneShotTurnAdmission(t, s)
	now := fire.Clock()
	fire.Clock = func() time.Time { return now }
	// The deadline passes while SQLite is acquiring the current schedule.
	if err := s.db.Callback().Query().After("gorm:after_query").Register("reach_one_shot_deadline", func(tx *gorm.DB) {
		if tx.Statement.Table == "schedules" {
			now = *fire.Schedule.UntilAt
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := createOneShotTurn(s, turn, fire); !errors.Is(err, ErrScheduleFireChanged) {
		t.Fatalf("an expired reservation could still start: %v", err)
	}
	assertOneShotAdmission(t, s, turn, fire, false)
}

func TestOneShotFireAdmissionRollsBackARejectedInputOrScheduleWrite(t *testing.T) {
	for _, target := range []struct{ table, action string }{
		{"schedule_runs", "INSERT"},
		{"schedules", "UPDATE"},
		{"messages", "INSERT"},
	} {
		t.Run(target.table, func(t *testing.T) {
			s := openTestStore(t)
			turn, fire := prepareOneShotTurnAdmission(t, s)
			trigger := "CREATE TRIGGER refuse_fire BEFORE " + target.action + " ON " + target.table +
				" BEGIN SELECT RAISE(IGNORE); END"
			if err := s.db.Exec(trigger).Error; err != nil {
				t.Fatal(err)
			}
			if err := createOneShotTurn(s, turn, fire); err == nil {
				t.Fatal("expected the partial write to fail the whole admission")
			}
			assertOneShotAdmission(t, s, turn, fire, false)
			if err := s.db.Exec("DROP TRIGGER refuse_fire").Error; err != nil {
				t.Fatal(err)
			}
			if err := createOneShotTurn(s, turn, fire); err != nil {
				t.Fatal(err)
			}
			assertOneShotAdmission(t, s, turn, fire, true)
		})
	}
}

func prepareOneShotTurnAdmission(t *testing.T, s *Store) (*Turn, *OneShotFireAdmission) {
	t.Helper()
	thread := &Thread{Title: "Scheduled conversation"}
	if err := s.CreateThread(thread); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	until := now.Add(time.Minute)
	row := Schedule{
		Kind: ScheduleThread, ThreadID: thread.ID, NextRunAt: now,
		Title: "One-shot check", Prompt: "Inspect the results.", DelayS: 60, UntilAt: &until,
	}
	if err := s.CreateSchedule(&row); err != nil {
		t.Fatal(err)
	}
	run := ScheduleRun{
		ID: NewID("srun_"), ThreadID: thread.ID, ScheduleID: row.ID,
		Kind: ScheduleThread, Status: ScheduleRunRunning,
	}
	turn := &Turn{ThreadID: thread.ID, ScheduleContinue: true, ScheduleRunID: run.ID}
	return turn, &OneShotFireAdmission{Schedule: row, Run: run, Clock: func() time.Time { return now }}
}

func createOneShotTurn(s *Store, turn *Turn, fire *OneShotFireAdmission) error {
	_, err := s.CreateAdmittedTurn(context.Background(), TurnAdmission{
		Turn: turn, Input: Message{Role: "user", Content: fire.Schedule.Prompt}, OneShotFire: fire,
	})
	return err
}

func assertOneShotAdmission(t *testing.T, s *Store, turn *Turn, fire *OneShotFireAdmission, admitted bool) {
	t.Helper()
	row, err := s.GetSchedule(fire.Schedule.ID)
	if err != nil {
		t.Fatal(err)
	}
	runs, err := s.ListRuns(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	turns, err := s.ListTurns(turn.ThreadID)
	if err != nil {
		t.Fatal(err)
	}
	var inputs []Message
	if err := s.db.Where("turn_id = ?", turn.ID).Find(&inputs).Error; err != nil {
		t.Fatal(err)
	}
	if !admitted {
		if row.Status != ScheduleActive || row.RunCount != 0 || row.LastRunAt != nil ||
			len(runs) != 0 || len(turns) != 0 || len(inputs) != 0 {
			t.Fatalf("refused admission left partial state: %+v %+v %+v %+v", row, runs, turns, inputs)
		}
		return
	}
	if row.Status != ScheduleDone || row.RunCount != 1 || row.LastRunAt == nil || !row.LastRunAt.Equal(fire.Clock()) ||
		len(runs) != 1 || runs[0].ID != fire.Run.ID || runs[0].TurnID != turn.ID || runs[0].Status != ScheduleRunRunning ||
		len(turns) != 1 || turns[0].ScheduleRunID != fire.Run.ID || len(inputs) != 1 || inputs[0].Content != fire.Schedule.Prompt {
		t.Fatalf("admission did not commit coherent state: %+v %+v %+v %+v", row, runs, turns, inputs)
	}
}
