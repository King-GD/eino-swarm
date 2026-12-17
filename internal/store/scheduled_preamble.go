package store

import (
	"time"

	"gorm.io/gorm"
)

// RecordScheduledPreamble counts a confirmed, withheld final on the running
// fire. Only its immediate predecessor's committed error can extend the streak.
// A changed task, one-shot or terminal schedule cannot be paused by this run.
func (s *Store) RecordScheduledPreamble(turn *Turn, limit int) (streak int, paused bool, err error) {
	if turn == nil || !turn.ScheduleContinue || turn.ScheduleRunID == "" || turn.ID == "" || turn.ThreadID == "" || limit <= 0 {
		return 0, false, nil
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		var bound struct {
			ScheduleID string
			Previous   int
		}
		result := tx.Table("schedule_runs AS r").
			Select("r.schedule_id, COALESCE(p.preamble_streak, 0) AS previous").
			Joins("JOIN schedules AS s ON s.id = r.schedule_id AND s.last_check_id = r.id AND s.status = ?", ScheduleActive).
			Joins("LEFT JOIN schedule_runs AS p ON p.id = r.previous_check_id AND p.schedule_id = r.schedule_id AND p.status = ?", ScheduleRunError).
			Where("r.id = ? AND r.turn_id = ? AND r.thread_id = ? AND r.status = ?", turn.ScheduleRunID, turn.ID, turn.ThreadID, ScheduleRunRunning).
			Where("s.kind = r.kind AND (s.kind = ? OR s.thread_id = r.thread_id) AND (s.every_s > 0 OR s.cron <> '')", ScheduleStandalone).
			Scan(&bound)
		if result.Error != nil || result.RowsAffected == 0 {
			return result.Error
		}
		streak = bound.Previous + 1
		if err := requireScheduleAnswerWrite(tx.Model(&ScheduleRun{}).Where("id = ?", turn.ScheduleRunID).
			Update("preamble_streak", streak), 1); err != nil {
			return err
		}
		if streak < limit {
			return nil
		}
		paused = true
		return requireScheduleAnswerWrite(tx.Model(&Schedule{}).
			Where("id = ? AND last_check_id = ? AND status = ?", bound.ScheduleID, turn.ScheduleRunID, ScheduleActive).
			Updates(map[string]any{"status": SchedulePaused, "updated_at": time.Now().UTC()}), 1)
	})
	if err != nil {
		return 0, false, err
	}
	return streak, paused, nil
}

// HasScheduledExecution checks for a report or an observed tool receipt before
// the policy call. A model-retry placeholder has the same marker in both
// fields. Fetch only a presence bit, even on turns with large tool output.
func (s *Store) HasScheduledExecution(threadID, turnID, retryPlaceholder string) (bool, error) {
	var found int
	result := s.db.Model(&Event{}).Select("1").
		Where("thread_id = ? AND turn_id = ?", threadID, turnID).
		Where("kind IN ?", []string{"schedule_report", "builtin_tool", "tool_result"}).
		Where("kind <> 'tool_result' OR COALESCE(text,'') <> ? OR COALESCE(err,'') <> ?", retryPlaceholder, retryPlaceholder).
		Limit(1).Scan(&found)
	return found == 1, result.Error
}
