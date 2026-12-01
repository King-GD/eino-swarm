package store

import (
	"context"
	"fmt"
)

// GraphReplayTurns is the frozen prefix of completed source turns. Replay
// turns are excluded even when their status and text resemble a normal answer.
func (s *Store) GraphReplayTurns(ctx context.Context, turn *Turn) ([]Turn, error) {
	var rows []Turn
	err := s.db.WithContext(ctx).Select("id", "seq").Where(
		"thread_id = ? AND seq < ? AND status = ? AND NOT graph_replay",
		turn.ThreadID, turn.Seq, TurnDone).Order("seq").Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("store: read graph replay turns: %w", err)
	}
	return rows, nil
}

type GraphReplayReceipt struct {
	ID       uint
	TurnID   string
	TurnSeq  int64
	Seq      int64
	CallText string
	Text     string
}

const (
	graphLocalReceiptPrefix     = "graph-local:"
	graphLocalJoinReceiptPrefix = "graph-local-join:"
	GraphSemanticReceiptPrefix  = "graph-semantic:"
)

func (r GraphReplayReceipt) Key(threadID string) string {
	return fmt.Sprintf("%s%s:%d", graphLocalReceiptPrefix, threadID, r.ID)
}

// JoinKey is the connectivity receipt for one source result. The pair receipt
// stays unchanged so an older direct write still replays; this key is what
// hides the source once ancestors and the task link are stored.
func (r GraphReplayReceipt) JoinKey(threadID string) string {
	return fmt.Sprintf("%s%s:%d", graphLocalJoinReceiptPrefix, threadID, r.ID)
}

// GraphReplayAnchor reuses the destination of the first committed task join.
// A partially written pair can introduce a subject that sorts before that
// destination. Only a committed join establishes the anchor for future runs.
func (s *Store) GraphReplayAnchor(ctx context.Context, threadID, relation string) (string, error) {
	prefix := graphLocalJoinReceiptPrefix + threadID + ":"
	var anchor string
	err := s.db.WithContext(ctx).Raw(`
		SELECT json_extract(link.value, '$.to')
		FROM graph_revisions g, json_each(g.payload, '$.links') link
		WHERE g.owner_id = ? AND substr(g.request_key, 1, length(?)) = ?
		  AND json_extract(link.value, '$.rel') = ?
		ORDER BY g.revision LIMIT 1`, threadID, prefix, prefix, relation).Scan(&anchor).Error
	if err != nil {
		return "", fmt.Errorf("store: read graph replay anchor: %w", err)
	}
	if anchor != "" {
		return anchor, nil
	}
	return s.EarliestGraphSubjectID(ctx, threadID)
}

// GraphReplayReceipts only reads paired results from supported tools. Pairing
// uses the durable receipt scope as well as the original agent and generation.
// A provider that reused a call ID within the same scope is ambiguous. A
// source stays eligible until its connectivity receipt is stored, so a pair
// written by an older replay can still gain its directory ancestors and task link.
func (s *Store) GraphReplayReceipts(ctx context.Context, turn *Turn, after GraphReplayReceipt, names []string, limit int) ([]GraphReplayReceipt, error) {
	var rows []GraphReplayReceipt
	err := s.db.WithContext(ctx).Raw(`
		SELECT r.id, r.turn_id, t.seq AS turn_seq, r.seq, c.text AS call_text, r.text
		FROM turns t
		JOIN events r ON r.thread_id = t.thread_id AND r.turn_id = t.id AND r.kind = 'tool_result'
		JOIN events c ON c.thread_id = r.thread_id AND c.turn_id = r.turn_id
			AND c.kind = 'tool_call' AND c.tool_call_id = r.tool_call_id
			AND COALESCE(c.agent_id, '') = COALESCE(r.agent_id, '')
			AND COALESCE(c.worker_generation, 0) = COALESCE(r.worker_generation, 0)
			AND COALESCE(c.tool_receipt_scope, '') = COALESCE(r.tool_receipt_scope, '')
		WHERE t.thread_id = ? AND t.seq < ? AND t.status = ? AND NOT t.graph_replay
			AND (t.seq, r.seq) > (?, ?)
			AND r.tool_call_id <> '' AND COALESCE(r.err, '') = ''
			AND NOT r.work_record_payload AND NOT c.work_record_payload
			AND NOT EXISTS (SELECT 1 FROM graph_revisions g WHERE g.request_key = ? || r.id)
		GROUP BY r.id
		HAVING COUNT(*) = 1 AND c.seq < r.seq
			AND substr(c.text, 1, instr(c.text, '(')-1) IN ?
		ORDER BY t.seq, r.seq LIMIT ?`, turn.ThreadID, turn.Seq, TurnDone, after.TurnSeq, after.Seq,
		graphLocalJoinReceiptPrefix+turn.ThreadID+":", names, limit).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("store: read graph replay receipts: %w", err)
	}
	return rows, nil
}

// GraphReplayAnswer retrieves the original completion or the last saved
// manager answer for older turns, with a stable event citation and text cap.
func (s *Store) GraphReplayAnswer(ctx context.Context, threadID, turnID, managerID string, limit int) (Event, error) {
	var row Event
	err := s.db.WithContext(ctx).Raw(`
		SELECT id, seq, substr(text, 1, ?) AS text FROM (
			SELECT id, seq, text FROM events
			WHERE thread_id = ? AND turn_id = ? AND kind IN ('done', 'agent_message')
				AND COALESCE(agent_id, '') IN ('', ?) AND text <> '' AND NOT work_record_payload
			ORDER BY kind = 'done' DESC, seq DESC LIMIT 1
		) source
		WHERE NOT EXISTS (SELECT 1 FROM graph_revisions g WHERE g.request_key = ? || source.id)`,
		limit, threadID, turnID, managerID, GraphSemanticReceiptPrefix+threadID+":").Scan(&row).Error
	if err != nil {
		return Event{}, fmt.Errorf("store: read graph replay answer: %w", err)
	}
	return row, nil
}
