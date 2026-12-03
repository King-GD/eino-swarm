package engine

import (
	"context"
	"errors"
	"fmt"
	"sort"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/adk"
)

// The last automatic goal continuation has no later turn that can park a
// running generation, and the ordinary one-wake budget cannot cover the
// generation a resume starts afterwards. These errors stay off the hot path:
// a still-running identical snapshot must not be polled again.
var errFinalGoalWaitNotRunning = errors.New("final goal worker wait requires known running generations")
var errFinalGoalWaitIncomplete = errors.New("final goal worker wait did not observe completion")

const finalGoalCollectionContinueText = "continuing to collect delegated results"

func allKnownRunning(workers []swarm.PendingAgent) bool {
	if len(workers) == 0 {
		return false
	}
	for _, worker := range workers {
		if !worker.Running || worker.Generation <= 0 {
			return false
		}
	}
	return true
}

func samePending(left, right []swarm.PendingAgent) bool {
	if len(left) != len(right) {
		return false
	}
	a := append([]swarm.PendingAgent(nil), left...)
	b := append([]swarm.PendingAgent(nil), right...)
	less := func(items []swarm.PendingAgent) func(i, j int) bool {
		return func(i, j int) bool {
			if items[i].AgentID != items[j].AgentID {
				return items[i].AgentID < items[j].AgentID
			}
			return items[i].Generation < items[j].Generation
		}
	}
	sort.Slice(a, less(a))
	sort.Slice(b, less(b))
	for i := range a {
		if a[i].AgentID != b[i].AgentID || a[i].Generation != b[i].Generation || a[i].Running != b[i].Running {
			return false
		}
	}
	return true
}

// nextGoalWait reports completion of the expected generations, or the new
// running set a resume installed while this wait was blocked. Any other
// snapshot, including finished or mixed debt, is the caller's ordinary gate.
func nextGoalWait(err error, expected, current []swarm.PendingAgent) ([]swarm.PendingAgent, bool) {
	if err == nil && workerCollectionReady(expected, current) {
		return nil, true
	}
	if allKnownRunning(current) && !samePending(expected, current) {
		return append([]swarm.PendingAgent(nil), current...), false
	}
	return nil, false
}

func applyGoalWait(err error, expected, current []swarm.PendingAgent) ([]swarm.PendingAgent, error) {
	next, ready := nextGoalWait(err, expected, current)
	if ready || len(next) > 0 {
		return next, nil
	}
	if allKnownRunning(current) && samePending(expected, current) {
		return nil, errFinalGoalWaitIncomplete
	}
	return nil, nil
}

func waitForFinalGoalWorkers(ctx context.Context, reg *swarm.Registry, expected []swarm.PendingAgent) error {
	expected = append([]swarm.PendingAgent(nil), expected...)
	if !allKnownRunning(expected) {
		return errFinalGoalWaitNotRunning
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := reg.WaitPendingCompletion(ctx, expected)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		next, waitErr := applyGoalWait(err, expected, reg.PendingAgents())
		if waitErr != nil {
			return waitErr
		}
		if len(next) == 0 {
			return nil
		}
		expected = next
	}
}

func (rt *runtime) shouldSettleFinalGoalPause(th *store.Thread, pause *workerCollectionPause, current []swarm.PendingAgent) bool {
	if pause == nil || pause.AutomaticResume || pause.Decision != nil || !rt.finalGoalContinuation(th) {
		return false
	}
	return allKnownRunning(current) && samePending(pause.Workers, current)
}

// settleFinalGoalCollectionPause clears one stored human card for the same
// running generation. It does not write the ordinary correction or wake, so
// a later finished result still has its one human pause.
func (rt *runtime) settleFinalGoalCollectionPause(turn *store.Turn, pause *workerCollectionPause) error {
	e := rt.engine
	e.recordMu.Lock()
	defer e.recordMu.Unlock()
	if _, deleted := e.droppedTurns[turn.ID]; deleted {
		return fmt.Errorf("worker completion wait owner was deleted")
	}
	events, err := e.store.ListTurnEvents(turn.ID)
	if err != nil {
		return fmt.Errorf("verify final goal collection pause: %w", err)
	}
	for _, ev := range events {
		if ev.Kind == KindUserStopRequested {
			rt.userStopped = true
			return context.Canceled
		}
	}
	paused, _, err := workerCollectionWaitEvents(events)
	if err != nil {
		return err
	}
	if !matchingWorkerCollectionReceipt(paused, workerCollectionReceipt{pause.WaitID, pause.WorkerIDs, pause.Workers}) || paused.Decision != nil || paused.AutomaticResume {
		return fmt.Errorf("worker continuation authorization changed")
	}
	ev := store.Event{ThreadID: turn.ThreadID, TurnID: turn.ID, AgentID: swarm.DefaultManagerID, Kind: KindMaxIterationsContinued, Text: finalGoalCollectionContinueText}
	if err := e.store.AppendEvent(&ev); err != nil {
		return fmt.Errorf("persist worker completion wait: %w", err)
	}
	e.broadcast(ev)
	return nil
}

func (rt *runtime) settleOpenFinalGoalPause(ctx context.Context, turn *store.Turn, reg *swarm.Registry, pause *workerCollectionPause, messages []adk.Message) ([]adk.Message, bool, error) {
	th, err := rt.engine.store.GetThread(rt.threadID)
	current := reg.PendingAgents()
	if err != nil || !rt.shouldSettleFinalGoalPause(th, pause, current) {
		return messages, false, nil
	}
	if err := rt.settleFinalGoalCollectionPause(turn, pause); err != nil {
		return messages, false, err
	}
	if err := waitForFinalGoalWorkers(ctx, reg, current); err != nil {
		return messages, false, err
	}
	return append(messages, runtimeUserMessage(workerCollectionStateCue(reg.PendingAgents()))), true, nil
}
