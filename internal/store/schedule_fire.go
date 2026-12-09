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
// A nil run is a repeated busy skip or retirement and needs no new receipt.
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
		fields["updated_at"] = time.Now().UTC()
		result := tx.Model(&Schedule{}).Where("id = ?", current.ID).Updates(fields)
		if result.Error != nil {
			return fmt.Errorf("store: advance schedule tick: %w", result.Error)
		}
		if result.RowsAffected != 1 {
			return fmt.Errorf("store: advance schedule tick wrote %d rows", result.RowsAffected)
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
