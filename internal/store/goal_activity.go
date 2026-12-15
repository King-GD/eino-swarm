package store

import "fmt"

// RecentGoalAttempts is a bounded, newest-first view. Human Start is a new
// budget even when its notice is attached to the previous turn.
func (s *Store) RecentGoalAttempts(threadID string, limit int) ([]Turn, error) {
	if limit <= 0 {
		return nil, nil
	}
	var attempts []Turn
	reset := s.db.Model(&Event{}).Select("COALESCE(MAX(seq),0)").Where("thread_id = ? AND (kind IN ? OR (kind='goal_resumed' AND role='human'))", threadID, []string{"goal", "goal_edited"})
	err := s.db.Select("id", "seq", "status", "goal_continue", "schedule_continue", "error").
		Where("thread_id = ?", threadID).
		Where("EXISTS (SELECT 1 FROM events WHERE thread_id = turns.thread_id AND turn_id = turns.id AND kind IN ('done','error') AND agent_id = 'manager' AND seq > (?))", reset).
		Order("seq DESC").Limit(limit).Find(&attempts).Error
	if err != nil {
		return nil, fmt.Errorf("store: read recent goal attempts: %w", err)
	}
	return attempts, nil
}

// GoalActivityEvents excludes large model traces and private checkpoints. Read
// at most one extra row so callers can decline to compare incomplete turns.
func (s *Store) GoalActivityEvents(threadID, turnID string, limit int) ([]Event, error) {
	if limit <= 0 {
		return nil, nil
	}
	var rows []Event
	err := s.db.Table("events INDEXED BY idx_evt_thread_turn_kind_seq").
		Select("seq", "kind", "agent_id", "tool_call_id", "text", "err").
		Where("thread_id = ? AND turn_id = ? AND kind IN ?", threadID, turnID, []string{"tool_call", "tool_result", GoalProgressKind, "finished", "spawned"}).
		Order("seq").Limit(limit + 1).Find(&rows).Error
	return rows, err
}

// GoalRecoveryCalls reads the most recent manager actions for a failed
// attempt. A later goal or human Start owns a different recovery window.
func (s *Store) GoalRecoveryCalls(threadID string, turns []string, revision int64, limit int) ([]Event, error) {
	if len(turns) == 0 || limit <= 0 {
		return nil, nil
	}
	var rows []Event
	err := s.db.Select("seq", "text", "turn_id", "tool_call_id").
		Where("thread_id=? AND turn_id IN ? AND seq > ? AND kind='tool_call' AND agent_id='manager' AND worker_generation=0", threadID, turns, revision).
		Order("seq DESC").Limit(limit).Find(&rows).Error
	return rows, err
}
