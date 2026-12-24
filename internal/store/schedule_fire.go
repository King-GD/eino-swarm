package store

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// FireLimitReached applies to automatic and explicit starts. A zero run cap
// and an unset end time are unbounded, including schedules saved by old clients.
func (row Schedule) FireLimitReached(now time.Time) bool {
	return (row.MaxRuns > 0 && row.RunCount >= row.MaxRuns) ||
		(row.UntilAt != nil && !now.Before(*row.UntilAt))
}

// CommitScheduleTick checks the observed execution fields and records the
// cadence and receipt in one transaction. A title-only change can still fire.
// A nil run advances a repeated busy skip or retirement without a receipt.
// A failure receipt can be recorded without advancing the schedule.
func (s *Store) CommitScheduleTick(observed *Schedule, fields map[string]any, run *ScheduleRun) (bool, error) {
	var current Schedule
	var committed bool
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&current, "id = ?", observed.ID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return fmt.Errorf("store: load schedule for tick: %w", err)
		}
		if current.Status != ScheduleActive || !sameScheduleFire(current, *observed) {
			return nil
		}
		// Chain actual recurring attempts in claim order. A busy skip neither
		// counts nor breaks a streak, and a title edit keeps the same work.
		if run != nil && run.Status == ScheduleRunRunning && (current.EveryS > 0 || current.Cron != "") {
			if run.ID == "" {
				run.ID = NewID("srun_")
			}
			if fields == nil {
				fields = make(map[string]any)
			}
			run.PreviousCheckID = current.LastCheckID
			fields["last_check_id"] = run.ID
		}
		if len(fields) != 0 {
			if err := advanceScheduleTick(tx, current.ID, fields); err != nil {
				return err
			}
		}
		if run != nil {
			if err := insertScheduleRun(tx, run); err != nil {
				return err
			}
		}
		committed = true
		return nil
	})
	if committed && err == nil {
		// The current title can change independently of the execution fields.
		*observed = current
	}
	return committed && err == nil, err
}

func advanceScheduleTick(tx *gorm.DB, id string, fields map[string]any) error {
	fields["updated_at"] = time.Now().UTC()
	result := tx.Model(&Schedule{}).Where("id = ?", id).Updates(fields)
	if result.Error != nil {
		return fmt.Errorf("store: advance schedule tick: %w", result.Error)
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("store: advance schedule tick wrote %d rows", result.RowsAffected)
	}
	return nil
}

// FinishBusySkippedClaim settles an unbound recurring claim and returns its
// attempt to the budget. before is the schedule observed by CommitScheduleTick.
func (s *Store) FinishBusySkippedClaim(before Schedule, runID, summary string, next time.Time) (bool, error) {
	var settled bool
	err := s.db.Transaction(func(tx *gorm.DB) error {
		now := time.Now().UTC()
		run := tx.Model(&ScheduleRun{}).
			Where("id = ? AND schedule_id = ? AND status = ? AND COALESCE(turn_id, '') = ''", runID, before.ID, ScheduleRunRunning).
			Updates(map[string]any{
				"status": ScheduleRunSkippedBusy, "summary": summary, "unread": false,
				"ended_at": now, "updated_at": now,
			})
		if run.Error != nil || run.RowsAffected == 0 {
			return run.Error
		}
		settled = true

		var current Schedule
		row := tx.Where("id = ? AND run_count = ?", before.ID, before.RunCount+1).Find(&current)
		if row.Error != nil || row.RowsAffected == 0 {
			return row.Error
		}
		fields := map[string]any{"run_count": before.RunCount, "last_run_at": before.LastRunAt}
		if current.LastCheckID == runID {
			fields["last_check_id"] = before.LastCheckID
		}
		if current.Status == ScheduleDone && before.MaxRuns > 0 && before.RunCount+1 >= before.MaxRuns {
			// The provisional final claim still occupies its active slot.
			fields["status"] = ScheduleActive
			if !next.IsZero() && current.NextRunAt.Equal(before.NextRunAt) &&
				current.DelayS == before.DelayS && current.EveryS == before.EveryS && current.Cron == before.Cron {
				fields["next_run_at"] = next
			}
		}
		return advanceScheduleTick(tx, before.ID, fields)
	})
	if err != nil {
		return false, fmt.Errorf("store: settle busy schedule claim: %w", err)
	}
	return settled, nil
}

// ErrScheduleFireChanged means the selected one-shot no longer permits a new turn.
var ErrScheduleFireChanged = errors.New("store: the one-shot schedule changed or expired before it could start")

// OneShotFireAdmission is the process-local reservation passed into turn admission.
type OneShotFireAdmission struct {
	Schedule  Schedule
	Run       ScheduleRun
	Clock     func() time.Time
	NewThread *Thread
}

func insertOneShotThread(tx *gorm.DB, turn *Turn, fire *OneShotFireAdmission) error {
	thread := fire.NewThread
	if fire.Run.Kind != ScheduleStandalone || thread.ID != turn.ThreadID || thread.ProjectID != fire.Schedule.ProjectID {
		return ErrScheduleRunConflict
	}
	if thread.ProjectID != "" {
		result := tx.Model(&Project{}).Where("id = ?", thread.ProjectID).Update("updated_at", time.Now().UTC())
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrScheduleFireChanged
		}
	}
	return insertThreadRow(tx, thread)
}

func admitOneShotFire(tx *gorm.DB, turn *Turn, fire *OneShotFireAdmission) error {
	observed, run := fire.Schedule, fire.Run
	if !turn.ScheduleContinue || run.ID == "" || run.ID != turn.ScheduleRunID ||
		run.Status != ScheduleRunRunning || run.TurnID != "" || fire.Clock == nil ||
		run.ScheduleID != observed.ID || (run.ThreadID != "" && run.ThreadID != turn.ThreadID) {
		return ErrScheduleRunConflict
	}
	var current Schedule
	if err := tx.First(&current, "id = ?", observed.ID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrScheduleFireChanged
		}
		return fmt.Errorf("store: load one-shot schedule: %w", err)
	}
	now := fire.Clock()
	if current.Status != ScheduleActive || current.DelayS <= 0 ||
		!sameScheduleFire(current, observed) || current.FireLimitReached(now) {
		return ErrScheduleFireChanged
	}
	run.ThreadID, run.TurnID = turn.ThreadID, turn.ID
	if err := insertScheduleRun(tx, &run); err != nil {
		return err
	}
	return advanceScheduleTick(tx, current.ID, map[string]any{
		"status": ScheduleDone, "run_count": current.RunCount + 1, "last_run_at": now,
	})
}

func sameScheduleFire(a, b Schedule) bool {
	return a.Status == b.Status && a.Kind == b.Kind && a.CreatedAt.Equal(b.CreatedAt) &&
		a.ThreadID == b.ThreadID && a.ProjectID == b.ProjectID &&
		a.OriginThreadID == b.OriginThreadID && a.CreatedBy == b.CreatedBy &&
		a.ProviderID == b.ProviderID && a.Model == b.Model && a.ReasoningEffort == b.ReasoningEffort &&
		a.Prompt == b.Prompt && a.DelayS == b.DelayS && a.EveryS == b.EveryS && a.Cron == b.Cron &&
		a.NextRunAt.Equal(b.NextRunAt) && a.RunCount == b.RunCount && a.MaxRuns == b.MaxRuns &&
		sameScheduleTime(a.UntilAt, b.UntilAt) && sameScheduleTime(a.LastRunAt, b.LastRunAt) &&
		a.ArmedTurnID == b.ArmedTurnID
}

func sameScheduleTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}
