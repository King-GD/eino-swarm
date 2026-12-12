package store

import (
	"context"
	"errors"

	"gorm.io/gorm"
)

// AppendHistoryReceipt publishes a live read attempt or a standalone
// report choice only if its owner and exact payload survived insertion.
// Already transactional admission, edits and inheritance use the same
// check on their own transaction.
func (s *Store) AppendHistoryReceipt(ctx context.Context, e *Event) error {
	if e.Kind != "history_read_started" && e.Kind != "history_report_requested" {
		return errors.New("store: invalid history receipt kind")
	}
	return s.appendEvent(s.db.WithContext(ctx), e, func(db *gorm.DB, ev *Event) error {
		ev.Completion = false
		return db.Transaction(func(tx *gorm.DB) error {
			if err := insertTimelineEvent(tx, ev); err != nil {
				return err
			}
			return verifyHistoryReceipt(tx, ev)
		})
	})
}

// RowsAffected alone cannot establish what an AFTER INSERT trigger left.
func verifyHistoryReceipt(tx *gorm.DB, e *Event) error {
	var n int64
	err := tx.Table("events AS ev").
		Joins("JOIN threads AS th ON th.id=ev.thread_id").
		Joins("JOIN turns AS owner ON owner.id=ev.turn_id AND owner.thread_id=th.id").
		Where("ev.id=? AND ev.thread_id=? AND ev.turn_id=? AND ev.seq=?", e.ID, e.ThreadID, e.TurnID, e.Seq).
		Where("ev.kind=? AND ev.source_turn_id=? AND ev.tool_call_id=? AND ev.text=?", e.Kind, e.SourceTurnID, e.ToolCallID, e.Text).
		Where("ev.kind <> ? OR EXISTS (SELECT 1 FROM turns AS src WHERE src.id=ev.source_turn_id AND src.thread_id=th.id AND src.seq > 0 AND src.seq < owner.seq)", "history_registry_inherited").
		Count(&n).Error
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("store: history receipt or owner changed during insertion")
	}
	return nil
}
