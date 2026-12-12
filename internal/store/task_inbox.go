package store

import (
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"
)

const KindTaskMessage = "task_message"

// AppendTaskMessage checks current authority only on live sends. Replaying
// historical events must not require the sender to still exist.
func (s *Store) AppendTaskMessage(e *Event) error {
	return s.appendEvent(s.db, e, insertTaskMessage)
}

func insertTaskMessage(db *gorm.DB, e *Event) error {
	e.Completion = false
	if e.Kind != KindTaskMessage || e.ThreadID == "" || e.SourceThreadID == "" ||
		e.SourceThreadID == e.ThreadID || e.SourceTurnID == "" || strings.TrimSpace(e.Text) == "" {
		return errors.New("store: invalid task message")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := insertTimelineEvent(tx, e); err != nil {
			return err
		}
		// Check the inserted row and both endpoints under the same SQLite
		// write lock. A stale sender, skipped or rewritten insert rolls back.
		var matches int64
		err := tx.Table("events AS ev").
			Joins("JOIN threads AS src ON src.id = ev.source_thread_id AND src.archived = ?", false).
			Joins("JOIN threads AS dst ON dst.id = ev.thread_id AND dst.archived = ?", false).
			Joins("JOIN turns AS origin ON origin.id = ev.source_turn_id AND origin.thread_id = src.id").
			Where("ev.id = ? AND ev.thread_id = ? AND ev.seq = ? AND ev.turn_id = ?", e.ID, e.ThreadID, e.Seq, e.TurnID).
			Where("ev.source_thread_id = ? AND ev.source_turn_id = ?", e.SourceThreadID, e.SourceTurnID).
			Where("ev.kind = ? AND ev.agent_id = ? AND ev.text = ?", e.Kind, e.AgentID, e.Text).
			Count(&matches).Error
		if err != nil {
			return err
		}
		if matches != 1 {
			return errors.New("store: task message changed or its sender or recipient is no longer available")
		}
		return nil
	})
}

type TaskInboxPage struct {
	Events []Event
	Next   int64
	More   bool
}

// ReadTaskInbox commits a page and its default cursor on one snapshot. A
// rewind that wins the write race invalidates an older pending advancement.
func (s *Store) ReadTaskInbox(threadID string, after *int64, limit int) (TaskInboxPage, error) {
	var page TaskInboxPage
	if limit < 1 || limit > 100 || (after != nil && *after < 0) {
		return page, errors.New("after_seq must be nonnegative and limit must be 1 to 100")
	}
	err := s.db.Transaction(func(tx *gorm.DB) error {
		th, err := getThread(tx.Select("task_message_through_seq"), threadID)
		if err != nil {
			return err
		}
		page.Next = th.TaskMessageThroughSeq
		if after != nil {
			page.Next = *after
		}
		rows, err := listEventsOfKind(tx, threadID, KindTaskMessage, page.Next, limit+1)
		if err != nil || len(rows) == 0 {
			return err
		}
		page.More = len(rows) > limit
		page.Events = rows[:min(len(rows), limit)]
		page.Next = page.Events[len(page.Events)-1].Seq
		if page.Next <= th.TaskMessageThroughSeq {
			return nil
		}
		if err := advanceTaskMessageCursor(tx, threadID, page.Next); err != nil {
			return err
		}
		saved, err := getThread(tx.Select("task_message_through_seq"), threadID)
		if err != nil {
			return err
		}
		if saved.TaskMessageThroughSeq != page.Next {
			return fmt.Errorf("store: task message cursor did not reach sequence %d", page.Next)
		}
		return nil
	})
	if err != nil {
		return TaskInboxPage{}, err
	}
	return page, nil
}
