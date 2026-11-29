package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
)

const (
	PeerMessage    = "message"
	PeerDelegation = "delegate"
)

// ErrPeerConflict means an existing request has different content or ownership.
var ErrPeerConflict = errors.New("store: peer request conflicts with recorded request")

// PeerRecord records an incoming peer action. Only the authenticated source
// device can use the same request ID again, and only for identical content.
type PeerRecord struct {
	SourceDevice   string           `gorm:"primaryKey;size:128" json:"source_device"`
	ID             string           `gorm:"primaryKey;size:128" json:"id"`
	Op             string           `gorm:"size:16;not null;index:idx_peer_task_messages,priority:2" json:"op"`
	ProjectID      string           `gorm:"size:64" json:"project_id,omitempty"`
	SourceThreadID string           `gorm:"size:64" json:"source_thread_id,omitempty"`
	TargetThreadID string           `gorm:"size:64;index:idx_peer_task_messages,priority:1" json:"target_thread_id,omitempty"`
	Title          string           `gorm:"size:400" json:"title,omitempty"`
	Text           string           `gorm:"not null" json:"text"`
	Attachments    []PeerAttachment `gorm:"serializer:json" json:"attachments,omitempty"`
	ThreadID       string           `gorm:"size:64;not null;default:''" json:"thread_id,omitempty"`
	TurnID         string           `gorm:"size:64;not null;default:''" json:"turn_id,omitempty"`
	CreatedAt      time.Time        `gorm:"not null;index" json:"created_at"`
	DeletedAt      *time.Time       `json:"-"`
}

// PeerAttachment identifies an immutable file sent before the delegation.
type PeerAttachment struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
	Offset int64  `json:"offset,omitempty"`
	Done   bool   `json:"done,omitempty"`
}

// Valid validates the stable attachment descriptor before any paths are used.
func (a PeerAttachment) Valid() bool {
	if !peerDigest(a.ID) || !peerDigest(a.SHA256) || a.Size < 0 || a.Size > 256<<20 ||
		len(a.Name) > 150 || strings.TrimSpace(a.Name) == "" || a.Name == "." || a.Name == ".." ||
		strings.ContainsAny(a.Name, "/\\<>:\"|?*") || len(a.Path) > 216 {
		return false
	}
	for _, r := range a.Name {
		if r < 32 || r == 127 {
			return false
		}
	}
	return a.Path == "" || !strings.ContainsAny(a.Path, "/\\")
}

func peerDigest(s string) bool {
	if len(s) != sha256.Size*2 || s != strings.ToLower(s) {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// SavePeerRecord adds a peer action or joins an identical durable request.
func (s *Store) SavePeerRecord(ctx context.Context, rec PeerRecord) (PeerRecord, error) {
	var saved PeerRecord
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		err := tx.Where("source_device = ? AND id = ?", rec.SourceDevice, rec.ID).Take(&saved).Error
		if err == nil {
			if saved.DeletedAt != nil {
				return ErrNotFound
			}
			if saved.Op != rec.Op || saved.ProjectID != rec.ProjectID || saved.SourceThreadID != rec.SourceThreadID ||
				saved.TargetThreadID != rec.TargetThreadID || saved.Title != rec.Title || saved.Text != rec.Text ||
				!slices.Equal(saved.Attachments, rec.Attachments) {
				return ErrPeerConflict
			}
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if rec.TargetThreadID != "" {
			if err := peerOwnerExists(tx, &Thread{}, rec.TargetThreadID); err != nil {
				return err
			}
		}
		if rec.ProjectID != "" {
			if err := peerOwnerExists(tx, &Project{}, rec.ProjectID); err != nil {
				return err
			}
		}
		saved = rec
		saved.DeletedAt = nil
		return tx.Create(&saved).Error
	})
	if err != nil {
		return PeerRecord{}, fmt.Errorf("store: save peer request: %w", err)
	}
	return saved, nil
}

func peerOwnerExists(tx *gorm.DB, model any, id string) error {
	var count int64
	if err := tx.Model(model).Where("id = ?", id).Count(&count).Error; err != nil {
		return err
	}
	if count != 1 {
		return ErrNotFound
	}
	return nil
}

// GetPeerRecord reads exactly one source-bound action.
func (s *Store) GetPeerRecord(ctx context.Context, source, id string) (PeerRecord, error) {
	var rec PeerRecord
	err := s.db.WithContext(ctx).Where("source_device = ? AND id = ? AND deleted_at IS NULL", source, id).Take(&rec).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return rec, ErrNotFound
	}
	if err != nil {
		return rec, fmt.Errorf("store: get peer request: %w", err)
	}
	return rec, nil
}

