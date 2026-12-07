package store

import (
	"context"
	"fmt"

	"gorm.io/gorm"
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

// JoinKey marks a source result complete. A URL pair keeps its direct receipt.
// A file and its optional task link commit together under this completion key.
func (r GraphReplayReceipt) JoinKey(threadID string) string {
	return fmt.Sprintf("%s%s:%d", graphLocalJoinReceiptPrefix, threadID, r.ID)
}

// GraphReplayAnchor reuses the first still-visible anchor in a completion
// receipt. The first file can establish it on its own. A later partial URL
// pair must not choose a different anchor just because it sorts earlier.
func (s *Store) GraphReplayAnchor(ctx context.Context, threadID, relation string) (string, error) {
	prefix := graphLocalJoinReceiptPrefix + threadID + ":"
	var anchor string
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		curation, err := curateGraph(tx, threadID)
		if err != nil {
			return err
		}
		var destinations []string
		if err := tx.Raw(`
			WITH anchors AS (
				SELECT g.owner_id, g.revision, COALESCE((
					SELECT json_extract(link.value, '$.to') FROM json_each(g.payload, '$.links') link
					WHERE json_extract(link.value, '$.rel') = ? LIMIT 1
				), CASE WHEN COALESCE(json_array_length(g.payload, '$.links'), 0) = 0
					AND json_array_length(g.payload, '$.subjects') = 1
					AND json_extract(g.payload, '$.subjects[0].kind') = 'file'
					AND json_extract(g.payload, '$.subjects[0].ref') = 'file'
					THEN json_extract(g.payload, '$.subjects[0].id') END) AS subject_id
				FROM graph_revisions g
				WHERE g.owner_id = ? AND substr(g.request_key, 1, length(?)) = ?
			)
			SELECT a.subject_id FROM anchors a JOIN graph_subjects s ON s.id = a.subject_id AND s.owner_id = a.owner_id
			ORDER BY a.revision`, relation, threadID, prefix, prefix).Scan(&destinations).Error; err != nil {
			return err
		}
		for _, candidate := range destinations {
			id := curation.canonicalID(candidate)
			if id != "" && !curation.excluded[id] {
				anchor = id
				return nil
			}
		}
		anchor, err = earliestGraphSubjectID(tx, threadID, curation)
		return err
	})
	if err != nil {
		return "", fmt.Errorf("store: read graph replay anchor: %w", err)
	}
	return anchor, nil
}

// GraphReplayReceipts only reads paired results from supported tools. Pairing
// uses the durable receipt scope as well as the original agent and generation.
// A provider that reused a call ID within the same scope is ambiguous. A
// source stays eligible until its completion receipt is stored, including
// older results that have only a direct pair receipt.
func (s *Store) GraphReplayReceipts(ctx context.Context, turn *Turn, after GraphReplayReceipt, names []string, limit int) ([]GraphReplayReceipt, error) {
	return s.graphReplayReceipts(ctx, turn.ThreadID, `t.seq < ?`, []any{turn.Seq}, after, names, limit)
}

const graphPairedReceiptCall = `c.thread_id = r.thread_id AND c.turn_id = r.turn_id
			AND c.kind = 'tool_call' AND c.tool_call_id = r.tool_call_id
			AND COALESCE(c.agent_id, '') = COALESCE(r.agent_id, '')
			AND COALESCE(c.worker_generation, 0) = COALESCE(r.worker_generation, 0)
			AND COALESCE(c.tool_receipt_scope, '') = COALESCE(r.tool_receipt_scope, '')`

func (s *Store) graphReplayReceipts(ctx context.Context, owner, sourceFilter string, sourceArgs []any, after GraphReplayReceipt, names []string, limit int) ([]GraphReplayReceipt, error) {
	var rows []GraphReplayReceipt
	args := append([]any{owner, TurnDone}, sourceArgs...)
	args = append(args, after.TurnSeq, after.Seq, graphLocalJoinReceiptPrefix+owner+":", names, limit)
	err := s.db.WithContext(ctx).Raw(`
		SELECT r.id, r.turn_id, t.seq AS turn_seq, r.seq, c.text AS call_text, r.text
		FROM turns t
		JOIN events r ON r.thread_id = t.thread_id AND r.turn_id = t.id AND r.kind = 'tool_result'
		JOIN events c ON `+graphPairedReceiptCall+`
		WHERE t.thread_id = ? AND t.status = ? AND NOT t.graph_replay AND (`+sourceFilter+`)
			AND (t.seq, r.seq) > (?, ?)
			AND r.tool_call_id <> '' AND COALESCE(r.err, '') = ''
			AND NOT r.work_record_payload AND NOT c.work_record_payload
			AND NOT EXISTS (SELECT 1 FROM graph_revisions g WHERE g.request_key = ? || r.id)
		GROUP BY r.id
		HAVING COUNT(*) = 1 AND c.seq < r.seq
			AND substr(c.text, 1, instr(c.text, '(')-1) IN ?
		ORDER BY t.seq, r.seq LIMIT ?`, args...).Scan(&rows).Error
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
