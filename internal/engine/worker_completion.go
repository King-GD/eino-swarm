package engine

import (
	"encoding/json"
	"fmt"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

const workerCollectionCorrectionCue = "The manager's completion attempt was withheld because worker results have not been collected. Continue this same turn with the existing worker IDs below. Use wait_agents to receive their actual current results, or close_agent only for work no longer needed. A wait timeout, collecting a different worker or a previous generation, and saying that work will return later do not settle these workers. Do not spawn replacements or invent a goal or schedule to bypass collection."

func workerCollectionCue(ids []string) string {
	body, _ := json.Marshal(ids)
	return workerCollectionCorrectionCue + "\nUncollected worker IDs: " + string(body)
}

type workerCollectionGroups struct {
	Running  []swarm.PendingAgent `json:"running"`
	Finished []swarm.PendingAgent `json:"finished"`
}

const workerCollectionStateHead = workerCollectionCorrectionCue + "\nCollect finished results separately, then wait only for running IDs; any finished ID makes a mixed wait return immediately.\nPending worker generations: "

func workerCollectionStateCue(workers []swarm.PendingAgent) string {
	groups := workerCollectionGroups{Running: []swarm.PendingAgent{}, Finished: []swarm.PendingAgent{}}
	for _, worker := range workers {
		if worker.Running {
			groups.Running = append(groups.Running, worker)
		} else {
			groups.Finished = append(groups.Finished, worker)
		}
	}
	body, _ := json.Marshal(groups)
	return workerCollectionStateHead + string(body)
}

func (rt *runtime) uncollectedWorkerIDs(reg *swarm.Registry) []string {
	pending := rt.uncollectedWorkers(reg)
	ids := make([]string, 0, len(pending))
	for _, worker := range pending {
		ids = append(ids, worker.AgentID)
	}
	return ids
}

func (rt *runtime) uncollectedWorkers(reg *swarm.Registry) []swarm.PendingAgent {
	pending := reg.PendingAgents()
	if len(pending) == 0 {
		return nil
	}
	if _, owner := rt.workerOwner(); owner != "" {
		return nil
	}
	return pending
}

type managerCompletionReceipts struct {
	workerCollection   bool
	visibleFinal       bool
	scheduledEmpty     bool
	scheduledToolProse bool
}

// Receipts belong to the durable turn and use the same restore snapshot
// or fresh event read. A human extension renews only worker collection.
func (e *Engine) managerCompletionReceipts(turn *store.Turn, snapshots ...*restoreSnapshot) (managerCompletionReceipts, error) {
	events, err := e.restoreTurnEvents(turn.ID, snapshots...)
	if err != nil {
		return managerCompletionReceipts{}, fmt.Errorf("read manager completion receipts: %w", err)
	}
	return recordedManagerCompletions(events), nil
}

func recordedManagerCompletions(events []store.Event) managerCompletionReceipts {
	var receipts managerCompletionReceipts
	for _, ev := range events {
		if !isManagerAgent(ev.AgentID) {
			continue
		}
		switch ev.Kind {
		case KindMaxIterationsContinued:
			receipts.workerCollection = false
		case KindModelRetry:
			var body struct{ Reason string }
			if json.Unmarshal([]byte(ev.Text), &body) != nil {
				continue
			}
			switch body.Reason {
			case "workers_uncollected":
				receipts.workerCollection = true
			case visibleFinalRetryReason:
				receipts.visibleFinal = true
			case scheduledNoActivityReason:
				receipts.scheduledEmpty = true
			case scheduledToolProseReason:
				receipts.scheduledToolProse = true
			}
		}
	}
	return receipts
}

func (rt *runtime) recordWorkerCollectionRetry(turn *store.Turn, ids []string) error {
	body, _ := json.Marshal(map[string]any{"attempt": 1, "cap": 1, "reason": "workers_uncollected", "worker_ids": ids})
	e := rt.engine
	e.recordMu.Lock()
	defer e.recordMu.Unlock()
	if _, dropped := e.droppedTurns[turn.ID]; dropped {
		return fmt.Errorf("worker collection owner was deleted")
	}
	ev := store.Event{ThreadID: turn.ThreadID, TurnID: turn.ID, Kind: KindModelRetry, AgentID: swarm.DefaultManagerID, Text: string(body)}
	if err := e.store.AppendEvent(&ev); err != nil {
		return fmt.Errorf("persist worker collection correction allowance: %w", err)
	}
	e.broadcast(ev)
	return nil
}
