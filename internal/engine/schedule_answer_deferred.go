package engine

import (
	"context"
	"encoding/json"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/adk"
)

type scheduleAnswerFailureReason struct {
	Code       string `json:"code"`
	Detail     string `json:"detail,omitempty"`
	HTTPStatus int    `json:"http_status,omitempty"`
}

func scheduleAnswerBackoffFailure(code, detail string) *scheduleAnswerFailureReason {
	switch code {
	case "classification_unavailable":
		return &scheduleAnswerFailureReason{Code: code}
	case "classification_invalid":
		switch detail {
		case "missing_message", "json", "trailing", "claim_list", "claim_meaning", "claim_shape",
			"unspecified_scope_quote", "scope_quote", "schedule_id", "quote_not_in_candidate", "next_run_at", "decision_response", "scheduled_result":
			return &scheduleAnswerFailureReason{Code: code, Detail: detail}
		default:
			return &scheduleAnswerFailureReason{Code: code}
		}
	default:
		return nil
	}
}

// Upgrade only a contiguous durable suffix for this candidate. Generic origin
// waits or missing attempts cannot establish either consecutive failure budget.
func (e *Engine) restoreScheduleAnswerFailureBudget(turn *store.Turn, row *store.PendingScheduleAnswer) *scheduleAnswerError {
	if row.State != "pending" || row.Attempts == 0 {
		return nil
	}
	if scheduleAnswerDeferralDetail(row) == "" && (row.ClassificationFailures != 0 || row.ClassificationInvalids != 0) {
		return nil
	}
	failures, invalids := row.ClassificationFailures, row.ClassificationInvalids
	recoverCounts := failures == 0 && invalids == 0
	var lastFailure *scheduleAnswerFailureReason
	events, err := e.store.ListTurnEvents(turn.ID)
	if err != nil {
		return &scheduleAnswerError{Code: "answer_storage_failed", Cause: err}
	}
	expected, lastCode := row.Attempts, ""
	for i := len(events) - 1; i >= 0; i-- {
		ev := events[i]
		if ev.Kind != KindModelBackoff || ev.AgentID != scheduleAnswerAgentID {
			continue
		}
		var body struct {
			CandidateID string `json:"candidate_id"`
			Attempt     int    `json:"attempt"`
			scheduleAnswerFailureReason
		}
		if json.Unmarshal([]byte(ev.Text), &body) != nil || body.CandidateID != row.ID {
			continue
		}
		reason := scheduleAnswerBackoffFailure(body.Code, body.Detail)
		if body.Attempt != expected || reason == nil || (lastCode != "" && body.Code != lastCode) {
			break
		}
		if lastFailure == nil {
			lastFailure = reason
		}
		if !recoverCounts {
			break
		}
		lastCode = body.Code
		if body.Code == "classification_unavailable" {
			failures++
		} else {
			invalids++
		}
		expected--
	}
	restored := *row
	restored.ClassificationFailures, restored.ClassificationInvalids = failures, invalids
	detail := scheduleAnswerDeferralDetail(&restored)
	if failures == 0 && invalids == 0 && detail == "" {
		return nil
	}
	deferred := detail != ""
	if err := e.store.RestoreScheduleAnswerRecovery(row.ID, row.Attempts, failures, invalids, row.RetryAt, deferred); err != nil {
		return &scheduleAnswerError{Code: "answer_storage_failed", Cause: err}
	}
	row.ClassificationFailures, row.ClassificationInvalids = failures, invalids
	if deferred {
		row.State = "deferred"
		e.recordScheduleAnswerBackoff(turn, row, "classification_deferred", detail, 0, lastFailure)
	}
	return nil
}

func scheduleAnswerDeferralDetail(row *store.PendingScheduleAnswer) string {
	switch {
	case row.ClassificationFailures >= config.DefaultScheduleAnswerFailures:
		return "unavailable"
	case row.ClassificationInvalids >= config.DefaultScheduleAnswerInvalids:
		return "invalid"
	case row.Attempts >= config.DefaultScheduleAnswerAttempts:
		return "attempts"
	default:
		return ""
	}
}

func (e *Engine) recordScheduleAnswerBackoff(turn *store.Turn, row *store.PendingScheduleAnswer, code, detail string, waitMS int64, lastFailure *scheduleAnswerFailureReason) {
	body := map[string]any{"scope": "schedule_answer", "attempt": row.Attempts, "wait_ms": waitMS, "code": code, "candidate_id": row.ID}
	if detail != "" {
		body["detail"] = detail
	}
	if lastFailure != nil {
		body["last_failure"] = lastFailure
	}
	text, _ := json.Marshal(body)
	e.record(store.Event{ThreadID: turn.ThreadID, TurnID: turn.ID, AgentID: scheduleAnswerAgentID, Kind: KindModelBackoff, Text: string(text)})
}

