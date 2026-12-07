package store

import (
	"context"
	"errors"
	"fmt"
)

var ErrGraphLocalProjectionClosed = errors.New("the automatic graph projection is no longer pending")

// GraphLocalSource binds an automatic projection to the durable completion
// boundary of one admitted turn. A returning worker can still emit events
// after that boundary; those aren't part of the finished manager round.
type GraphLocalSource struct {
	ThreadID    string
	TurnID      string
	TurnSeq     int64
	TerminalSeq int64
}

// NextGraphLocalSource only scans the indexed pending set. Pre-upgrade rows
// and turns that ended without a durable completion are never selected.
func (s *Store) NextGraphLocalSource(ctx context.Context, after GraphLocalSource, manager string) (GraphLocalSource, error) {
	var source GraphLocalSource
	err := s.db.WithContext(ctx).Raw(`
		SELECT t.id AS turn_id, t.thread_id, t.seq AS turn_seq, terminal.seq AS terminal_seq
		FROM turns t JOIN threads th ON th.id = t.thread_id
		JOIN events terminal ON terminal.id = (
			SELECT e.id FROM events e WHERE e.thread_id = t.thread_id AND e.turn_id = t.id
				AND e.kind = 'done' AND NOT e.work_record_payload AND e.agent_id = ?
			ORDER BY e.seq DESC LIMIT 1
		)
		WHERE t.graph_local_pending = 1 AND t.status = 'done' AND t.work_ledger
			AND NOT t.work_ledger_read_only AND NOT t.graph_replay AND NOT th.plan_mode
			AND (t.thread_id, t.seq) > (?, ?)
		ORDER BY t.thread_id, t.seq LIMIT 1`, manager, after.ThreadID, after.TurnSeq).Scan(&source).Error
	if err != nil {
		return GraphLocalSource{}, fmt.Errorf("store: read pending local graph source: %w", err)
	}
	return source, nil
}

// GraphLocalReceipts only reads results inside the exact completion boundary.
// An ambiguous pair, including a second result, cannot establish observation.
func (s *Store) GraphLocalReceipts(ctx context.Context, source GraphLocalSource, after GraphReplayReceipt, names []string, limit int) ([]GraphReplayReceipt, error) {
	return s.graphReplayReceipts(ctx, source.ThreadID, `t.id = ? AND t.seq = ? AND t.graph_local_pending = 1 AND r.seq < ? AND c.seq < ?
		AND NOT EXISTS (
			SELECT 1 FROM events peer WHERE peer.thread_id = r.thread_id AND peer.turn_id = r.turn_id
				AND peer.kind = 'tool_result' AND peer.tool_call_id = r.tool_call_id AND peer.id <> r.id AND peer.seq < ?
				AND COALESCE(peer.agent_id, '') = COALESCE(r.agent_id, '')
				AND COALESCE(peer.worker_generation, 0) = COALESCE(r.worker_generation, 0)
				AND COALESCE(peer.tool_receipt_scope, '') = COALESCE(r.tool_receipt_scope, '')
				AND NOT peer.work_record_payload
	)`, []any{source.TurnID, source.TurnSeq, source.TerminalSeq, source.TerminalSeq, source.TerminalSeq}, after, names, limit)
}

func (s *Store) FinishGraphLocalProjection(ctx context.Context, source GraphLocalSource) error {
	return s.db.WithContext(ctx).Model(&Turn{}).
		Where("id = ? AND thread_id = ? AND seq = ? AND status = ? AND graph_local_pending = 1",
			source.TurnID, source.ThreadID, source.TurnSeq, TurnDone).
		UpdateColumn("graph_local_pending", false).Error
}
