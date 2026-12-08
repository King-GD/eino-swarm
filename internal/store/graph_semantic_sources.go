package store

import (
	"context"
	"fmt"
)

// GraphSemanticTimelineReceiptPrefix identifies source-level commits made
// from the chronological protocol. Completed legacy receipts still count.
const GraphSemanticTimelineReceiptPrefix = "graph-semantic-v2:"

type GraphSemanticRound struct {
	TurnID     string
	TurnSeq    int64
	Status     string
	ID         uint
	Seq        int64
	ThroughSeq int64
	Kind       string
	Text       string
	Tail       string
	TextBytes  int
}

const graphSemanticTailRunes = 500

// GraphSemanticRounds pages the terminal part of the original task, through
// the frozen replay turn. A failed or cancelled round provides context about
// what did not complete, without becoming a successful answer.
// When an empty completion follows an earlier manager answer, its sequence
// bounds primary evidence while the answer remains the source receipt anchor.
func (s *Store) GraphSemanticRounds(ctx context.Context, turn *Turn, manager string, after int64, page, excerpt int) ([]GraphSemanticRound, error) {
	return s.graphSemanticRounds(ctx, turn, manager, after, page, excerpt, false)
}

// GraphSemanticBasicRounds skips only rounds whose basic relationships already
// have a completion receipt. Advanced and local replay keep their own receipts.
func (s *Store) GraphSemanticBasicRounds(ctx context.Context, turn *Turn, manager string, after int64, page, excerpt int) ([]GraphSemanticRound, error) {
	return s.graphSemanticRounds(ctx, turn, manager, after, page, excerpt, true)
}

func (s *Store) graphSemanticRounds(ctx context.Context, turn *Turn, manager string, after int64, page, excerpt int, basic bool) ([]GraphSemanticRound, error) {
	var rows []GraphSemanticRound
	err := s.db.WithContext(ctx).Raw(`
		SELECT t.id AS turn_id, t.seq AS turn_seq, t.status, source.id, source.seq, source.kind,
			CASE WHEN source.kind = 'agent_message' THEN MAX(source.seq, COALESCE((
				SELECT MAX(terminal.seq) FROM events terminal
				WHERE terminal.thread_id = t.thread_id AND terminal.turn_id = t.id AND terminal.kind = 'done'
					AND NOT terminal.work_record_payload AND COALESCE(terminal.agent_id, '') IN ('', ?)
			), 0)) ELSE source.seq END AS through_seq,
			substr(source.text, 1, ?) AS text,
			substr(source.text, MAX(?, length(source.text) - ? + 1)) AS tail,
			length(CAST(source.text AS BLOB)) AS text_bytes
		FROM turns t JOIN events source ON source.id = (
			SELECT e.id FROM events e WHERE e.thread_id = t.thread_id AND e.turn_id = t.id
				AND NOT e.work_record_payload AND COALESCE(e.agent_id, '') IN ('', ?)
				AND ((t.status = ? AND (e.kind = 'done' OR (e.kind = 'agent_message' AND e.text <> '')))
					OR (t.status IN (?, ?) AND e.kind = 'error'))
			ORDER BY (e.kind = 'done' AND e.text <> '') DESC, e.kind = 'agent_message' DESC, e.seq DESC LIMIT 1
		)
		WHERE t.thread_id = ? AND t.seq > ? AND t.seq < ? AND NOT t.graph_replay
			AND (NOT ? OR (t.status = ? AND source.text <> ''))
			AND NOT EXISTS (
				SELECT 1 FROM graph_revisions g WHERE
					(? AND g.request_key = ? || source.id || ?) OR
					(NOT ? AND g.request_key IN (? || source.id, ? || source.id))
			)
		ORDER BY t.seq LIMIT ?`, manager, excerpt, excerpt+1, graphSemanticTailRunes, manager, TurnDone, TurnError, TurnCancelled,
		turn.ThreadID, after, turn.Seq, basic, TurnDone,
		basic, graphSemanticStageReceiptPrefix+turn.ThreadID+":", ":"+string(GraphSemanticRelationships),
		basic, GraphSemanticReceiptPrefix+turn.ThreadID+":",
		GraphSemanticTimelineReceiptPrefix+turn.ThreadID+":", page).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("store: read graph semantic rounds: %w", err)
	}
	return rows, nil
}

