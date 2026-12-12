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
	var rows []GraphReplayReceipt
	err := s.db.WithContext(ctx).Raw(`
		WITH receipt_pairs AS (
			SELECT MAX(CASE WHEN kind = 'tool_call' THEN id END) AS call_id,
				MAX(CASE WHEN kind = 'tool_result' THEN id END) AS result_id
			FROM events
			WHERE thread_id = ? AND turn_id = ? AND kind IN ('tool_call','tool_result')
				AND seq < ? AND tool_call_id <> '' AND NOT work_record_payload
			GROUP BY tool_call_id, COALESCE(agent_id,''), COALESCE(worker_generation,0), COALESCE(tool_receipt_scope,'')
			HAVING COUNT(*) = 2
		)
		SELECT r.id, r.turn_id, t.seq AS turn_seq, r.seq, c.text AS call_text, r.text
		FROM turns t CROSS JOIN receipt_pairs pair
		CROSS JOIN events r ON r.id = pair.result_id
		CROSS JOIN events c ON c.id = pair.call_id
		WHERE t.id = ? AND t.thread_id = ? AND t.seq = ? AND t.graph_local_pending = 1
			AND t.status = ? AND NOT t.graph_replay AND (t.seq, r.seq) > (?, ?)
			AND c.seq < r.seq AND COALESCE(r.err,'') = ''
			AND substr(c.text, 1, instr(c.text, '(')-1) IN ?
			AND NOT EXISTS (SELECT 1 FROM graph_revisions g WHERE g.request_key = ? || r.id)
		ORDER BY r.seq LIMIT ?`,
		source.ThreadID, source.TurnID, source.TerminalSeq, source.TurnID, source.ThreadID,
		source.TurnSeq, TurnDone, after.TurnSeq, after.Seq, names, graphLocalJoinReceiptPrefix+source.ThreadID+":", limit).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("store: read graph replay receipts: %w", err)
	}
	return rows, nil
}

func (s *Store) FinishGraphLocalProjection(ctx context.Context, source GraphLocalSource) error {
	return s.db.WithContext(ctx).Model(&Turn{}).
		Where("id = ? AND thread_id = ? AND seq = ? AND status = ? AND graph_local_pending = 1",
			source.TurnID, source.ThreadID, source.TurnSeq, TurnDone).
		UpdateColumn("graph_local_pending", false).Error
}