// Only an executable owner permits new automatic work. Ordinary turns retain
// their workers and wait for human Continue/Stop when verification is deferred.
func (rt *runtime) continueAfterDeferredAnswer(ctx context.Context, turn *store.Turn, reg *swarm.Registry, res swarm.RunResult, fallback []adk.Message, used, budget int, humanApproved bool, detail string) ([]adk.Message, int, error) {
	if ctx.Err() != nil {
		return nil, budget, ctx.Err()
	}
	owner, err := rt.deferredAnswerOwner(turn)
	if err != nil {
		return nil, budget, &scheduleAnswerError{Code: "scheduled_result_unavailable", Cause: err}
	}
	if owner == "" {
		if blockedAnswerDetail(detail) && !humanApproved && !rt.hasPendingWorkers(reg) {
			return nil, budget, errAnswerVerificationBlocked
		}
		extend := rt.engine.cfg.SwarmSnapshot().ManagerIterations()
		// used is rounds already spent. The configured cap is still extend;
		// labeling this pause as that cap is what made 80 look like the limit.
		if !humanApproved && !rt.waitToExtendReason(ctx, turn, used, extend, "classification_deferred", detail, reg) {
			if ctx.Err() != nil {
				return nil, budget, ctx.Err()
			}
			return nil, budget, limitStopError{Used: used, Reason: "classification_deferred"}
		}
		budget = extend
	}
	messages := stitchManagerToolResults(nextManagerMessages(res, fallback, reg.TakePendingSteerMessages()), rt.engine.managerToolResults(turn.ID))
	cue := scheduleAnswerDeferredCue
	if blockedAnswerDetail(detail) {
		cue = scheduleAnswerBlockedCue
	}
	return append(messages, runtimeUserMessage(cue)), budget, nil
}

func (rt *runtime) hasPendingWorkers(reg *swarm.Registry) bool {
	if len(reg.PendingAgents()) > 0 {
		return true
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	// The restored roster also keeps settled results for later lookup.
	// Only outstanding work should prevent a blocked turn from ending.
	for _, worker := range rt.planted {
		if !worker.Collected && !worker.CloseRequested {
			return true
		}
	}
	return len(rt.restore) > 0
}

func blockedAnswerDetail(detail string) bool {
	return detail == "security_guard" || detail == "forbidden" || detail == "content_filter"
}

// A cold start may precede the pause checkpoint. Recover the refusal only
// from this candidate's final attempt in the existing startup snapshot.
func restoredAnswerDetail(row *store.PendingScheduleAnswer, snapshot *restoreSnapshot) string {
	if snapshot != nil {
		for i := len(snapshot.events) - 1; i >= 0; i-- {
			ev := snapshot.events[i]
			if ev.TurnID != row.TurnID || ev.Kind != KindModelBackoff || ev.AgentID != scheduleAnswerAgentID {
				continue
			}
			var body struct {
				CandidateID  string `json:"candidate_id"`
				Code, Detail string
				Attempt      int
			}
			if json.Unmarshal([]byte(ev.Text), &body) == nil && body.CandidateID == row.ID && body.Attempt == row.Attempts && body.Code == "classification_deferred" && blockedAnswerDetail(body.Detail) {
				return body.Detail
			}
		}
	}
	// A refusal clears both counters and the timer in the same write as
	// deferral, even on the last attempt. A crash can lose the subsequent
	// receipt, so recover only the generic refusal in that case.
	if row.State == "deferred" && row.Attempts > 0 && row.ClassificationFailures == 0 && row.ClassificationInvalids == 0 && row.RetryAt.IsZero() {
		return "forbidden"
	}
	return scheduleAnswerDeferralDetail(row)
}

// An earlier engine may have checkpointed a pause after losing the receipt.
// Keep the refusal label, and do not ask again when an ordinary turn has
// nothing left to collect.
func (rt *runtime) restoreBlockedAnswerPause(turn *store.Turn, paused *restartCheckpoint, detail string, reg *swarm.Registry) (bool, error) {
	if paused == nil || paused.CapDecision != nil || paused.CapReason != "classification_deferred" || !blockedAnswerDetail(detail) {
		return false, nil
	}
	paused.CapDetail = detail
	owner, err := rt.deferredAnswerOwner(turn)
	if err != nil {
		return false, err
	}
	return owner == "" && !rt.hasPendingWorkers(reg), nil
}

// An active wake cannot renew verification when this scheduled turn has no
// execution evidence. Live deferral and checkpoint recovery share that rule.
func (rt *runtime) deferredAnswerOwner(turn *store.Turn) (string, error) {
	_, owner := rt.workerOwner()
	if turn.ScheduleContinue && owner != "" {
		executed, err := rt.engine.store.HasScheduledExecution(turn.ThreadID, turn.ID, modelRetryToolResult)
		if err != nil {
			return "", err
		}
		if !executed {
			owner = ""
		}
	}
	return owner, nil
}
