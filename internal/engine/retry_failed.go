package engine

import (
	"context"
	"errors"
	"strings"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"
)

// KindFailureContinued marks a human retry that keeps the failed turn and
// its stored tool progress. It is not a crash resume and not a new user message.
const KindFailureContinued = store.KindFailureContinued

// failureContinuedNotice is stored on the event and matched by the desktop
// and phone catalogs. Changing the sentence requires both translations.
const failureContinuedNotice = "Continuing from the failed step."

// RetryFailedTurn runs the latest failed human turn again from the context
// it had when the call failed. Tool calls and results already stored on that
// turn stay in the model input. Edit-and-resend remains the rewind path.
func (e *Engine) RetryFailedTurn(threadID, turnID string) (*store.Turn, error) {
	done, err := e.beginAdmission()
	if err != nil {
		return nil, err
	}
	defer done()
	rt := e.runtimeFor(threadID)
	rt.editAdmission.RLock()
	defer rt.editAdmission.RUnlock()

	th, err := e.store.GetThread(threadID)
	if err != nil {
		return nil, err
	}
	// The terminal event can reach the client before its turn row is finalized.
	unlock, _ := rt.lockFinish(context.Background())
	turn, err := e.retryableFailure(threadID, turnID)
	unlock()
	if err != nil {
		return nil, err
	}
	if err := rejectRemovedNuwa(turn); err != nil {
		return nil, err
	}
	if err := e.checkTurnPlanMode(turn, th.PlanMode); err != nil {
		return nil, err
	}
	if turn.OCRCommand {
		return rt.retryOCR(turn)
	}
	messages, err := e.failureRetryMessages(turn)
	if err != nil {
		return nil, err
	}
	pc, err := e.projectContextForQuery(th, turn.UserText)
	if err != nil {
		return nil, err
	}
	toolset, err := e.conversationToolsForExecution(context.Background(), th, e.turnWebExecution(th, turn))
	if err != nil {
		return nil, err
	}
	builder, err := e.failureRetryModel(context.Background(), th, turn)
	if err != nil {
		return nil, err
	}
	reg := e.newTurnRegistry(builder, toolset, pc, turn)
	images := e.imagesForTurn(turn)

	rt.mu.Lock()
	if rt.running {
		rt.mu.Unlock()
		reg.Close()
		return nil, ErrBusy
	}
	// A follow-up can finish between the first check and this lock.
	current, err := e.retryableFailure(threadID, turn.ID)
	if err == nil {
		// SetPlanMode also takes rt.mu. A previously valid tool set can
		// become stale while building the retry outside this lock.
		var planning bool
		planning, err = e.store.ThreadPlanMode(context.Background(), threadID)
		if err == nil && planning != th.PlanMode {
			err = store.ErrPlanChanged
		}
	}
	if err != nil {
		rt.mu.Unlock()
		reg.Close()
		return nil, err
	}
	// The idle gap before the click is not part of the turn. Shift the
	// start back by the duration already recorded so the next finish adds
	// only the continuation.
	e.recordMu.Lock()
	reopened, marker, err := e.store.ReopenFailedTurn(threadID, current.ID, retryStartedAt(current), failureContinuedNotice)
	if err == nil {
		e.broadcast(marker)
	}
	e.recordMu.Unlock()
	if err != nil {
		rt.mu.Unlock()
		reg.Close()
		if errors.Is(err, store.ErrTurnNotFailed) {
			return nil, ErrNoFailedTurn
		}
		return nil, err
	}
	reopened.UserEventStored = true
	ctx, cancel := context.WithCancel(context.Background())
	idle := make(chan struct{})
	rt.occupyLocked(reg, cancel, reopened.ID, idle)
	rt.mu.Unlock()
	_ = e.store.TouchThread(threadID)
	go rt.run(ctx, cancel, idle, reopened, reg, toolset, pc, messages, len(messages), images, false)
	return reopened, nil
}

func retryStartedAt(turn *store.Turn) time.Time {
	elapsed := time.Duration(turn.DurationMS) * time.Millisecond
	if elapsed < 0 {
		elapsed = 0
	}
	return time.Now().UTC().Add(-elapsed)
}

func (e *Engine) retryableFailure(threadID, wantID string) (*store.Turn, error) {
	last, err := e.store.LatestTurn(threadID)
	if err != nil {
		return nil, err
	}
	if last.ID == "" || last.ID != wantID || last.Status != store.TurnError || !allowsFailureRetry(last, last.Error) {
		return nil, ErrNoFailedTurn
	}
	if err := e.checkRetryOrigin(last); err != nil {
		return nil, err
	}
	return &last, nil
}

// A plan implementation records a synthetic user message. Reopening that
// message as an ordinary retry would send approval without the approved
// draft. Check both the admission event and the original input, even when
// a later user event is present. Keep the older fallback for unmarked turns.
func (e *Engine) checkRetryOrigin(turn store.Turn) error {
	if turn.ImplementationDigest != "" {
		return ErrNoFailedTurn
	}
	kind, err := e.store.FirstTurnEventKind(turn.ThreadID, turn.ID, KindPlanImplemented)
	if err != nil {
		return err
	}
	if kind != "" {
		return ErrNoFailedTurn
	}
	source, err := e.store.TurnInputSource(turn.ThreadID, turn.ID)
	if err != nil {
		return err
	}
	if source != "" && source != store.MessageSourceHuman {
		return ErrNoFailedTurn
	}
	return nil
}

