package store

import (
	"context"
	"fmt"
	"slices"
)

// ListWorkerBriefingEvents reads worker identities and the manager receipts
// that can change them. An unrelated call that reused a relevant call ID
// still participates in pairing, so a stale result cannot settle the worker.
func (s *Store) ListWorkerBriefingEvents(ctx context.Context, threadID, manager string, through int64) ([]Event, error) {
	const query = `WITH relevant_calls AS MATERIALIZED (
		SELECT DISTINCT COALESCE(turn_id,'') AS turn_id, tool_call_id
		FROM events INDEXED BY idx_evt_thread_kind_seq
		WHERE thread_id=? AND kind='tool_call' AND seq<=? AND tool_call_id<>''
		AND trim(COALESCE(agent_id,''),?) IN ('',?)
		AND trim(CASE WHEN instr(text,'(')>1 THEN substr(text,1,instr(text,'(')-1) ELSE text END,?)
			IN ('spawn_agent','resume_agent','wait_agents','close_agent')
	)
	SELECT e.turn_id, e.seq, e.kind, e.agent_id, e.role, e.worker_generation, e.tool_call_id, e.err,
		CASE WHEN e.kind IN ('tool_call','tool_result') THEN e.text END AS text
	FROM events AS e INDEXED BY idx_evt_thread_kind_seq
	WHERE e.thread_id=? AND e.seq<=? AND (
		e.kind IN ('spawned','finished','cleanup') OR (
			e.kind IN ('tool_call','tool_result') AND trim(COALESCE(e.agent_id,''),?) IN ('',?)
			AND (COALESCE(e.turn_id,''), e.tool_call_id) IN (SELECT turn_id, tool_call_id FROM relevant_calls)
		)
	)
	ORDER BY e.seq`
	var events []Event
	err := s.db.WithContext(ctx).Raw(query,
		threadID, through, replayWhitespace, manager, replayWhitespace,
		threadID, through, replayWhitespace, manager).Scan(&events).Error
	if err != nil {
		return nil, fmt.Errorf("store: read worker briefing evidence: %w", err)
	}
	return events, nil
}

// WorkerBriefingTurnEnds records each requested turn's actual upper sequence,
// including events whose type or body is irrelevant to the worker evidence.
func (s *Store) WorkerBriefingTurnEnds(ctx context.Context, threadID string, through int64, turns []string) (map[string]int64, error) {
	var rows []struct {
		TurnID string
		Seq    int64
	}
	query := s.db.WithContext(ctx).Model(&Event{}).Select("COALESCE(turn_id,'') AS turn_id, MAX(seq) AS seq").
		Where("thread_id = ? AND seq <= ?", threadID, through)
	if slices.Contains(turns, "") {
		query = query.Where("turn_id IN ? OR turn_id IS NULL", turns)
	} else {
		query = query.Where("turn_id IN ?", turns)
	}
	err := query.Group("COALESCE(turn_id,'')").Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("store: read worker briefing turn bounds: %w", err)
	}
	ends := make(map[string]int64, len(rows))
	for _, row := range rows {
		ends[row.TurnID] = row.Seq
	}
	return ends, nil
}
