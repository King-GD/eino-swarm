package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestFinishBusySkippedClaimPreservesOnlyTheClaimedChanges(t *testing.T) {
	now := time.Now().UTC()
	next := now.Add(time.Minute)
	for _, tc := range []struct {
		name          string
		maxRuns       int
		edit          string
		wantStatus    string
		wantCount     int
		wantNext      time.Time
		wantLastCheck string
		settle        bool
		wantError     bool
	}{
		{name: "final claim", maxRuns: 1, wantStatus: ScheduleActive, wantNext: next, wantLastCheck: "prior", settle: true},
		{name: "nonfinal claim", wantStatus: ScheduleActive, wantNext: next, wantLastCheck: "prior", settle: true},
		{name: "new cadence", maxRuns: 1, edit: "cadence", wantStatus: ScheduleActive, wantNext: now.Add(2 * time.Minute), settle: true},
		{name: "count changed by another writer", maxRuns: 1, edit: "count", wantStatus: ScheduleDone, wantNext: now, wantCount: 5, settle: true},
		{name: "already bound", maxRuns: 1, edit: "bind", wantStatus: ScheduleDone, wantNext: now, wantCount: 1},
		{name: "already terminal", maxRuns: 1, edit: "finish", wantStatus: ScheduleDone, wantNext: now, wantCount: 1},
		{name: "schedule write failed", maxRuns: 1, edit: "fault schedule", wantStatus: ScheduleDone, wantNext: now, wantCount: 1, wantError: true},
		{name: "receipt write failed", maxRuns: 1, edit: "fault receipt", wantStatus: ScheduleDone, wantNext: now, wantCount: 1, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := openTestStore(t)
			before := Schedule{
				Status: ScheduleActive, Kind: ScheduleStandalone, EveryS: 60,
				NextRunAt: now, MaxRuns: tc.maxRuns, LastCheckID: "prior",
			}
			if err := s.CreateSchedule(&before); err != nil {
				t.Fatal(err)
			}
			fields := map[string]any{"last_run_at": now, "run_count": 1}
			if tc.maxRuns > 0 {
				fields["status"] = ScheduleDone
			} else {
				fields["next_run_at"] = next
			}
			run := ScheduleRun{ScheduleID: before.ID, Status: ScheduleRunRunning, Unread: true}
			if ok, err := s.CommitScheduleTick(&before, fields, &run); !ok || err != nil {
				t.Fatalf("failed to claim the recurring fire: ok=%t, %v", ok, err)
			}
			var err error
			switch tc.edit {
			case "cadence":
				err = s.UpdateSchedule(before.ID, map[string]any{"every_s": 120, "next_run_at": tc.wantNext})
			case "count":
				err = s.UpdateSchedule(before.ID, map[string]any{"run_count": tc.wantCount})
			case "bind":
				err = s.SetRunTurn(run.ID, "turn-owner")
			case "finish":
				err = s.FinishRun(run.ID, ScheduleRunFindings, "recorded results", true)
			case "fault schedule":
				err = s.DB().Exec("CREATE TRIGGER deny_restore BEFORE UPDATE ON schedules BEGIN SELECT RAISE(ABORT, 'cannot restore schedule'); END").Error
			case "fault receipt":
				err = s.DB().Exec("CREATE TRIGGER deny_settlement BEFORE UPDATE ON schedule_runs BEGIN SELECT RAISE(ABORT, 'cannot settle claim'); END").Error
			}
			if err != nil {
				t.Fatal(err)
			}
			done, err := s.FinishBusySkippedClaim(before, run.ID, "busy", next)
			if done != tc.settle || (err != nil) != tc.wantError {
				t.Fatalf("settlement done=%t err=%v", done, err)
			}
			got, err := s.GetSchedule(before.ID)
			if err != nil || got.Status != tc.wantStatus || got.RunCount != tc.wantCount ||
				!got.NextRunAt.Equal(tc.wantNext) || (got.LastRunAt == nil) != (tc.wantCount == 0) {
				t.Fatalf("settlement wrote the wrong schedule: %+v, %v", got, err)
			}
			saved, err := s.GetRun(run.ID)
			if err != nil {
				t.Fatal(err)
			}
			switch {
			case tc.settle:
				if saved.Status != ScheduleRunSkippedBusy || saved.Unread || saved.Summary != "busy" || saved.EndedAt == nil {
					t.Fatalf("skip receipt is incomplete: %+v", saved)
				}
				if again, err := s.FinishBusySkippedClaim(before, run.ID, "another refusal", next); again || err != nil {
					t.Fatalf("settled the same claim twice: %t, %v", again, err)
				}
				if tc.edit != "count" && got.LastCheckID != tc.wantLastCheck {
					t.Fatalf("settlement restored the wrong predecessor: %+v", got)
				}
			case tc.edit == "finish":
				if saved.Status != ScheduleRunFindings || saved.Summary != "recorded results" || !saved.Unread {
					t.Fatalf("settlement changed a terminal result: %+v", saved)
				}
			default:
				if saved.Status != ScheduleRunRunning || !saved.Unread || saved.EndedAt != nil {
					t.Fatalf("settlement changed another owner's run or wrote a partial result: %+v", saved)
				}
			}
		})
	}
}

func TestFinalRecurringClaimKeepsItsScheduleSlotUntilTurnAdmission(t *testing.T) {
	s := openTestStore(t)
	now := time.Now().UTC()
	row := Schedule{Kind: ScheduleStandalone, EveryS: 60, NextRunAt: now, MaxRuns: 1}
	if err := s.CreateScheduleUnderCap(&row, 1); err != nil {
		t.Fatal(err)
	}
	claim := func() ScheduleRun {
		run := ScheduleRun{ScheduleID: row.ID, Status: ScheduleRunRunning}
		fields := map[string]any{"last_run_at": now, "run_count": 1, "status": ScheduleDone}
		if claimed, err := s.CommitScheduleTick(&row, fields, &run); !claimed || err != nil {
			t.Fatalf("failed to claim the last slot: %t, %v", claimed, err)
		}
		return run
	}
	pending := claim()
	if err := s.CreateScheduleUnderCap(&Schedule{}, 1); !errors.Is(err, ErrScheduleCap) {
		t.Fatalf("unbound final claim let a concurrent create take its slot: %v", err)
	}
	if settled, err := s.FinishBusySkippedClaim(row, pending.ID, "busy", now.Add(time.Minute)); !settled || err != nil {
		t.Fatalf("could not restore the slot: %t, %v", settled, err)
	}
	resumed, err := s.GetSchedule(row.ID)
	if err != nil || resumed.Status != ScheduleActive {
		t.Fatalf("capacity restoration did not keep the task active: %+v, %v", resumed, err)
	}
	row = *resumed
	admitted := claim()
	thread := &Thread{}
	if err := s.CreateThread(thread); err != nil {
		t.Fatal(err)
	}
	turn := &Turn{ThreadID: thread.ID, ScheduleContinue: true, ScheduleRunID: admitted.ID}
	if _, err := s.CreateAdmittedTurn(context.Background(), TurnAdmission{
		Turn: turn, Input: Message{Role: "user", Content: "Inspect current results."},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateScheduleUnderCap(&Schedule{}, 1); err != nil {
		t.Fatalf("binding the last run did not release the schedule slot: %v", err)
	}
}
