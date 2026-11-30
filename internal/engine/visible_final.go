package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/schema"
)

const visibleFinalRetryReason = "reasoning_only_final"
const visibleFinalCue = "The last model response ended without a visible answer. Use the results already collected in this turn to give the user a concise, grounded answer now. Return it as visible text."

var errEmptyVisibleFinal = errors.New("the model finished without returning a visible answer")

// The final successful generation may contain provider reasoning metadata
// without a rendered summary. Other hosted output is not a reasoning-only final.
func reasoningOnlyFinal(msg *schema.Message) bool {
	if msg == nil || msg.Role != schema.Assistant || strings.TrimSpace(msg.Content) != "" || len(msg.ToolCalls) > 0 {
		return false
	}
	raw, err := provider.ResponsesReplayJSON(msg)
	if err != nil {
		return false
	}
	if len(raw) == 0 {
		return strings.TrimSpace(msg.ReasoningContent) != ""
	}
	var items []struct{ Type string }
	if json.Unmarshal(raw, &items) != nil || len(items) == 0 {
		return false
	}
	for _, item := range items {
		if item.Type != "reasoning" {
			return false
		}
	}
	return true
}

func canRepairVisibleFinal(turn *store.Turn, th *store.Thread, res swarm.RunResult) bool {
	return th != nil && !th.PlanMode && th.Goal == "" && !turn.GoalContinue && !turn.ScheduleContinue &&
		strings.TrimSpace(res.Final) == "" && len(res.Transcript) > 0 &&
		reasoningOnlyFinal(res.Transcript[len(res.Transcript)-1])
}

func hasCollectedWorkerResult(reg *swarm.Registry, turnID string) bool {
	for _, w := range reg.SnapshotWorkers() {
		if w.ConfigTag == turnID && w.Generation > 0 && w.Finished && w.Collected &&
			!w.CloseRequested && w.Err == "" && strings.TrimSpace(w.Result) != "" {
			return true
		}
	}
	return false
}

func visibleFinalRepairUsed(events []store.Event) bool {
	for _, event := range events {
		var retry struct{ Reason string }
		if event.Kind == KindModelRetry && isManagerAgent(event.AgentID) &&
			json.Unmarshal([]byte(event.Text), &retry) == nil && retry.Reason == visibleFinalRetryReason {
			return true
		}
	}
	return false
}

func (rt *runtime) claimVisibleFinalRepair(ctx context.Context, turn *store.Turn) error {
	e := rt.engine
	e.recordMu.Lock()
	defer e.recordMu.Unlock()
	if _, dropped := e.droppedTurns[turn.ID]; dropped {
		return errEmptyVisibleFinal
	}
	events, err := e.store.ListTurnEvents(turn.ID)
	if err != nil {
		return fmt.Errorf("read visible answer retry allowance: %w", err)
	}
	for _, event := range events {
		if event.Kind == KindUserStopRequested {
			return context.Canceled
		}
	}
	if visibleFinalRepairUsed(events) {
		return errEmptyVisibleFinal
	}
	event := store.Event{ThreadID: turn.ThreadID, TurnID: turn.ID, Kind: KindModelRetry, AgentID: swarm.DefaultManagerID,
		Text: `{"attempt":1,"cap":1,"reason":"` + visibleFinalRetryReason + `"}`}
	if err := e.store.AppendEventContext(ctx, &event); err != nil {
		return fmt.Errorf("persist visible answer retry allowance: %w", err)
	}
	e.broadcast(event)
	return nil
}
