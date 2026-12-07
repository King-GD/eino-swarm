package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// GoalContinueText is the user message the runtime injects to start the next
// turn while a standing objective is still open. Generic on purpose: a
// sample task leaking in here would become the product's continuation protocol.
func GoalContinueText() string {
	return legacyGoalContinueCue + " schedule_task is unavailable in this turn."
}

// Keep exact recognition of pre-source-marker runtime rows after cue changes.
const legacyGoalContinueCue = "Continue. The standing objective is still open. Ending this turn does not shrink the objective. Inspect current state, make concrete progress, or poll a live wait that is still running. Call complete_goal only when evidence proves it is satisfied. Call block_goal only when the same genuine blocker has already repeated for at least three consecutive turns and meaningful progress needs the human or an external change. Do not wait for a free-form chat line. To ask a material question, call ask_user."

// continueGoal starts the next turn when a standing objective is still open.
// Follow-ups and unread steers already claimed the next turn; this only runs
// after a clean finish with nothing queued, or after a recoverable model
// error that already retried in-turn. Stop, a real refusal (which blocks
// the objective), a completed, blocked, capped, or idle-held goal, a
// continuation that made no counted tool progress, and a pending thread
// wake do nothing. The wake is the next turn; spinning here would race it.
// The parked registry stays for that wake. Reaping it cancels in-flight
// workers, and the next fire reads the bare context-canceled finish as a
// process death, resumes the same ids, and is reaped again.
func (rt *runtime) continueGoal(status string) {
	if status != store.TurnDone || rt.engine.restarting() {
		return
	}
	if rt.engine.hasFutureWake(rt.threadID) {
		return
	}
	th, err := rt.engine.store.GetThread(rt.threadID)
	if err != nil || !pursuingGoal(th) {
		rt.reapParked()
		return
	}
	if th.PlanMode {
		rt.reapParked()
		return
	}
	if th.GoalIdle {
		rt.reapParked()
		return
	}
	capN := rt.engine.cfg.SwarmSnapshot().GoalAutoTurns()
	if th.GoalCapped || th.GoalAutoTurns >= capN {
		rt.reapParked()
		rt.markGoalCapped(th, capN)
		return
	}
	last := lastThreadTurn(rt.engine, rt.threadID)
	if isStoredScheduleClaimMismatch(last) && !rt.engine.allowScheduleClaimGoalRetry(th, last) {
		rt.reapParked()
		return
	}
	// A failed answer was withheld, not an empty successful continuation.
	// Its separate durable limit still bounds retries even without tool work.
	if last != nil && !isStoredScheduleClaimMismatch(last) && last.GoalContinue &&
		!rt.engine.turnHasCountedGoalActivity(rt.threadID, last.ID) {
		rt.reapParked()
		rt.engine.holdGoalIdle(rt.threadID)
		return
	}
	next := th.GoalAutoTurns + 1
	if err := rt.engine.store.UpdateThread(rt.threadID, map[string]any{
		"goal_auto_turns": next,
	}); err != nil {
		rt.engine.log.Warn("could not count a goal auto-continue",
			"thread", rt.threadID, "err", err)
		return
	}

	rt.engine.compactBeforeGoalContinue(rt.threadID)

	var startErr error
	for attempt := 0; attempt < 8; attempt++ {
		_, startErr = rt.engine.StartTurnInput(rt.threadID, UserInput{
			Text: GoalContinueText(), ContinueGoal: true,
		})
		if startErr == nil {
			return
		}
		if errors.Is(startErr, ErrBusy) {
			break
		}
		if !strings.Contains(startErr.Error(), "database is locked") &&
			!strings.Contains(startErr.Error(), "SQLITE_BUSY") {
			break
		}
		time.Sleep(time.Duration(20*(attempt+1)) * time.Millisecond)
	}
	if revert := rt.engine.store.UpdateThread(rt.threadID, map[string]any{
		"goal_auto_turns": th.GoalAutoTurns,
	}); revert != nil {
		rt.engine.log.Warn("could not revert a failed goal auto-continue count",
			"thread", rt.threadID, "err", revert)
	}
	if !errors.Is(startErr, ErrBusy) {
		rt.engine.log.Warn("could not auto-continue the standing objective",
			"thread", rt.threadID, "err", startErr)
	}
}

// shouldPursueAfterTurn is whether an open /goal should start the next turn
// after this one ends. Truncated tool JSON / 429 / a dropped stream / a
// mid-stream TCP read timeout already retried in-turn; pinning the banner
// is how a huge tool payload used to
// kill a standing objective. A real refusal still blocks. A conversation
// without a standing objective does not auto-start from a failed turn.
func shouldPursueAfterTurn(status string, runErr error, pursuing bool) bool {
	if status == store.TurnDone {
		return true
	}
	return pursuing && status == store.TurnError && (isRetryableModelError(runErr) || isScheduleClaimMismatch(runErr))
}

func (rt *runtime) pursuingOpenGoal() bool {
	th, err := rt.engine.store.GetThread(rt.threadID)
	return err == nil && pursuingGoal(th)
}

// hasFutureWake is true when this conversation has an armed thread wake
// still waiting, or a claimed fire whose run is still running. Claim
// marks a delay one-shot done before StartTurn; looking only at
// status=active lets continueGoal steal that slot (ErrBusy, no resurrect).
// next_run_at in the past still counts: a one-shot that has not fired
// (or skipped busy) stays due. Paused, cancelled, done-with-no-run, and
// standalone origin-only rows do not suppress. A store error fail-opens.
func (e *Engine) hasFutureWake(threadID string) bool {
	ok, err := e.store.HasPendingThreadWake(threadID)
	if err != nil {
		return false
	}
	return ok
}

