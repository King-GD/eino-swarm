package engine

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/LubyRuffy/eino-swarm/internal/timing"
	"github.com/cloudwego/eino/schema"
)

// This payload lives only in the private admission table. It is never an
// assistant message, public event, compaction input or planned-handoff receipt.
type pendingScheduleAnswer struct {
	Version        int                    `json:"version"`
	AnswerID       string                 `json:"answer_id"`
	Text           []string               `json:"text,omitempty"`
	Events         []store.Event          `json:"events,omitempty"`
	Final          string                 `json:"final,omitempty"`
	Transcript     []*schema.Message      `json:"transcript,omitempty"`
	MaxIterations  bool                   `json:"max_iterations,omitempty"`
	Delivery       scheduleAnswerDelivery `json:"delivery,omitempty"`
	CommittedRearm []string               `json:"committed_rearm,omitempty"`
	ToolCallID     string                 `json:"tool_call_id,omitempty"`
	ToolResult     string                 `json:"tool_result,omitempty"`
	HistoryReport  *pendingHistoryReport  `json:"history_report,omitempty"`
}

const scheduleAnswerDeferredCue = "The runtime deferred read-only verification of an unpublished answer after its verification budget was exhausted." + deferredAnswerInstructions
const scheduleAnswerBlockedCue = "The upstream service refused read-only verification of an unpublished answer." + deferredAnswerInstructions
const deferredAnswerInstructions = " That candidate remains private and is not a delivered answer or evidence. Continue the authorized task in this same turn from actual tool receipts and existing workers. Do not rerun completed tools, recreate workers, or repeat scheduling changes to reconstruct the withheld answer. This is not a finding that its claims were false."

func (e *Engine) savePendingScheduleAnswer(turn *store.Turn, kind, id string, payload pendingScheduleAnswer) (*store.PendingScheduleAnswer, *scheduleAnswerError) {
	payload.Version = 1
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, &scheduleAnswerError{Code: "answer_storage_failed", Cause: err}
	}
	rt := e.runtimeFor(turn.ThreadID)
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if !rt.running || rt.turnID != turn.ID || rt.userStopped || rt.abandoned {
		return nil, &scheduleAnswerError{Code: "answer_owner_stopped"}
	}
	e.recordMu.Lock()
	defer e.recordMu.Unlock()
	if _, deleted := e.droppedTurns[turn.ID]; deleted {
		return nil, &scheduleAnswerError{Code: "answer_owner_deleted"}
	}
	row := &store.PendingScheduleAnswer{ID: id, ThreadID: turn.ThreadID, TurnID: turn.ID, Kind: kind, Payload: string(body)}
	if err := e.store.SavePendingScheduleAnswer(row); err != nil {
		return nil, &scheduleAnswerError{Code: "answer_storage_failed", Cause: err}
	}
	return row, nil
}

func (b *managerAnswerBuffer) prepare(turn *store.Turn, res swarm.RunResult, runErr error, progress ...store.Event) (*store.PendingScheduleAnswer, *scheduleAnswerError) {
	b.mu.Lock()
	payload := pendingScheduleAnswer{AnswerID: b.id, Text: b.textLocked(), Final: res.Final, Transcript: res.Transcript, MaxIterations: isMaxIterations(runErr), Delivery: b.delivery, HistoryReport: b.historyReport}
	for _, note := range b.complete {
		payload.Events = append(payload.Events, b.acc.event(note, swarm.NotifyAgentMessage.String()))
	}
	b.mu.Unlock()
	if len(payload.Events) > 0 {
		payload.Events = append(payload.Events, progress...)
	}
	return b.acc.engine.savePendingScheduleAnswer(turn, "answer", b.id, payload)
}

func scheduleAnswerRecoveryDelay(attempt int) time.Duration {
	delay := config.DefaultModelBackoffInitial
	for n := 1; n < attempt && delay < config.DefaultModelBackoffMax; n++ {
		delay = min(delay*2, config.DefaultModelBackoffMax)
	}
	return delay
}