// RetryableFailureID supplies the watch's eligibility hint. A live terminal
// can precede FinishTurn, so its persisted completion can stand in for the
// still-running row while the runtime is idle. Admission checks again on retry.
func (e *Engine) RetryableFailureID(threadID string, terminal *store.Event) string {
	if terminal != nil && (!terminal.Completion || terminal.Kind != swarm.NotifyError.String()) {
		return ""
	}
	last, err := e.store.LatestTurn(threadID)
	if err != nil || last.Seq <= 0 || terminal != nil && terminal.TurnID != last.ID {
		return ""
	}
	failure := last.Error
	if last.Status == store.TurnRunning {
		if e.Status(threadID).Running {
			return ""
		}
		if terminal == nil {
			// Ready can cover the terminal push before FinishTurn commits.
			rows, err := e.store.ListTailEventsByKinds(threadID, last.ID, []string{
				swarm.NotifyError.String(), swarm.NotifyDone.String(), KindFailureContinued,
			}, 0, 1)
			if err != nil || len(rows) == 0 || rows[0].Kind != swarm.NotifyError.String() {
				return ""
			}
			terminal, err = e.store.GetEvent(threadID, rows[0].Seq)
			if err != nil || !terminal.Completion {
				return ""
			}
		}
		failure = terminal.Err
	} else if last.Status != store.TurnError {
		return ""
	}
	if !allowsFailureRetry(last, failure) || e.checkRetryOrigin(last) != nil {
		return ""
	}
	planning, err := e.store.ThreadPlanMode(context.Background(), threadID)
	if err != nil || e.checkTurnPlanMode(&last, planning) != nil {
		return ""
	}
	rows, err := e.store.ListTailEventsByKinds(threadID, last.ID, []string{KindUser}, 0, 1)
	if err != nil || len(rows) == 0 {
		return ""
	}
	if strings.TrimSpace(rows[0].Text) == "" {
		input, err := e.store.GetEvent(threadID, rows[0].Seq)
		if err != nil || len(input.Images) == 0 {
			return ""
		}
	}
	return last.ID
}

func allowsFailureRetry(turn store.Turn, failure string) bool {
	if turn.ImageCommand || turn.GoalContinue || turn.ScheduleContinue || strings.TrimSpace(turn.ScheduleRunID) != "" {
		return false
	}
	// Before these terminals shared a reason, the public turn stored one
	// of two fixed English messages. Do not resubmit those historical turns.
	switch failure {
	case modelRequestBlocked, "model API request failed: " + filteredResponseMessage, "the model service stopped the response because of content filtering":
		return false
	}
	legacy, hasLegacyPrefix := strings.CutPrefix(failure, "model API request failed: HTTP 403 Forbidden: ")
	return !(hasLegacyPrefix && gatewayGuardMessage(legacy))
}

func (e *Engine) failureRetryModel(ctx context.Context, th *store.Thread, turn *store.Turn) (swarm.ModelBuilder, error) {
	providerID := strings.TrimSpace(turn.ProviderID)
	if providerID == "" {
		providerID = th.ProviderID
	}
	selection := recoveredWorkerBinding(turn, swarm.ModelBinding{
		ProviderID: providerID, Model: turn.Model, ReasoningEffort: turn.ReasoningEffort,
	})
	effort := selection.ReasoningEffort
	if _, recovered := turn.WorkerModelRecovery[providerID]; effort == "" && !recovered {
		effort = th.ReasoningEffort
	}
	recorder := e.callRecorder(turn.ThreadID, turn.ID)
	if _, recovered := turn.WorkerModelRecovery[providerID]; recovered {
		return e.pool.RestoreWorkerModel(ctx, selection, recorder)
	}
	return e.pool.ResumeModelBuilder(ctx, selection.ProviderID, selection.Model, effort, recorder)
}

// failureRetryMessages is the prior conversation plus this turn's stored
// user, assistant and tool rows. A trailing tool call that never received
// its result is dropped. No resume cue and no second copy of the user text.
func (e *Engine) failureRetryMessages(turn *store.Turn) ([]adk.Message, error) {
	prior, err := e.replayHistorySkipping(turn.ThreadID, turn.ID)
	if err != nil {
		return nil, err
	}
	live, err := e.thisTurnMessages(turn)
	if err != nil {
		return nil, err
	}
	out := dropTrailingIncompleteToolCalls(append(prior, live...))
	// A previous turn's user text does not replace this turn's request.
	// The row is normally stored before the run; UserText covers a missing row.
	if !hasUserMessage(live) {
		text := strings.TrimSpace(turn.UserText)
		if text == "" {
			return nil, ErrNoFailedTurn
		}
		out = append(out, schema.UserMessage(text))
	}
	return out, nil
}
