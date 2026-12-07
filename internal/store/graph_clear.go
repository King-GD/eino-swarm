package store

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// ClearGraph deletes one owner's subjects, links, to-dos and old batches, then
// records a newer revision so a client that already has the previous picture
// refetches the empty one. An owner that has never had a graph is left
// untouched. A later clear still advances the revision.
func (s *Store) ClearGraph(ctx context.Context, caller GraphCaller) error {
	return s.clearGraphForCaller(ctx, caller, "")
}

// ClearGraphForReplay records the local replay's clear in the same
// transaction. Recovery of that turn can continue after its last write.
func (s *Store) ClearGraphForReplay(ctx context.Context, caller GraphCaller) error {
	return s.clearGraphForCaller(ctx, caller, "graph-local-clear:"+caller.TurnID)
}

func (s *Store) clearGraphForCaller(ctx context.Context, caller GraphCaller, receiptKey string) error {
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := graphOwnerCheck(tx, caller); err != nil {
			return err
		}
		return clearGraph(tx, caller.ThreadID, receiptKey)
	})
	if err != nil {
		return fmt.Errorf("store: clear graph: %w", err)
	}
	return nil
}

func clearGraph(tx *gorm.DB, ownerID, receiptKey string) error {
	var receipt *string
	if receiptKey != "" {
		var applied int64
		if err := tx.Model(&GraphRevision{}).Where("owner_id = ? AND request_key = ?", ownerID, receiptKey).Count(&applied).Error; err != nil || applied > 0 {
			return err
		}
		receipt = &receiptKey
	}
	if err := tx.Model(&Turn{}).Where("thread_id = ? AND graph_local_pending = 1", ownerID).
		UpdateColumn("graph_local_pending", false).Error; err != nil {
		return err
	}
	var subjects, todos int64
	if err := tx.Model(&GraphSubject{}).Where("owner_id = ?", ownerID).Count(&subjects).Error; err != nil {
		return err
	}
	if err := tx.Model(&GraphTodo{}).Where("owner_id = ?", ownerID).Count(&todos).Error; err != nil {
		return err
	}
	rev, err := graphRevision(tx, ownerID)
	if err != nil {
		return err
	}
	if subjects == 0 && todos == 0 && rev == 0 && receipt == nil {
		return nil
	}
	for _, table := range []any{&GraphLink{}, &GraphTodo{}, &GraphSubjectKey{}, &GraphSubject{}, &GraphRevision{}} {
		if err := tx.Where("owner_id = ?", ownerID).Delete(table).Error; err != nil {
			return err
		}
	}
	return tx.Create(&GraphRevision{
		OwnerID: ownerID, Revision: rev + 1, RequestKey: receipt, Payload: "{}", ThreadID: ownerID, CreatedAt: time.Now().UTC(),
	}).Error
}