// Only the read-only classifier is retried. The original turn, candidate,
// tools and workers retain their identities until recovery or cancellation.
func (rt *runtime) verifyPendingScheduleAnswer(ctx context.Context, turn *store.Turn, row *store.PendingScheduleAnswer, candidate *pendingScheduleAnswer) ([]store.Schedule, *scheduleAnswerError) {
	e := rt.engine
	clock := timing.OrReal(e.answerRecoveryClock)
	if ctx.Err() != nil {
		return nil, interruptedScheduleAnswer(ctx)
	}
	if row.State == "pending" && !e.cfg.SwarmSnapshot().ScheduleAnswerCheck {
		return nil, nil
	}
	if failure := e.restoreScheduleAnswerFailureBudget(turn, row); failure != nil {
		return nil, failure
	}
	checkResult, err := e.needsScheduledResultReview(turn, row, candidate)
	if err != nil {
		return nil, &scheduleAnswerError{Code: "scheduled_result_unavailable", Cause: err}
	}
	for {
		if ctx.Err() != nil {
			return nil, interruptedScheduleAnswer(ctx)
		}
		if row.State == "deferred" {
			return nil, &scheduleAnswerError{Code: "classification_deferred"}
		}
		if delay := row.RetryAt.Sub(clock.Now()); delay > 0 {
			timer := clock.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, interruptedScheduleAnswer(ctx)
			case <-timer.C():
			}
			timer.Stop()
		}
		if ctx.Err() != nil {
			return nil, interruptedScheduleAnswer(ctx)
		}
		var evidence []store.Schedule
		var failure *scheduleAnswerError
		if row.Kind == "answer" {
			if text := scheduleConfirmationCandidate(candidate); text != "" {
				evidence, failure = e.verifyScheduleConfirmation(turn, text)
			}
		}
		if len(evidence) == 0 && failure == nil {
			review := scheduleAnswerReview{retryInvalid: row.ClassificationInvalids > 0, checkResult: checkResult}
			evidence, failure = e.reviewScheduleAnswer(ctx, turn, candidate.Text, review, candidate.CommittedRearm...)
		}
		if ctx.Err() != nil {
			return nil, interruptedScheduleAnswer(ctx)
		}
		if failure == nil {
			if row.Attempts > 0 {
				e.recordScheduleAnswerBackoff(turn, row, "classification_recovered", "", 0, nil)
			}
			return evidence, nil
		}
		switch failure.Code {
		case "classification_blocked":
			// Count the observed request, but never manufacture an exhausted
			// retry budget or schedule a timer for a refused candidate.
			if err := e.store.SetScheduleAnswerRecovery(row.ID, row.Attempts+1, 0, 0, time.Time{}, true); err != nil {
				return nil, &scheduleAnswerError{Code: "answer_storage_failed", Cause: err}
			}
			row.Attempts++
			row.ClassificationFailures, row.ClassificationInvalids = 0, 0
			row.State, row.RetryAt = "deferred", time.Time{}
			last := &scheduleAnswerFailureReason{Code: failure.Code, HTTPStatus: provider.HTTPStatus(failure.Cause)}
			e.recordScheduleAnswerBackoff(turn, row, "classification_deferred", failure.Detail, 0, last)
			return nil, &scheduleAnswerError{Code: "classification_deferred", Detail: failure.Detail, Cause: failure}
		case "classification_unavailable":
			row.ClassificationFailures++
			row.ClassificationInvalids = 0
		case "classification_invalid":
			row.ClassificationFailures = 0
			row.ClassificationInvalids++
		default:
			return evidence, failure
		}
		row.Attempts++
		delay := scheduleAnswerRecoveryDelay(row.Attempts)
		row.RetryAt = clock.Now().UTC().Add(delay)
		detail := scheduleAnswerDeferralDetail(row)
		deferred := detail != ""
		if err := e.store.SetScheduleAnswerRecovery(row.ID, row.Attempts, row.ClassificationFailures, row.ClassificationInvalids, row.RetryAt, deferred); err != nil {
			return nil, &scheduleAnswerError{Code: "answer_storage_failed", Cause: err}
		}
		code, waitMS := failure.Code, delay.Milliseconds()
		var lastFailure *scheduleAnswerFailureReason
		if deferred {
			row.State, code, waitMS = "deferred", "classification_deferred", 0
			lastFailure = scheduleAnswerBackoffFailure(failure.Code, failure.Detail)
			if failure.Code == "classification_invalid" {
				e.recordScheduleAnswerBackoff(turn, row, failure.Code, failure.Detail, 0, nil)
			}
		} else {
			detail = failure.Detail
		}
		e.recordScheduleAnswerBackoff(turn, row, code, detail, waitMS, lastFailure)
		if deferred {
			return nil, &scheduleAnswerError{Code: code, Detail: detail, Cause: failure}
		}
	}
}

var errScheduleAnswerSuperseded = errors.New("a human steer superseded the pending answer")

func interruptedScheduleAnswer(ctx context.Context) *scheduleAnswerError {
	code := "classification_interrupted"
	if errors.Is(context.Cause(ctx), errScheduleAnswerSuperseded) {
		code = "answer_superseded"
	}
	return &scheduleAnswerError{Code: code, Cause: context.Cause(ctx)}
}