// ListPeerRecords lists recent received peer actions in stable time order.
func (s *Store) ListPeerRecords(ctx context.Context, limit int) ([]PeerRecord, error) {
	out := []PeerRecord{}
	err := s.db.WithContext(ctx).Where("deleted_at IS NULL").Order("created_at DESC, source_device DESC, id DESC").Limit(limit).Find(&out).Error
	if err != nil {
		return nil, fmt.Errorf("store: list peer inbox: %w", err)
	}
	return out, nil
}

// PeerTaskMessage represents one received message addressed to a local task.
type PeerTaskMessage struct {
	Cursor         int64     `json:"cursor"`
	ID             string    `json:"id"`
	SourceDevice   string    `json:"source_device"`
	SourceThreadID string    `json:"source_thread_id,omitempty"`
	Text           string    `json:"text"`
	CreatedAt      time.Time `json:"created_at"`
}

// ListPeerTaskMessages pages an incoming task's messages without steering it.
func (s *Store) ListPeerTaskMessages(ctx context.Context, targetThreadID string, after int64, limit int) ([]PeerTaskMessage, error) {
	out := []PeerTaskMessage{}
	err := s.db.WithContext(ctx).Model(&PeerRecord{}).
		Select("rowid AS cursor, id, source_device, source_thread_id, text, created_at").
		Where("op = ? AND target_thread_id = ? AND rowid > ? AND deleted_at IS NULL", PeerMessage, targetThreadID, after).
		Order("rowid ASC").Limit(limit).Find(&out).Error
	if err != nil {
		return nil, fmt.Errorf("store: list peer task messages: %w", err)
	}
	return out, nil
}

// CreatePeerThread links the first local task to its incoming request in the
// same transaction that makes the thread visible.
func (s *Store) CreatePeerThread(ctx context.Context, rec PeerRecord, th *Thread) error {
	now := time.Now().UTC()
	th.CreatedAt, th.UpdatedAt, th.LastActiveAt = now, now, now
	if err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&PeerRecord{}).
			Where("source_device = ? AND id = ? AND op = ? AND project_id = ? AND thread_id = '' AND deleted_at IS NULL",
				rec.SourceDevice, rec.ID, PeerDelegation, th.ProjectID).
			UpdateColumn("thread_id", th.ID)
		if err := peerWrite(res); err != nil {
			return err
		}
		return tx.Create(th).Error
	}); err != nil {
		return fmt.Errorf("store: create peer thread: %w", err)
	}
	if err := s.IndexThread(th.ID); err != nil {
		return err
	}
	return s.bumpProject(th.ProjectID)
}

// CreatePeerTurn binds execution to the original request, storing its initial
// input atomically so restart never sees a resumable turn without that input.
func (s *Store) CreatePeerTurn(rec PeerRecord, t *Turn, msg Message, files []Attachment) error {
	s.initTurn(t)
	msg.ThreadID, msg.TurnID, msg.CreatedAt = t.ThreadID, t.ID, t.StartedAt
	msg.Seq = s.nextSeq(s.msgSeq, t.ThreadID, func() int64 { return s.maxSeq(&Message{}, "seq", t.ThreadID) })
	if err := s.db.Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&PeerRecord{}).
			Where("source_device = ? AND id = ? AND op = ? AND thread_id = ? AND turn_id = '' AND deleted_at IS NULL",
				rec.SourceDevice, rec.ID, PeerDelegation, t.ThreadID).
			UpdateColumn("turn_id", t.ID)
		if err := peerWrite(res); err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&Turn{}).Where("thread_id = ?", t.ThreadID).Limit(1).Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			return ErrPeerConflict
		}
		if err := tx.Create(t).Error; err != nil {
			return err
		}
		if len(files) != 0 {
			for i := range files {
				files[i].TurnID, files[i].CreatedAt = t.ID, t.StartedAt
			}
			if err := tx.Create(&files).Error; err != nil {
				return err
			}
		}
		return tx.Create(&msg).Error
	}); err != nil {
		return fmt.Errorf("store: create peer turn: %w", err)
	}
	return nil
}

func peerWrite(res *gorm.DB) error {
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return ErrPeerConflict
	}
	return nil
}

// A deleted task may have been admitted even if its remote reply never made
// it back. Erase the private payload while retaining the source-bound ID so
// an old confirmed request cannot re-create the task.
func tombstonePeerRecords(tx *gorm.DB, projectID string, threadIDs []string) error {
	q := tx.Model(&PeerRecord{}).Where("deleted_at IS NULL")
	where := tx.Where("thread_id IN ? OR target_thread_id IN ?", threadIDs, threadIDs)
	if projectID != "" {
		where = where.Or("thread_id = '' AND COALESCE(target_thread_id, '') = '' AND op = ? AND project_id = ?", PeerDelegation, projectID)
	}
	return q.Where(where).UpdateColumns(map[string]any{
		"deleted_at":       time.Now().UTC(),
		"title":            "",
		"text":             "",
		"attachments":      nil,
		"source_thread_id": "",
		"turn_id":          "",
	}).Error
}
