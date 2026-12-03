package store

import "fmt"

// MarkRunningScheduledTurnVisible durably retains an in-flight check on view
// admission. A durable manager terminal takes precedence over the turn row,
// which can still say running while finalization or recovery closes it.
func (s *Store) MarkRunningScheduledTurnVisible(threadID string) error {
	res := s.db.Model(&Turn{}).
		Where("thread_id = ? AND status = ? AND schedule_continue = ? AND schedule_result_visible = ?", threadID, TurnRunning, true, false).
		Where(`NOT EXISTS (SELECT 1 FROM events
			WHERE events.thread_id = turns.thread_id AND events.turn_id = turns.id
				AND events.kind IN ('done', 'error') AND COALESCE(events.agent_id, '') IN ('', 'manager')
				AND COALESCE(events.role, '') IN ('', 'manager'))`).
		UpdateColumn("schedule_result_visible", true)
	if res.Error != nil {
		return fmt.Errorf("store: preserve a visible scheduled turn: %w", res.Error)
	}
	return nil
}