func (rt *runtime) scheduleAnswerContext(ctx context.Context, reg *swarm.Registry) (context.Context, func()) {
	epoch, done := reg.WithEpoch(ctx)
	child, cancel := context.WithCancelCause(epoch)
	rt.mu.Lock()
	rt.answerCancel = func() { cancel(errScheduleAnswerSuperseded) }
	rt.mu.Unlock()
	if reg.HasPendingSteers() {
		cancel(errScheduleAnswerSuperseded)
	}
	return child, func() {
		rt.mu.Lock()
		rt.answerCancel = nil
		rt.mu.Unlock()
		cancel(context.Canceled)
		done()
	}
}

func (rt *runtime) rejectPendingScheduleAnswer(turn *store.Turn, row *store.PendingScheduleAnswer) *scheduleAnswerError {
	if row == nil {
		return nil
	}
	if err := rt.engine.store.RejectPendingScheduleAnswer(turn.ThreadID, turn.ID, row.ID); err != nil {
		return &scheduleAnswerError{Code: "answer_storage_failed", Cause: err}
	}
	return nil
}

func (rt *runtime) verifyPendingScheduleFinal(ctx context.Context, turn *store.Turn, row *store.PendingScheduleAnswer, candidate *pendingScheduleAnswer) ([]store.Schedule, *scheduleAnswerError) {
	if candidate.Delivery == scheduleDeliveryFallback {
		// Only the host's fixed answer reaches this branch. The normal history
		// checks and atomic publication still bind it to the current turn.
		return nil, nil
	}
	if failure := rt.admitPendingScheduleReports(ctx, turn); failure != nil && !canVerifyFinalAfterReportRefusal(candidate, failure) {
		return nil, failure
	}
	return rt.verifyPendingScheduleAnswer(ctx, turn, row, candidate)
}

// A refused report has its own durable decision. It cannot require rewriting a
// different, complete answer that can still be verified against its own text.
func canVerifyFinalAfterReportRefusal(candidate *pendingScheduleAnswer, failure *scheduleAnswerError) bool {
	if failure.Code != "no_matching_schedule" && failure.Code != "schedule_state_changed" {
		return false
	}
	final := strings.TrimSpace(candidate.Final)
	return !candidate.MaxIterations && final != "" && slices.ContainsFunc(candidate.Text, func(text string) bool {
		return strings.TrimSpace(text) == final
	})
}

func (rt *runtime) admitPendingScheduleReports(ctx context.Context, turn *store.Turn) *scheduleAnswerError {
	batches, failure := rt.engine.pendingReportBatches(turn)
	if failure != nil {
		return failure
	}
	var unsupported *scheduleAnswerError
	for _, batch := range batches {
		row, candidate := batch.rows[0], batch.candidate
		var failure *scheduleAnswerError
		if len(candidate.Text) > 0 || candidate.HistoryReport != nil {
			failure = rt.engine.verifyPendingHistoryAnswer(ctx, turn, candidate)
		}
		var evidence []store.Schedule
		if failure == nil {
			evidence, failure = rt.verifyPendingScheduleAnswer(ctx, turn, row, candidate)
		}
		if failure == nil {
			var history *store.HistoryEvidence
			if candidate.HistoryReport != nil {
				history = &candidate.HistoryReport.Evidence
			}
			ids := make([]string, len(batch.rows))
			for i, original := range batch.rows {
				ids[i] = original.ID
			}
			failure = rt.engine.admitScheduleAnswerWithHistory(turn.ThreadID, turn.ID, evidence, candidate.Events, history, ids...)
		}
		if failure != nil {
			var superseded []*store.PendingScheduleAnswer
			if failure.Code == "classification_deferred" {
				// The leader owns the exhausted retry budget. Its copies cannot
				// start that same verification again in the next manager slice.
				superseded = batch.rows[1:]
			} else if failure.Code == "no_matching_schedule" || failure.Code == "schedule_state_changed" || failure.Code == "answer_superseded" || isHistoryAnswerCorrection(failure) {
				superseded = batch.rows
			}
			for _, original := range superseded {
				if rejected := rt.rejectPendingScheduleAnswer(turn, original); rejected != nil {
					return rejected
				}
			}
			if failure.Code == "no_matching_schedule" || failure.Code == "schedule_state_changed" {
				// A rejected report must not consume another report's right to
				// publish verified findings. Keep one correction for this turn,
				// but inspect the remaining independent report candidates first.
				if unsupported == nil {
					unsupported = failure
				}
				continue
			}
			return failure
		}
	}
	return unsupported
}
