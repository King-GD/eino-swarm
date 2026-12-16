package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// EnqueueFollowup appends a waiting message to a conversation. The turn that
// is already running does not see it; the next one does, unless someone
// steers it in earlier.
func (s *Store) EnqueueFollowup(threadID, text string) (*Followup, error) {
	return s.EnqueueFollowupInput(threadID, text, nil, nil, false)
}

func (s *Store) EnqueueFollowupInput(threadID, text string, files []string, images []ImageRef, planningOnly bool) (*Followup, error) {
	th, err := s.GetThread(threadID)
	if err != nil {
		return nil, err
	}
	f := &Followup{
		ExecutionAllowed: !planningOnly && !th.PlanMode,
		ID:               NewID("fu_"),
		ThreadID:         threadID,
		Text:             text,
		Files:            files,
		Images:           images,
		CreatedAt:        time.Now().UTC(),
		Seq: s.nextSeq(s.followupSeq, threadID, func() int64 {
			return s.maxSeq(&Followup{}, "seq", threadID)
		}),
	}
	if err := s.threadWriteErr(threadID, s.db.Create(f).Error); err != nil {
		return nil, fmt.Errorf("store: enqueue follow-up: %w", err)
	}
	return f, nil
}

// ListFollowups returns waiting messages in the order they were typed.
func (s *Store) ListFollowups(threadID string) ([]Followup, error) {
	var out []Followup
	if err := s.db.Where("thread_id = ?", threadID).Order("seq asc").Find(&out).Error; err != nil {
		return nil, fmt.Errorf("store: list follow-ups: %w", err)
	}
	return out, nil
}

// GetFollowup loads one waiting message that belongs to this conversation.
func (s *Store) GetFollowup(threadID, id string) (*Followup, error) {
	var f Followup
	err := s.db.Where("id = ? AND thread_id = ?", id, threadID).First(&f).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: get follow-up: %w", err)
	}
	return &f, nil
}

// TakeFollowup claims a waiting message for manual delivery and returns the
// deleted contents, including any edit that committed before the claim.
func (s *Store) TakeFollowup(threadID, id string) (*Followup, error) {
	return s.TakeFollowupRevision(threadID, id, nil)
}

// TakeFollowupRevision removes the exact queue version copied to a draft.
// An ordinary deletion without a revision still targets the current row.
func (s *Store) TakeFollowupRevision(threadID, id string, expected *int64) (*Followup, error) {
	var f Followup
	query := s.db.Clauses(clause.Returning{}).Where("id = ? AND thread_id = ?", id, threadID)
	if expected != nil {
		query = query.Where("seq = ?", *expected)
	}
	res := query.Delete(&f)
	if res.Error != nil {
		return nil, fmt.Errorf("store: take follow-up: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		if expected != nil {
			return nil, ErrDraftFollowupChanged
		}
		return nil, ErrNotFound
	}
	return &f, nil
}

// DeleteFollowup drops one waiting message. Missing is not found, not success:
// a Steer click on a row that already flushed would otherwise look like it worked.
func (s *Store) DeleteFollowup(threadID, id string) error {
	res := s.db.Where("id = ? AND thread_id = ?", id, threadID).Delete(&Followup{})
	if res.Error != nil {
		return fmt.Errorf("store: delete follow-up: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func isBusy(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	return strings.Contains(s, "SQLITE_BUSY") || strings.Contains(s, "database is locked")
}

func retryBusy(n int, fn func() error) error {
	var err error
	for i := 0; i < n; i++ {
		err = fn()
		if err == nil || !isBusy(err) {
			return err
		}
		time.Sleep(time.Duration(15*(i+1)) * time.Millisecond)
	}
	return err
}

// PopFollowup removes and returns the oldest waiting message, or nil when the
// queue is empty. Used when a finished turn starts the next follow-up.
func (s *Store) PopFollowup(threadID string) (*Followup, error) {
	var out *Followup
	err := retryBusy(8, func() error {
		for {
			list, err := s.ListFollowups(threadID)
			if err != nil {
				return err
			}
			if len(list) == 0 {
				out = nil
				return nil
			}
			f := list[0]
			var claimed Followup
			deleted := s.db.Clauses(clause.Returning{}).
				Where("id = ? AND thread_id = ? AND seq = ?", f.ID, threadID, f.Seq).Delete(&claimed)
			if deleted.Error != nil {
				return deleted.Error
			}
			// An edit moves this request behind other waiting work. Reselect
			// if its position changed or another sender already claimed it.
			if deleted.RowsAffected == 0 {
				continue
			}
			// Restoration may reuse this FIFO position; return the deleted
			// contents rather than the snapshot taken before that restore.
			out = &claimed
			return nil
		}
	})
	if err != nil {
		return nil, fmt.Errorf("store: pop follow-up: %w", err)
	}
	return out, nil
}

// RequeueFollowup rewrites a waiting message and puts it at the back of the
// FIFO. Submitting an edit must not keep the old place in line: the user
// just re-sent it.
func (s *Store) RequeueFollowup(threadID, id, text string) (*Followup, error) {
	planning, err := s.ThreadPlanMode(context.Background(), threadID)
	if err != nil {
		return nil, err
	}
	f, err := s.GetFollowup(threadID, id)
	if err != nil {
		return nil, err
	}
	f.Text = text
	f.Seq = s.nextSeq(s.followupSeq, threadID, func() int64 {
		return s.maxSeq(&Followup{}, "seq", threadID)
	})
	// Editing in planning can narrow the scope. An edit, including one
	// based on an older snapshot, can never widen an existing restriction.
	updated := s.db.Model(f).Clauses(clause.Returning{}).Where("id = ? AND thread_id = ?", id, threadID).
		Updates(map[string]any{"text": f.Text, "seq": f.Seq, "execution_allowed": gorm.Expr(
			"execution_allowed AND ? AND EXISTS (SELECT 1 FROM threads WHERE id = ? AND plan_mode = ?)", !planning, threadID, false)})
	if updated.Error != nil {
		return nil, fmt.Errorf("store: requeue follow-up: %w", updated.Error)
	}
	if updated.RowsAffected == 0 {
		return nil, ErrNotFound
	}
	return f, nil
}

// UnshiftFollowup puts a popped message back at the front of the queue, which
// is how a follow-up survives a StartTurn that lost the race to another run.
func (s *Store) UnshiftFollowup(f *Followup) error {
	if f == nil {
		return nil
	}
	if _, err := s.GetThread(f.ThreadID); err != nil {
		return err
	}
	var minSeq int64
	if err := s.db.Model(&Followup{}).Where("thread_id = ?", f.ThreadID).
		Select("COALESCE(MIN(seq), 1)").Scan(&minSeq).Error; err != nil {
		return fmt.Errorf("store: unshift follow-up: %w", err)
	}
	f.Seq = minSeq - 1
	if f.ID == "" {
		f.ID = NewID("fu_")
	}
	if f.CreatedAt.IsZero() {
		f.CreatedAt = time.Now().UTC()
	}
	if err := s.db.Create(f).Error; err != nil {
		return fmt.Errorf("store: unshift follow-up: %w", err)
	}
	return nil
}
