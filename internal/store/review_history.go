package store

import (
	"context"
	"fmt"
)

// LatestReviewTurn locates the latest successful turn without loading other
// turns' stored answers or prompts.
func (s *Store) LatestReviewTurn(ctx context.Context, threadID string) (Turn, error) {
	var turn Turn
	err := s.db.WithContext(ctx).Where("thread_id = ? AND status = ?", threadID, TurnDone).
		Order("seq desc").Limit(1).Find(&turn).Error
	if err != nil {
		return Turn{}, fmt.Errorf("store: latest review turn: %w", err)
	}
	return turn, nil
}

// ListReviewSourceEvents reads the requested turn's review sources. Spawn
// prompts and cleanup descriptions contribute only their identity. Raw tool
// receipts keep their source and invocation identity for citation and Dream.
func (s *Store) ListReviewSourceEvents(ctx context.Context, threadID, turnID string, through int64, kinds []string) ([]Event, error) {
	const columns = `id, thread_id, turn_id, seq, kind, agent_id, role, err, created_at,
		source_thread_id, source_turn_id, worker_generation, tool_call_id, tool_receipt_scope, work_record_payload,
		CASE WHEN kind IN ('spawned','cleanup') THEN '' ELSE text END AS text`
	var events []Event
	err := s.db.WithContext(ctx).Model(&Event{}).Select(columns).
		Where("thread_id = ? AND turn_id = ? AND kind IN ? AND seq <= ?", threadID, turnID, kinds, through).
		Order("seq asc").Find(&events).Error
	if err != nil {
		return nil, fmt.Errorf("store: read memory review sources: %w", err)
	}
	return events, nil
}

// ReviewTurnWithinDreamLimit preserves the verification admission cap across
// the complete turn, including rows that cannot supply review text.
func (s *Store) ReviewTurnWithinDreamLimit(ctx context.Context, threadID, turnID string, through int64) (bool, error) {
	const query = `SELECT COUNT(*) FROM (SELECT seq FROM events INDEXED BY idx_evt_thread_turn_seq
		WHERE thread_id=? AND turn_id=? AND seq<=? LIMIT ?)`
	var count int64
	if err := s.db.WithContext(ctx).Raw(query, threadID, turnID, through, DreamToolEventLimit+1).Scan(&count).Error; err != nil {
		return false, fmt.Errorf("store: count events for memory verification: %w", err)
	}
	return count <= DreamToolEventLimit, nil
}

// MemoryAccess distinguishes a catalog already bound to an active task from
// the current write destination. A move never redirects a skill read. Both
// catalogs must still allow memory, and the original source must exist.
type MemoryAccess struct {
	Read  bool
	Write bool
}

// TurnMemoryAccess checks both capabilities without loading message bodies.
// An empty project ID denotes the shared catalog. A missing row leaves
// both capabilities disabled. The global and topic switches are checked in the engine.
func (s *Store) TurnMemoryAccess(ctx context.Context, threadID, turnID, projectID string) (MemoryAccess, error) {
	var a MemoryAccess
	err := s.db.WithContext(ctx).Raw(`SELECT 1 AS read, h.project_id=? AS write
 FROM turns t JOIN threads h ON h.id=t.thread_id
 WHERE t.id=? AND h.id=?
 AND (?='' OR EXISTS (SELECT 1 FROM projects p WHERE p.id=? AND p.memory_enabled=1))
 AND (h.project_id=? OR h.project_id='' OR EXISTS (
   SELECT 1 FROM projects p WHERE p.id=h.project_id AND p.memory_enabled=1))`,
		projectID, turnID, threadID, projectID, projectID, projectID).Scan(&a).Error
	return a, err
}
