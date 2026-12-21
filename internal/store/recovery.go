package store

import (
	"context"
	"fmt"

	"gorm.io/gorm"
)

// LatestEventOfKind walks the thread/kind/seq index newest first. An optional
// validator skips corrupt/unsupported checkpoints in the same query; normally
// only one body is read. Validation belongs to the owner of the event schema.
func (s *Store) LatestEventOfKind(ctx context.Context, threadID, kind string, valid ...func(*Event) bool) (*Event, error) {
	query := s.db.WithContext(ctx).Model(&Event{}).Where("thread_id = ? AND kind = ?", threadID, kind)
	var validator func(*Event) bool
	if len(valid) > 0 {
		validator = valid[0]
	}
	return s.latestEventOfKind(query, validator)
}

// LatestEventOfKindThrough uses the same newest-first validation as
// LatestEventOfKind within the caller's captured sequence boundary.
func (s *Store) LatestEventOfKindThrough(ctx context.Context, threadID, kind string, through int64, valid func(*Event) bool) (*Event, error) {
	query := s.db.WithContext(ctx).Model(&Event{}).Where("thread_id = ? AND kind = ? AND seq <= ?", threadID, kind, through)
	return s.latestEventOfKind(query, valid)
}

func (s *Store) latestEventOfKind(query *gorm.DB, valid func(*Event) bool) (*Event, error) {
	rows, err := query.Order("seq desc").Rows()
	if rows != nil {
		defer func() { _ = rows.Close() }()
	}
	if err != nil {
		return nil, fmt.Errorf("store: latest event kind: %w", err)
	}
	for rows.Next() {
		var event Event
		if err := s.db.ScanRows(rows, &event); err != nil {
			return nil, fmt.Errorf("store: decode latest event kind: %w", err)
		}
		if valid == nil || valid(&event) {
			return &event, nil
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: read latest event kind: %w", err)
	}
	return nil, nil
}

// KindMCPExecutionBlocked records an adapter failure which requires human retry.
const KindMCPExecutionBlocked = "mcp_execution_blocked"

// KindPlanImplemented identifies the execution turn for a human-approved plan.
const KindPlanImplemented = "plan_implemented"

// ScheduleAnswerAgentID identifies the read-only verifier in the event log.
const ScheduleAnswerAgentID = "schedule-answer-policy"

// ListRecoveryEvents reads lifecycle evidence once. Tool/output bodies older
// than the accepted checkpoint and token deltas are not recovery inputs.
func (s *Store) ListRecoveryEvents(ctx context.Context, threadID string, checkpointSeq int64, pendingCallIDs ...string) ([]Event, error) {
	lifecycle := []string{KindImageGeneration, KindMCPExecutionBlocked, KindPlanImplemented, KindFailureContinued, "spawned", "finished", "cleanup", "workers_retained", "error", "done", "user_message", "goal_resumed", "user_stop_requested", "generation_started", "generation_completed", "generation_interrupted", "generation_recovered", "steer", "steer_retracted", "steer_consumed", "steer_revised", "steer_preempted", "goal_continued", "schedule_fired", "model_retry", "max_iterations", "max_iterations_continued", "workers_collection_resumed", "workers_collection_declined"}
	content := []string{"tool_call", "tool_result", "agent_message"}
	var events []Event
	condition := "kind IN ? OR (seq > ? AND kind IN ?)"
	args := []any{lifecycle, checkpointSeq, content}
	// A refused answer can be deferred just before the pause checkpoint.
	// Keep its receipts in the shared snapshot without loading origin waits
	// or backoff histories for unrelated turns.
	deferred := s.db.Model(&PendingScheduleAnswer{}).Select("turn_id").Where("thread_id = ? AND state = ?", threadID, "deferred")
	condition += " OR (kind = ? AND agent_id = ? AND turn_id IN (?))"
	args = append(args, "model_backoff", ScheduleAnswerAgentID, deferred)
	if len(pendingCallIDs) > 0 {
		condition += " OR (kind IN ? AND tool_call_id IN ?)"
		args = append(args, []string{"tool_call", "tool_result"}, pendingCallIDs)
	}
	args = append([]any{threadID}, args...)
	err := s.db.WithContext(ctx).Where("thread_id = ? AND ("+condition+")", args...).Order("seq asc").Find(&events).Error
	if err != nil {
		return nil, fmt.Errorf("store: list recovery events: %w", err)
	}
	return events, nil
}
