package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

const kindWorkerProgress = "worker_progress"

const workerProgressCue = "The progress update was delivered and this turn is still active. Continue the assigned work. Use wait_agents to receive terminal results from the current worker generations before completing, or close_agent for work no longer needed."

// Each pending generation needs its own preceding terminal wait receipt and
// explicit resume receipt. The atomic progress receipt spends that proof.
func workerProgressProven(events []store.Event, pending []swarm.PendingAgent) bool {
	calls := workerCollectionCalls{}
	predecessors := map[workerCollectionCallKey]int{}
	collected, resumed, delivered := map[string]int{}, map[string]int{}, map[string]int{}
	for _, ev := range events {
		if !isManagerAgent(ev.AgentID) {
			continue
		}
		if ev.Kind == kindWorkerProgress {
			for _, w := range progressWorkers([]store.Event{ev}) {
				delivered[w.AgentID] = max(delivered[w.AgentID], w.Generation)
			}
			continue
		}
		key := collectionCallKey(ev)
		if ev.Kind == swarm.NotifyToolCall.String() {
			calls.note(ev)
			delete(predecessors, key)
			if call := calls[key]; call.name == "resume_agent" && len(call.ids) == 1 {
				for id := range call.ids {
					predecessors[key] = collected[id]
				}
			}
			continue
		}
		if ev.Kind != swarm.NotifyToolResult.String() {
			continue
		}
		call, predecessor := calls[key], predecessors[key]
		delete(calls, key)
		delete(predecessors, key)
		if ev.Err != "" || call.name != "wait_agents" && call.name != "resume_agent" {
			continue
		}
		var result struct {
			AgentID     string `json:"agent_id"`
			ResumedFrom string `json:"resumed_from"`
			Generation  int    `json:"generation"`
			Error       string `json:"error"`
			TimedOut    bool   `json:"timed_out"`
			Agents      []struct {
				AgentID    string `json:"agent_id"`
				Generation int    `json:"generation"`
				Status     string `json:"status"`
			} `json:"agents"`
		}
		if json.Unmarshal([]byte(ev.Text), &result) != nil || result.Error != "" {
			continue
		}
		if call.name == "wait_agents" && !result.TimedOut {
			for _, worker := range result.Agents {
				if call.ids[worker.AgentID] && (worker.Status == "done" || worker.Status == "failed") {
					collected[worker.AgentID] = max(collected[worker.AgentID], worker.Generation)
				}
			}
		}
		if call.name == "resume_agent" && call.ids[result.AgentID] && result.ResumedFrom == result.AgentID &&
			result.Generation > 1 && predecessor == result.Generation-1 {
			resumed[result.AgentID] = result.Generation
		}
	}
	for _, w := range pending {
		if w.Generation <= 1 || resumed[w.AgentID] != w.Generation || delivered[w.AgentID] >= w.Generation {
			return false
		}
	}
	return len(pending) > 0
}

func progressWorkers(events []store.Event) []swarm.PendingAgent {
	if len(events) == 0 || events[len(events)-1].Kind != kindWorkerProgress {
		return nil
	}
	var workers []swarm.PendingAgent
	if json.Unmarshal([]byte(events[len(events)-1].Text), &workers) != nil || !allKnownRunning(workers) {
		return nil
	}
	return workers
}

func (rt *runtime) workerProgressEvent(turn *store.Turn, reg *swarm.Registry, final string) (*store.Event, *scheduleAnswerError) {
	if turn.GoalContinue || turn.ScheduleContinue || strings.TrimSpace(final) == "" {
		return nil, nil
	}
	pending := rt.uncollectedWorkers(reg)
	if !allKnownRunning(pending) {
		return nil, nil
	}
	events, err := rt.engine.store.ListTurnEvents(turn.ID)
	if err != nil {
		return nil, &scheduleAnswerError{Code: "answer_storage_failed", Cause: fmt.Errorf("read worker progress receipts: %w", err)}
	}
	if !workerProgressProven(events, pending) {
		return nil, nil
	}
	body, _ := json.Marshal(pending)
	return &store.Event{ThreadID: turn.ThreadID, TurnID: turn.ID, Kind: kindWorkerProgress, AgentID: swarm.DefaultManagerID, Text: string(body)}, nil
}

func (rt *runtime) waitAfterWorkerProgress(ctx context.Context, reg *swarm.Registry, workers []swarm.PendingAgent) error {
	// The current turn continues owning the registry. A steer may wake it
	// before completion, and Stop or handoff cancels its existing context.
	waitCtx, end := rt.scheduleAnswerContext(ctx, reg)
	defer end()
	// Completion is only a wake-up. The next model request must obtain the
	// result through the actual tool, including if the worker finished first.
	_ = reg.WaitPendingCompletion(waitCtx, workers)
	return ctx.Err()
}

func sameWorkerProgress(progress, pending []swarm.PendingAgent) bool {
	if len(progress) != len(pending) {
		return false
	}
	for i := range progress {
		if progress[i].AgentID != pending[i].AgentID || progress[i].Generation != pending[i].Generation {
			return false
		}
	}
	return true
}
