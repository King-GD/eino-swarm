package store

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// ErrScheduleRunConflict means this turn cannot use the claimed fire. Cleanup
// must preserve a different owner's claim and an already-terminal run.
var ErrScheduleRunConflict = errors.New("store: scheduled fire is not runnable by this turn")

// BindRunIfUnbound is the shared pre-runtime gate for starting and restoring
// a scheduled turn. Its persisted source and claim are checked in one tx.
func (s *Store) BindRunIfUnbound(threadID, turnID, runID string) error {
	if runID == "" {
		return fmt.Errorf("%w: the turn has no persisted fire", ErrScheduleRunConflict)
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		var turn Turn
		if err := tx.First(&turn, "id = ?", turnID).Error; err != nil {
			return fmt.Errorf("store: load scheduled turn: %w", err)
		}
		if turn.ThreadID != threadID || !turn.ScheduleContinue || turn.ScheduleRunID != runID {
			return fmt.Errorf("%w: the persisted turn does not name this fire", ErrScheduleRunConflict)
		}
		return bindScheduleRun(tx, &turn)
	})
}

// bindScheduleRun accepts a turn already persisted inside the caller's transaction.
func bindScheduleRun(tx *gorm.DB, turn *Turn) error {
	var run ScheduleRun
	if err := tx.First(&run, "id = ?", turn.ScheduleRunID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("%w: the claimed fire is missing", ErrScheduleRunConflict)
		}
		return fmt.Errorf("store: load claimed fire: %w", err)
	}
	if run.Status != ScheduleRunRunning || (run.ThreadID != "" && run.ThreadID != turn.ThreadID) || (run.TurnID != "" && run.TurnID != turn.ID) {
		return fmt.Errorf("%w: the fire finished or belongs to another turn", ErrScheduleRunConflict)
	}
	if run.ThreadID == turn.ThreadID && run.TurnID == turn.ID {
		return nil
	}
	result := tx.Model(&ScheduleRun{}).Where("id = ?", run.ID).Updates(map[string]any{
		"thread_id": turn.ThreadID, "turn_id": turn.ID, "updated_at": time.Now().UTC(),
	})
	if result.Error != nil {
		return fmt.Errorf("store: bind claimed fire: %w", result.Error)
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("store: bind claimed fire wrote %d rows", result.RowsAffected)
	}
	return nil
}
