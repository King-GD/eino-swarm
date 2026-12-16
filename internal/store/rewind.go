package store

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"gorm.io/gorm"
)

const KindRewound = "rewound"

// RewindReplacement carries the input that must survive the same commit as
// the cut. Turn.PlanModeAtStart binds the edit to its prepared mode.
// BeforeUser optionally persists the explicitly selected answer mode.
type RewindReplacement struct {
	Turn        *Turn
	Message     Message
	Attachments []Attachment
	BeforeUser  *Event
	UserEvent   Event
}

// TruncateFromEventSeq drops the named event and everything after it: later
// turns, their model messages, their model-call records, and any queued
// follow-up. Metadata owned by a removed turn is also dropped even if it
// precedes that turn's user event. Earlier turns stay. A visible collaboration
// view is invalidated in the same transaction. The marker is committed with
// the cut, above the removed events, so a reconnecting reader can always
// discover the cut using its previous cursor. The returned turn IDs allow
// the caller to retire any late writers for those turns.
func (s *Store) TruncateFromEventSeq(threadID string, fromSeq int64) (Event, []string, error) {
	return s.truncateFromEventSeq(threadID, fromSeq, nil)
}

// ReplaceFromEventSeq makes the edited input recoverable in the same
// transaction that removes the original input and records the rewind.
func (s *Store) ReplaceFromEventSeq(fromSeq int64, edit *RewindReplacement) (Event, []string, error) {
	if edit == nil || edit.Turn == nil || edit.Turn.PlanModeAtStart == nil {
		return Event{}, nil, ErrPlanChanged
	}
	s.initTurn(edit.Turn)
	edit.Message.ThreadID, edit.Message.TurnID = edit.Turn.ThreadID, edit.Turn.ID
	edit.Message.CreatedAt = edit.Turn.StartedAt
	edit.Message.Seq = s.nextSeq(s.msgSeq, edit.Turn.ThreadID, func() int64 {
		return s.maxSeq(&Message{}, "seq", edit.Turn.ThreadID)
	})
	return s.truncateFromEventSeq(edit.Turn.ThreadID, fromSeq, edit)
}

