package engine

import (
	"encoding/json"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

const consecutiveGoalErrorLimit = 3

// Called only for a typed recoverable failure after same-turn retries. The
// provider's shared backoff still gates each request. Never use old error text
// to decide whether it is safe to retry a new failure.
func (e *Engine) allowGoalModelRetry(turn *store.Turn, cause error) bool {
	th, err := e.store.GetThread(turn.ThreadID)
	if err != nil || !pursuingGoal(th) || pausedStandingGoal(th) || th.PlanMode || e.hasFutureWake(turn.ThreadID) {
		return false
	}
	attempts, err := e.store.RecentGoalAttempts(th.ID, consecutiveGoalErrorLimit)
	reason := "model_retry_exhausted"
	count := 0
	if err != nil || len(attempts) == 0 || attempts[0].ID != turn.ID || attempts[0].Status != store.TurnError {
		reason = "model_retry_state_unavailable"
		e.log.Warn("could not confirm automatic model recovery state", "thread", th.ID, "turn", turn.ID, "err", err)
	} else {
		for _, attempt := range attempts {
			if attempt.ScheduleContinue || attempt.Status != store.TurnError || isStoredScheduleClaimMismatch(&attempt) {
				break
			}
			count++
			if !attempt.GoalContinue {
				break
			}
		}
		if count < consecutiveGoalErrorLimit {
			return true
		}
	}
	body, _ := json.Marshal(map[string]any{"reason": reason, "code": modelFailureClass(cause), "attempt": count, "cap": consecutiveGoalErrorLimit})
	e.capGoalRetry(th, turn.ID, string(body))
	return false
}
