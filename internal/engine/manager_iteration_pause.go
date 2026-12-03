package engine

import (
	"context"
	"fmt"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// pauseReason keeps a deferred answer check from being replayed as the
// manager round cap. Anything else stays the real cap.
func pauseReason(reason string) string {
	if reason == "classification_deferred" {
		return reason
	}
	return "iterations"
}

// waitToExtend pauses the turn at the tool-round cap until the human
// extends it, declines, or interrupts. The channel is installed before the
// event is recorded so a client that reacts to the event cannot land on
// ContinueTurn before anyone is listening.
func (rt *runtime) waitToExtend(ctx context.Context, turn *store.Turn, used, extend int, steered ...*swarm.Registry) bool {
	return rt.waitToExtendReason(ctx, turn, used, extend, "iterations", steered...)
}

func (rt *runtime) waitToExtendReason(ctx context.Context, turn *store.Turn, used, extend int, reason string, steered ...*swarm.Registry) bool {
	ch := make(chan bool, 1)
	rt.mu.Lock()
	rt.continueCh = ch
	rt.acceptedContinue = nil
	// Steering holds the same runtime lock. Check after installing the
	// waiter so guidance queued as policy verification ends cannot be lost.
	if len(steered) > 0 && steered[0].HasPendingSteers() {
		rt.signalContinueLocked(true)
	}
	rt.mu.Unlock()
	defer func() {
		rt.mu.Lock()
		rt.continueCh = nil
		rt.mu.Unlock()
	}()

	// Two ints: fmt keeps this branch-free. encoding/json cannot fail here
	// and a failure would stall the turn with no event for the UI to answer.
	body := fmt.Sprintf(`{"limit":%d,"extend_by":%d,"reason":"%s"}`, used, extend, pauseReason(reason))
	rt.engine.record(store.Event{
		ThreadID: rt.threadID, TurnID: turn.ID,
		Kind: KindMaxIterations, AgentID: swarm.DefaultManagerID,
		Text: body,
	})

	select {
	case proceed := <-ch:
		if proceed {
			rt.engine.record(store.Event{
				ThreadID: rt.threadID, TurnID: turn.ID,
				Kind: KindMaxIterationsContinued, AgentID: swarm.DefaultManagerID,
				Text: fmt.Sprintf("continuing for another %d tool rounds", extend),
			})
		}
		return proceed
	case <-ctx.Done():
		return false
	}
}

// ContinueTurn answers a pause at the manager's tool-round cap. proceed
// extends the current turn by another configured slice; false ends it.
func (e *Engine) ContinueTurn(threadID string, proceed bool) error {
	done, err := e.beginAdmission()
	if err != nil {
		return err
	}
	defer done()
	if _, err := e.store.GetThread(threadID); err != nil {
		return err
	}
	e.mu.Lock()
	rt := e.runtimes[threadID]
	e.mu.Unlock()
	if rt == nil {
		return ErrIdle
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if !rt.running || rt.continueCh == nil || rt.acceptedContinue != nil || rt.userStopped || rt.abandoned {
		return ErrIdle
	}
	if pause := rt.collectionPause; pause != nil {
		turn := &store.Turn{ThreadID: rt.threadID, ID: rt.turnID}
		var decisionErr error
		if proceed {
			decisionErr = rt.saveWorkerCollectionContinue(turn, pause)
		} else {
			decisionErr = rt.saveWorkerPauseEvent(turn, KindWorkersCollectionDeclined, workerCollectionReceipt{pause.WaitID, pause.WorkerIDs, pause.Workers})
		}
		if decisionErr != nil {
			pause.failure, pause.AutomaticResume = decisionErr, false
			rt.signalContinueLocked(false)
			return decisionErr
		}
		pause.Decision = &proceed
	}
	if !rt.signalContinueLocked(proceed) {
		return ErrIdle
	}
	return nil
}

func (rt *runtime) signalContinue(proceed bool) bool {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.signalContinueLocked(proceed)
}

func (rt *runtime) signalContinueLocked(proceed bool) bool {
	ch := rt.continueCh
	// The waiter can consume the channel while its continuation receipt is
	// still being recorded. Only the first decision owns that pause.
	if ch == nil || rt.acceptedContinue != nil || rt.userStopped || rt.abandoned {
		return false
	}
	select {
	case ch <- proceed:
		rt.acceptedContinue = &proceed
		return true
	default:
		return false
	}
}