func (s *Store) truncateFromEventSeq(threadID string, fromSeq int64, edit *RewindReplacement) (Event, []string, error) {
	if fromSeq <= 0 {
		return Event{}, nil, ErrNotFound
	}

	marker := Event{ThreadID: threadID, Kind: KindRewound, AgentID: swarm.DefaultManagerID, Text: strconv.FormatInt(fromSeq, 10)}
	var ids []string
	err := s.db.Transaction(func(tx *gorm.DB) error {
		// A different client can change planning after tool preparation.
		// Check in the cut transaction before reserving a marker or deleting
		// any history, parked work or pending follow-ups.
		if edit != nil {
			plan := PlanTurnAdmission{ExpectedMode: *edit.Turn.PlanModeAtStart}
			if err := admitPlanTurn(tx, threadID, &plan); err != nil {
				return err
			}
		}
		var cut Event
		if err := tx.Where("thread_id = ? AND seq = ?", threadID, fromSeq).First(&cut).Error; err != nil {
			return err
		}
		var turn Turn
		if err := tx.First(&turn, "thread_id = ? AND id = ?", threadID, cut.TurnID).Error; err != nil {
			return err
		}
		var removed []Turn
		if err := tx.Select("id", "seq").Where("thread_id = ? AND (id = ? OR seq >= ?)", threadID, turn.ID, turn.Seq).Order("seq").Find(&removed).Error; err != nil {
			return err
		}
		marker.RewindFromTurn, marker.RewindFromTurnSeq = turn.ID, turn.Seq
		marker.RewindThroughTurnSeq = removed[len(removed)-1].Seq
		ids = make([]string, 0, len(removed))
		for _, row := range removed {
			ids = append(ids, row.ID)
		}
		if err := tx.Model(&Event{}).Distinct("turn_id").Where("thread_id = ? AND seq < ? AND turn_id IN ?", threadID, fromSeq, ids).
			Order("turn_id").Pluck("turn_id", &marker.RewindTurns).Error; err != nil {
			return err
		}
		seq, err := s.nextEventSeqOn(tx, threadID)
		if err != nil {
			return err
		}
		marker.Seq, marker.CreatedAt = seq, time.Now().UTC()
		if err := rewindTaskPanels(tx, threadID, fromSeq, ids); err != nil {
			return err
		}
		if err := tx.Where("thread_id = ? AND (seq >= ? OR turn_id IN ?)", threadID, fromSeq, ids).Delete(&Event{}).Error; err != nil {
			return err
		}
		if err := tx.Where("thread_id = ? AND event_seq >= ?", threadID, fromSeq).Delete(&ThreadWakeDecision{}).Error; err != nil {
			return err
		}
		// After restart, event numbering starts above the remaining timeline.
		// Owned events can precede the cut. Clamp to what actually remains,
		// without advancing a cursor past retained unread inbox messages.
		if err := tx.Model(&Thread{}).
			Where("id = ? AND task_message_through_seq > COALESCE((SELECT MAX(seq) FROM events WHERE thread_id = ?), 0)", threadID, threadID).
			UpdateColumn("task_message_through_seq", gorm.Expr("COALESCE((SELECT MAX(seq) FROM events WHERE thread_id = ?), 0)", threadID)).Error; err != nil {
			return err
		}
		if len(ids) > 0 {
			if err := tx.Where("thread_id = ? AND turn_id IN ?", threadID, ids).Delete(&Message{}).Error; err != nil {
				return err
			}
			if err := tx.Where("thread_id = ? AND turn_id IN ?", threadID, ids).Delete(&LLMCall{}).Error; err != nil {
				return err
			}
			if err := tx.Where("thread_id = ? AND turn_id IN ?", threadID, ids).Delete(&PendingScheduleAnswer{}).Error; err != nil {
				return err
			}
			if err := tx.Where("thread_id = ? AND id IN ?", threadID, ids).Delete(&Turn{}).Error; err != nil {
				return err
			}
		}
		if err := refreshCompletionWatermark(tx, threadID); err != nil {
			return err
		}
		if err := tx.Where("thread_id = ?", threadID).Delete(&Followup{}).Error; err != nil {
			return err
		}
		if err := s.clearBrokenCompact(tx, threadID); err != nil {
			return err
		}
		if err := requireRewindInsert(tx.Create(&marker)); err != nil {
			return err
		}
		if edit != nil {
			if err := s.insertRewindReplacement(tx, edit); err != nil {
				return err
			}
		}
		if err := indexThread(tx, threadID); err != nil {
			return err
		}
		if edit != nil && edit.BeforeUser != nil {
			return verifyHistoryReceipt(tx, edit.BeforeUser)
		}
		return nil
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Event{}, nil, ErrNotFound
	}
	if err != nil {
		return Event{}, nil, fmt.Errorf("store: truncate from seq %d: %w", fromSeq, err)
	}
	s.mu.Lock()
	delete(s.followupSeq, threadID)
	s.mu.Unlock()
	return marker, ids, nil
}

func (s *Store) insertRewindReplacement(tx *gorm.DB, edit *RewindReplacement) error {
	turn := edit.Turn
	if err := requireRewindInsert(tx.Create(turn)); err != nil {
		return err
	}
	for _, file := range edit.Attachments {
		if err := bindAttachmentTurn(tx, turn.ThreadID, file.RelPath, turn.ID); err != nil {
			return err
		}
	}
	if err := requireRewindInsert(tx.Create(&edit.Message)); err != nil {
		return err
	}
	if edit.BeforeUser != nil {
		if err := s.insertRewindEvent(tx, turn, edit.BeforeUser); err != nil {
			return err
		}
	}
	return s.insertRewindEvent(tx, turn, &edit.UserEvent)
}

func (s *Store) insertRewindEvent(tx *gorm.DB, turn *Turn, ev *Event) error {
	seq, err := s.nextEventSeqOn(tx, turn.ThreadID)
	if err != nil {
		return err
	}
	ev.ThreadID, ev.TurnID, ev.Seq, ev.CreatedAt = turn.ThreadID, turn.ID, seq, time.Now().UTC()
	return requireRewindInsert(tx.Create(ev))
}

func requireRewindInsert(write *gorm.DB) error {
	if write.Error != nil {
		return write.Error
	}
	if write.RowsAffected != 1 {
		return fmt.Errorf("store: expected one rewind insert, got %d", write.RowsAffected)
	}
	return nil
}

// GetEvent loads one timeline row by its per-conversation sequence number.
func (s *Store) GetEvent(threadID string, seq int64) (*Event, error) {
	var e Event
	err := s.db.Where("thread_id = ? AND seq = ?", threadID, seq).First(&e).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: get event: %w", err)
	}
	return &e, nil
}

func (s *Store) clearBrokenCompact(tx *gorm.DB, threadID string) error {
	var th Thread
	if err := tx.First(&th, "id = ?", threadID).Error; err != nil {
		return err
	}
	if th.CompactThroughSeq > 0 && th.CompactSummary != "" {
		var n int64
		if err := tx.Model(&Message{}).
			Where("thread_id = ? AND seq = ?", threadID, th.CompactThroughSeq).
			Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			if err := tx.Model(&Thread{}).Where("id = ?", threadID).Updates(map[string]any{
				"compact_summary":     "",
				"compact_through_seq": 0,
			}).Error; err != nil {
				return err
			}
		}
	}
	return s.clearBrokenSessionMemory(tx, threadID, &th)
}

func (s *Store) clearBrokenSessionMemory(tx *gorm.DB, threadID string, th *Thread) error {
	if th.SessionMemoryAttemptSeq > 0 {
		if err := tx.Model(&Thread{}).
			Where("id = ? AND NOT EXISTS (SELECT 1 FROM events WHERE thread_id = ? AND seq = ?)", threadID, threadID, th.SessionMemoryAttemptSeq).
			Updates(map[string]any{"session_memory_attempt_seq": 0, "session_memory_tokens": 0}).Error; err != nil {
			return err
		}
	}
	if th.SessionMemoryThroughSeq <= 0 || strings.TrimSpace(th.SessionMemory) == "" {
		return nil
	}
	var n int64
	if err := tx.Model(&Event{}).
		Where("thread_id = ? AND seq = ?", threadID, th.SessionMemoryThroughSeq).
		Count(&n).Error; err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	return tx.Model(&Thread{}).Where("id = ?", threadID).Updates(map[string]any{
		"session_memory":             "",
		"session_memory_through_seq": 0,
		"session_memory_tokens":      0,
		"session_memory_attempt_seq": 0,
	}).Error
}
