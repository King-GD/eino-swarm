package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

// ErrPeerDraftInvalid identifies incomplete outgoing task drafts.
var ErrPeerDraftInvalid = errors.New("store: invalid peer task draft")

// ErrPeerDraftLimit means the task already has the maximum pending proposals.
var ErrPeerDraftLimit = errors.New("store: too many pending peer task drafts")

const maxPendingPeerDrafts = 32

// PeerDraft is a proposal that must be approved before sending.
type PeerDraft struct {
	ThreadID string `gorm:"primaryKey;size:64" json:"thread_id"`
	ID       string `gorm:"primaryKey;size:128" json:"id"`
	DeviceID string `gorm:"size:128;not null" json:"device_id"`
	// DeviceName is the display label captured from the verified roster.
	DeviceName string     `gorm:"size:400" json:"device_name,omitempty"`
	ProjectID  string     `gorm:"size:64" json:"project_id,omitempty"`
	Title      string     `gorm:"size:400;not null" json:"title"`
	Text       string     `gorm:"not null" json:"text"`
	CreatedAt  time.Time  `gorm:"not null" json:"created_at"`
	SentAt     *time.Time `json:"sent_at,omitempty"`
}

// PutPeerDraft records the proposed contents immutably. An exact retry
// returns the original identity, timestamp and any existing send receipt.
func (s *Store) PutPeerDraft(ctx context.Context, in PeerDraft) (PeerDraft, error) {
	if len(in.ThreadID) > 64 || in.ThreadID == "" || len(in.ID) > 128 ||
		strings.TrimSpace(in.DeviceID) == "" || len(in.DeviceID) > 128 || len(in.DeviceName) > 400 || len(in.ProjectID) > 64 ||
		strings.TrimSpace(in.Title) == "" || len(in.Title) > 400 ||
		strings.TrimSpace(in.Text) == "" || len(in.Text) > 32<<10 {
		return PeerDraft{}, ErrPeerDraftInvalid
	}
	if in.ID == "" {
		in.ID = NewID("pd_")
	}
	in.CreatedAt = time.Now().UTC()
	in.SentAt = nil
	var out PeerDraft
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		err := tx.Where("thread_id = ? AND id = ?", in.ThreadID, in.ID).Take(&out).Error
		if err == nil {
			if out.DeviceID != in.DeviceID || out.DeviceName != in.DeviceName || out.ProjectID != in.ProjectID || out.Title != in.Title || out.Text != in.Text {
				return ErrPeerConflict
			}
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err := peerOwnerExists(tx, &Thread{}, in.ThreadID); err != nil {
			return err
		}
		var pending int64
		if err := tx.Model(&PeerDraft{}).Where("thread_id = ? AND sent_at IS NULL", in.ThreadID).Count(&pending).Error; err != nil {
			return err
		}
		if pending >= maxPendingPeerDrafts {
			return ErrPeerDraftLimit
		}
		out = in
		return tx.Create(&out).Error
	})
	if err != nil {
		return PeerDraft{}, fmt.Errorf("store: save peer task draft: %w", err)
	}
	return out, nil
}

// ListPeerDrafts returns pending proposals first followed by recent sends.
func (s *Store) ListPeerDrafts(ctx context.Context, threadID string) ([]PeerDraft, error) {
	out := []PeerDraft{}
	err := s.db.WithContext(ctx).Where("thread_id = ?", threadID).
		Order("sent_at IS NOT NULL ASC, created_at DESC, id DESC").Limit(2 * maxPendingPeerDrafts).Find(&out).Error
	if err != nil {
		return nil, fmt.Errorf("store: list peer task drafts: %w", err)
	}
	return out, nil
}

// GetPeerDraft reads one proposal by its local owner and stable ID.
func (s *Store) GetPeerDraft(ctx context.Context, threadID, id string) (PeerDraft, error) {
	var out PeerDraft
	err := s.db.WithContext(ctx).Where("thread_id = ? AND id = ?", threadID, id).Take(&out).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return PeerDraft{}, ErrNotFound
	}
	if err != nil {
		return PeerDraft{}, fmt.Errorf("store: read peer task draft: %w", err)
	}
	return out, nil
}

// MarkPeerDraftSent retains the first successful remote delivery observation.
func (s *Store) MarkPeerDraftSent(ctx context.Context, threadID, id string) error {
	res := s.db.WithContext(ctx).Model(&PeerDraft{}).Where("thread_id = ? AND id = ?", threadID, id).
		UpdateColumn("sent_at", gorm.Expr("COALESCE(sent_at, ?)", time.Now().UTC()))
	if res.Error != nil {
		return fmt.Errorf("store: mark peer task draft sent: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}
