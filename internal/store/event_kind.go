package store

import (
	"fmt"

	"gorm.io/gorm"
)

// ListEventsOfKind pages a durable inbox without scanning unrelated tool
// streams. The cursor remains the timeline sequence used by replay and Trace.
func (s *Store) ListEventsOfKind(threadID, kind string, since int64, limit int) ([]Event, error) {
	return listEventsOfKind(s.db, threadID, kind, since, limit)
}

func listEventsOfKind(db *gorm.DB, threadID, kind string, since int64, limit int) ([]Event, error) {
	var events []Event
	err := db.Where("thread_id = ? AND kind = ? AND seq > ?", threadID, kind, since).
		Order("seq asc").Limit(limit).Find(&events).Error
	if err != nil {
		return nil, fmt.Errorf("store: list event kind: %w", err)
	}
	return events, nil
}

// AdvanceTaskMessageCursor never lets a reread of an older page regress the
// default inbox cursor. Explicit after_seq can always recover old messages.
func (s *Store) AdvanceTaskMessageCursor(threadID string, seq int64) error {
	return advanceTaskMessageCursor(s.db, threadID, seq)
}

func advanceTaskMessageCursor(db *gorm.DB, threadID string, seq int64) error {
	if err := db.Model(&Thread{}).Where("id = ? AND task_message_through_seq < ?", threadID, seq).
		UpdateColumn("task_message_through_seq", seq).Error; err != nil {
		return fmt.Errorf("store: advance task message cursor: %w", err)
	}
	return nil
}

// FirstTurnEventKind returns only the earliest matching kind. Each lookup is
// bounded by the thread, turn and kind index, even for a very large transcript.
// Older turns can carry a mode transition after their last model response.
func (s *Store) FirstTurnEventKind(threadID, turnID string, kinds ...string) (string, error) {
	var first Event
	for _, kind := range kinds {
		var item Event
		err := s.db.Table("events INDEXED BY idx_evt_thread_turn_kind_seq").
			Select("kind", "seq").Where("thread_id = ? AND turn_id = ? AND kind = ? AND seq > 0", threadID, turnID, kind).
			Order("seq asc").Limit(1).Find(&item).Error
		if err != nil {
			return "", fmt.Errorf("store: first turn event kind: %w", err)
		}
		if item.Seq > 0 && (first.Seq == 0 || item.Seq < first.Seq) {
			first = item
		}
	}
	return first.Kind, nil
}
