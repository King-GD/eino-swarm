package store

import (
	"fmt"
	"time"

	"gorm.io/gorm"
)

// CommitSteerDelivery moves the exact queued revision into the transcript.
// The queue claim, attachment binding and both replay rows commit together.
func (s *Store) CommitSteerDelivery(event *Event, message Message, files []Attachment, queued *Followup) error {
	threadID := event.ThreadID
	if queued != nil && queued.ThreadID != threadID {
		return ErrNotFound
	}
	seq, err := s.nextEventSeq(threadID)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	event.Seq, event.CreatedAt = seq, now
	message.ThreadID, message.TurnID, message.EventSeq, message.CreatedAt = threadID, event.TurnID, seq, now
	message.Seq = s.nextSeq(s.msgSeq, threadID, func() int64 { return s.maxSeq(&Message{}, "seq", threadID) })
	err = s.db.Transaction(func(tx *gorm.DB) error {
		if queued != nil {
			if err := deleteFollowupRevision(tx, queued, false); err != nil {
				return err
			}
		}
		for _, file := range files {
			if err := bindAttachmentTurn(tx, threadID, file.RelPath, event.TurnID); err != nil {
				return err
			}
		}
		if written := tx.Create(event); written.Error != nil {
			return written.Error
		} else if written.RowsAffected != 1 {
			return fmt.Errorf("steer event wrote %d rows", written.RowsAffected)
		}
		if written := tx.Create(&message); written.Error != nil {
			return written.Error
		} else if written.RowsAffected != 1 {
			return fmt.Errorf("steer input wrote %d rows", written.RowsAffected)
		}
		return nil
	})
	if err := s.threadWriteErr(threadID, err); err != nil {
		return fmt.Errorf("store: commit steering delivery: %w", err)
	}
	return nil
}
