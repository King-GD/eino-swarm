package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"gorm.io/gorm"
)

// SessionMemorySnapshot identifies the last event visible to one history read.
type SessionMemorySnapshot struct {
	EventID    uint  `gorm:"column:id"`
	ThroughSeq int64 `gorm:"column:seq"`
}

// ReadSessionMemorySnapshot runs reads on one snapshot. The callback must use
// its transaction-bound Store and return before performing external work.
func (s *Store) ReadSessionMemorySnapshot(ctx context.Context, threadID string, read func(*Store, *Thread, SessionMemorySnapshot) error) error {
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		thread, err := getThread(tx, threadID)
		if err != nil {
			return err
		}
		var snapshot SessionMemorySnapshot
		if err := tx.Model(&Event{}).Select("id", "seq").Where("thread_id = ?", threadID).
			Order("seq DESC").Limit(1).Find(&snapshot).Error; err != nil {
			return fmt.Errorf("store: read briefing event boundary: %w", err)
		}
		return read(&Store{db: tx, inMemory: s.inMemory}, thread, snapshot)
	}, &sql.TxOptions{ReadOnly: true})
	if errors.Is(err, sql.ErrTxDone) && ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

// ScanSessionMemoryEvents visits only briefing-relevant events, newest first.
// Old checkpoint bodies and tracing payloads are excluded in SQL.
func (s *Store) ScanSessionMemoryEvents(threadID string, after, through int64, visit func(Event)) error {
	const pageSize = 128
	kinds := []string{"user_message", "steer", "goal_continued", "agent_message", "tool_call", "tool_result", "builtin_tool", "reasoning", "spawned", "finished", "cleanup", "done"}
	for through > after {
		rows, err := s.db.Model(&Event{}).
			Select(`seq, kind, COALESCE(turn_id, ''), COALESCE(agent_id, ''), COALESCE(role, ''), COALESCE(text, ''), COALESCE(err, ''), COALESCE(work_record_payload, 0)`).
			Where("thread_id = ? AND seq > ? AND seq <= ? AND kind IN ?", threadID, after, through, kinds).
			Order("seq DESC").Limit(pageSize).Rows()
		if err != nil {
			return fmt.Errorf("store: read briefing page: %w", err)
		}
		count := 0
		for rows.Next() {
			var event Event
			if err := rows.Scan(&event.Seq, &event.Kind, &event.TurnID, &event.AgentID, &event.Role, &event.Text, &event.Err, &event.WorkRecordPayload); err != nil {
				_ = rows.Close()
				return fmt.Errorf("store: decode briefing row: %w", err)
			}
			visit(event)
			through = event.Seq - 1
			count++
		}
		_ = rows.Close()
		if err := rows.Err(); err != nil {
			return fmt.Errorf("store: scan briefing page: %w", err)
		}
		if count < pageSize {
			break
		}
	}
	return nil
}

// ListSessionGatewayEvents reads a bounded window across briefing cursors.
// A delegated answer can straddle an earlier refresh. Limit the indexed read
// before inspecting JSON, including when a thread has no delegated answers.
func (s *Store) ListSessionGatewayEvents(ctx context.Context, threadID string, through int64) ([]Event, error) {
	const query = `WITH recent AS (
        SELECT seq, kind, turn_id, agent_id, CASE WHEN COALESCE(err,'')='' AND work_record_payload=0
            AND length(CAST(text AS BLOB))<=? THEN text END AS body
        FROM events INDEXED BY idx_evt_thread_kind_seq
        WHERE thread_id=? AND kind='builtin_tool' AND seq<=?
        ORDER BY seq DESC LIMIT 1024
    )
    SELECT seq, kind, turn_id, agent_id,
        json_remove(body,'$.arguments','$.result','$.message','$.description','$.error_message') AS text
    FROM recent WHERE CASE WHEN json_valid(body) THEN
        json_extract(body,'$.type')='aigateway.tool' AND (
            json_extract(body,'$.status')='started' OR
            (json_extract(body,'$.agent')=1 AND (json_extract(body,'$.status') IN ('completed','failed','cancelled')
            OR json_extract(body,'$.schema')='agent_output.v2'))
        ) END ORDER BY seq`
	var events []Event
	// A 16 KiB public frame can expand sixfold when re-encoded by Go.
	if err := s.db.WithContext(ctx).Raw(query, 96<<10, threadID, through).Scan(&events).Error; err != nil {
		return nil, fmt.Errorf("store: read hosted briefing results: %w", err)
	}
	return events, nil
}

// SessionMemoryEndsWithTool checks the latest conversation boundary when no
// newly scanned event established it.
func (s *Store) SessionMemoryEndsWithTool(threadID string, through int64) (bool, error) {
	var row Event
	if err := s.db.Model(&Event{}).Select("kind").Where("thread_id = ? AND seq <= ? AND kind IN ?",
		threadID, through, []string{"user_message", "tool_call", "builtin_tool", "agent_message", "done"}).Order("seq DESC").Limit(1).Find(&row).Error; err != nil {
		return false, fmt.Errorf("store: read briefing tool boundary: %w", err)
	}
	return row.Kind == "tool_call" || row.Kind == "builtin_tool", nil
}

// SessionMemoryToolCalls counts older unbriefed calls without reading their bodies.
func (s *Store) SessionMemoryToolCalls(threadID string, after, through int64) (int64, error) {
	var count int64
	if err := s.db.Model(&Event{}).Where("thread_id = ? AND kind = ? AND seq > ? AND seq <= ?",
		threadID, "tool_call", after, through).Count(&count).Error; err != nil {
		return 0, fmt.Errorf("store: count briefing tool calls: %w", err)
	}
	return count, nil
}

// SaveSessionMemory patches the briefing or its attempt cursor only if the
// captured source and briefing are still current. Later appends are permitted;
// a rewind or replacement of the previous briefing invalidates this result.
func (s *Store) SaveSessionMemory(thread *Thread, snapshot SessionMemorySnapshot, fields map[string]any) (bool, error) {
	result := s.db.Model(&Thread{}).Where("id = ? AND COALESCE(session_memory, '') = ? AND COALESCE(session_memory_through_seq, 0) = ? AND session_memory_attempt_seq = ?",
		thread.ID, thread.SessionMemory, thread.SessionMemoryThroughSeq, thread.SessionMemoryAttemptSeq).
		Where(`(? = 0 OR EXISTS (SELECT 1 FROM events WHERE id = ? AND thread_id = ? AND seq = ?)) AND
			NOT EXISTS (SELECT 1 FROM events WHERE thread_id = ? AND kind = ? AND seq > ?)`,
			snapshot.EventID, snapshot.EventID, thread.ID, snapshot.ThroughSeq, thread.ID, KindRewound, snapshot.ThroughSeq).
		Updates(fields)
	if result.Error != nil {
		return false, fmt.Errorf("store: save current briefing: %w", result.Error)
	}
	return result.RowsAffected == 1, nil
}