type GraphSemanticEvent struct {
	ID        uint
	TurnID    string
	Seq       int64
	Kind      string
	Text      string
	Tail      string
	TextBytes int
	ToolCall  string
	Failed    bool
}

// GraphSemanticEvents returns citable primary events from the selected round.
// A tool result needs the unique original call in the matching receipt scope.
// Conversation inputs and tool results have independent windows so a busy
// worker cannot crowd the human's correction out of the model input.
func (s *Store) GraphSemanticEvents(ctx context.Context, owner string, round GraphSemanticRound, excerpt int) ([]GraphSemanticEvent, error) {
	var rows []GraphSemanticEvent
	err := s.db.WithContext(ctx).Raw(`
		WITH humans AS (
			SELECT e.turn_id, e.seq, e.kind, substr(e.text, 1, ?) AS text,
				substr(e.text, MAX(?, length(e.text) - ? + 1)) AS tail, length(CAST(e.text AS BLOB)) AS text_bytes,
				'' AS tool_call, 0 AS failed
			FROM events e WHERE e.thread_id = ? AND e.turn_id = ? AND e.seq <= ?
				AND e.kind IN ('user_message', 'steer', 'ask_user_answer') AND NOT e.work_record_payload AND e.text <> ''
			ORDER BY e.seq DESC LIMIT 3
		), paired AS (
			SELECT r.turn_id, r.seq, r.kind, substr(r.text, 1, ?) AS text,
				substr(r.text, MAX(?, length(r.text) - ? + 1)) AS tail, length(CAST(r.text AS BLOB)) AS text_bytes,
				substr(c.text, 1, 4096) AS tool_call,
				COALESCE(r.err, '') <> '' AS failed
			FROM events r JOIN events c ON c.thread_id = r.thread_id AND c.turn_id = r.turn_id AND c.kind = 'tool_call'
				AND c.tool_call_id = r.tool_call_id
				AND COALESCE(c.agent_id, '') = COALESCE(r.agent_id, '')
				AND COALESCE(c.worker_generation, 0) = COALESCE(r.worker_generation, 0)
				AND COALESCE(c.tool_receipt_scope, '') = COALESCE(r.tool_receipt_scope, '')
			WHERE r.thread_id = ? AND r.turn_id = ? AND r.seq <= ? AND r.kind = 'tool_result'
				AND r.tool_call_id <> '' AND r.text <> '' AND NOT r.work_record_payload AND NOT c.work_record_payload
			GROUP BY r.id HAVING COUNT(*) = 1 AND MIN(c.seq) < r.seq
			ORDER BY r.seq DESC LIMIT 4
		)
		SELECT * FROM humans UNION ALL SELECT * FROM paired ORDER BY seq`, excerpt, excerpt+1, graphSemanticTailRunes, owner, round.TurnID, round.ThroughSeq,
		excerpt, excerpt+1, graphSemanticTailRunes, owner, round.TurnID, round.ThroughSeq).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("store: read graph semantic events: %w", err)
	}
	return rows, nil
}

// GraphSemanticRecent includes earlier completed claims as context even when
// their receipts settled in a previous replay. Earlier text is not evidence
// that a later action finished.
func (s *Store) GraphSemanticRecent(ctx context.Context, owner, manager string, beforeTurn int64, excerpt int) ([]GraphSemanticEvent, error) {
	var rows []GraphSemanticEvent
	err := s.db.WithContext(ctx).Raw(`
		SELECT e.id, e.turn_id, e.seq, e.kind, substr(e.text, 1, ?) AS text, t.status <> ? AS failed
		FROM turns t JOIN events e ON e.id = (
			SELECT term.id FROM events term WHERE term.thread_id = t.thread_id AND term.turn_id = t.id
				AND term.kind IN ('done', 'error', 'agent_message') AND NOT term.work_record_payload
				AND COALESCE(term.agent_id, '') IN ('', ?) AND term.text <> ''
			ORDER BY term.kind <> 'agent_message' DESC, term.seq DESC LIMIT 1
		)
		WHERE t.thread_id = ? AND t.seq < ? AND NOT t.graph_replay AND t.status IN (?, ?, ?)
		ORDER BY t.seq DESC LIMIT 2`, excerpt, TurnDone, manager, owner, beforeTurn, TurnDone, TurnError, TurnCancelled).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("store: read prior graph semantic context: %w", err)
	}
	return rows, nil
}