// continueGoalAfterWakeStop starts the next pursuing turn when the human
// cancels or pauses the wait that had been parking it. A live turn already
// has a continueGoal at finish; stealing here would 409 and burn the budget.
func (e *Engine) continueGoalAfterWakeStop(row *store.Schedule) {
	if row == nil || row.Kind != store.ScheduleThread {
		return
	}
	threadID := strings.TrimSpace(row.ThreadID)
	if threadID == "" {
		return
	}
	if e.Status(threadID).Running {
		return
	}
	e.runtimeFor(threadID).continueGoal(store.TurnDone)
}

// blockOpenGoalOnTurnError stops auto-continue when a pursuing turn dies
// for a reason the manager cannot retry. The manager never got to call
// block_goal; leaving the banner on Pursuing and kicking another session
// is how a real refusal loops. Truncated tool JSON / 429 / a dropped
// stream retry inside the same turn, then auto-continue.
func (rt *runtime) blockOpenGoalOnTurnError() {
	rt.engine.blockOpenGoalOnTurnError(rt.threadID)
}

func (e *Engine) blockOpenGoalOnTurnError(threadID string) {
	th, err := e.store.GetThread(threadID)
	if err != nil || !pursuingGoal(th) || pausedStandingGoal(th) {
		return
	}
	errText := ""
	if turns, listErr := e.store.ListTurns(threadID); listErr == nil && len(turns) > 0 {
		last := &turns[len(turns)-1]
		if isStoredScheduleClaimMismatch(last) {
			e.allowScheduleClaimGoalRetry(th, last)
			return
		}
		errText = last.Error
	}
	if err := e.BlockThreadGoal(threadID, failedTurnBlockReason(errText)); err != nil {
		e.log.Warn("could not block the standing objective after a failed turn",
			"thread", threadID, "err", err)
	}
}

// failedTurnBlockReason is what the banner shows after a crash. Empty
// falls back to the sentinel so older clients still have a string.
func failedTurnBlockReason(errText string) string {
	if s := strings.TrimSpace(errText); s != "" {
		return s
	}
	return goalBlockedByFailedTurn
}

// goalCappedReasonInterrupted is the goal_capped payload when Stop paused
// pursuit. Distinct from {auto_turns,cap} so Trace does not look like the
// auto-continue budget ran out.
const goalCappedReasonInterrupted = `{"reason":"interrupted"}`

func (rt *runtime) pauseOpenGoalOnInterrupt() {
	rt.engine.pauseOpenGoalOnInterrupt(rt.threadID)
}

func (e *Engine) pauseOpenGoalOnInterrupt(threadID string) {
	th, err := e.store.GetThread(threadID)
	if err != nil || !pursuingGoal(th) || pausedStandingGoal(th) {
		return
	}
	if err := e.store.UpdateThread(threadID, map[string]any{
		"goal_capped": true,
	}); err != nil {
		e.log.Warn("could not pause the standing objective after interrupt",
			"thread", threadID, "err", err)
		return
	}
	e.record(store.Event{
		ThreadID: threadID, TurnID: e.lastTurnID(threadID),
		Kind: KindGoalCapped, AgentID: swarm.DefaultManagerID,
		Text: goalCappedReasonInterrupted,
	})
}

func (rt *runtime) markGoalCapped(th *store.Thread, capN int) {
	if th.GoalCapped {
		return
	}
	if err := rt.engine.store.UpdateThread(rt.threadID, map[string]any{
		"goal_capped": true,
	}); err != nil {
		rt.engine.log.Warn("could not mark the standing objective as capped",
			"thread", rt.threadID, "err", err)
		return
	}
	body := fmt.Sprintf(`{"auto_turns":%d,"cap":%d}`, th.GoalAutoTurns, capN)
	rt.engine.record(store.Event{
		ThreadID: rt.threadID, TurnID: rt.engine.lastTurnID(rt.threadID),
		Kind: KindGoalCapped, AgentID: swarm.DefaultManagerID,
		Text: body,
	})
}

func lastThreadTurn(e *Engine, threadID string) *store.Turn {
	turns, err := e.store.ListTurns(threadID)
	if err != nil || len(turns) == 0 {
		return nil
	}
	return &turns[len(turns)-1]
}

func (e *Engine) holdGoalIdle(threadID string) {
	th, err := e.store.GetThread(threadID)
	if err != nil || !pursuingGoal(th) || th.GoalIdle {
		return
	}
	if err := e.store.UpdateThread(threadID, map[string]any{"goal_idle": true}); err != nil {
		e.log.Warn("could not hold auto-continue after a no-progress continuation",
			"thread", threadID, "err", err)
		return
	}
	e.record(store.Event{
		ThreadID: threadID, TurnID: e.lastTurnID(threadID),
		Kind: KindGoalIdle, AgentID: swarm.DefaultManagerID,
		Text: goalIdleNotice,
	})
}

// turnHasCountedGoalActivity reports tool work that moved the objective.
// complete_goal / block_goal close pursuit themselves and must not count
// as "keep going" activity. reopen_goal only restores pursuit.
func (e *Engine) turnHasCountedGoalActivity(threadID, turnID string) bool {
	if turnID == "" {
		return false
	}
	counted, err := e.store.HasTurnToolCall(context.Background(), threadID, turnID, goalToolActivity)
	return err == nil && counted
}

func goalToolActivity(text string) bool {
	switch toolCallName(text) {
	case ToolCompleteGoal, ToolBlockGoal, ToolReopenGoal, "":
		return false
	default:
		return true
	}
}
