package swarm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"
)

// Done is first evaluated in the tool's actual wait select, after it has
// subscribed to both the worker and the inbox.
type observedWaitContext struct {
	context.Context
	entered chan struct{}
	once    sync.Once
}

func (c *observedWaitContext) Done() <-chan struct{} {
	c.once.Do(func() { close(c.entered) })
	return c.Context.Done()
}

type waitSnapshotContext struct {
	context.Context
	beforeSnapshot func()
	once           sync.Once
}

func (c *waitSnapshotContext) Err() error {
	c.once.Do(c.beforeSnapshot)
	return c.Context.Err()
}

// The worker reaches a terminal state after the timer fired but before the
// tool reads its result. Its fresh result is collectable and must agree with
// the receipt the manager actually receives.
func TestWorkerFinishingAtTheObservationDeadlineReturnsACollectedResult(t *testing.T) {
	hold := make(chan struct{})
	r := newSettlementHTTPRegistry(t, hold)
	id, handle := spawnSettlementWorker(t, r)
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	observed := &waitSnapshotContext{Context: ctx, beforeSnapshot: func() {
		close(hold)
		waitSettlementDone(t, handle)
	}}
	args := fmt.Sprintf(`{"agent_ids":[%q],"until_event":true,"timeout_s":1}`, id)
	output, err := invokable(t, r.Tools()[2]).InvokableRun(observed, args)
	if err != nil {
		t.Fatal(err)
	}
	var report waitReport
	if err := json.Unmarshal([]byte(output), &report); err != nil || len(report.Agents) != 1 {
		t.Fatalf("invalid wait result: %s, %v", output, err)
	}
	if report.TimedOut || report.Agents[0].Status != "done" || len(r.PendingAgents()) != 0 {
		t.Fatalf("the receipt disagreed with collection at the observation deadline: %s", output)
	}
}

func TestEventWaitCollectsNewResultsAndKeepsManagerSteeringResponsive(t *testing.T) {
	for _, mode := range []string{"worker", "inbox before wait", "inbox during wait", "preempt", "timeout"} {
		t.Run(mode, func(t *testing.T) {
			hold := make(chan struct{})
			r := newSettlementHTTPRegistry(t, hold)
			id, handle := spawnSettlementWorker(t, r)
			if err := r.PlantFinished(FinishedWorker{ID: "collected-worker", Role: "reviewer", Result: "Earlier result", Generation: 3, Collected: true}); err != nil {
				t.Fatal(err)
			}
			ctx, stop := context.WithTimeout(t.Context(), 4*time.Second)
			defer stop()
			if mode == "preempt" {
				var endEpoch func()
				ctx, endEpoch = r.WithEpoch(ctx)
				defer endEpoch()
			}
			observed := &observedWaitContext{Context: ctx, entered: make(chan struct{})}
			args := fmt.Sprintf(`{"agent_ids":["collected-worker",%q,"unknown-worker"],"until_event":true}`, id)
			if mode == "timeout" {
				args = fmt.Sprintf(`{"agent_ids":["collected-worker",%q,"unknown-worker"],"until_event":true,"timeout_s":1}`, id)
			}
			var output string
			var err error
			finished := make(chan struct{})
			waitTool := invokable(t, r.Tools()[2])
			if mode == "inbox before wait" && !r.SteerManager("Review the current inputs.") {
				t.Fatal("queue initial steering")
			}
			go func() {
				defer close(finished)
				output, err = waitTool.InvokableRun(observed, args)
			}()
			defer func() {
				stop()
				<-finished
			}()
			if mode != "inbox before wait" {
				select {
				case <-observed.entered:
				case <-finished:
					t.Fatalf("previous collection returned before an event: %s %v", output, err)
				case <-ctx.Done():
					t.Fatal("tool did not subscribe")
				}
			}
			switch mode {
			case "worker":
				close(hold)
			case "inbox during wait":
				if !r.SteerManager("Review the current inputs.") {
					t.Fatal("queue steering during the wait")
				}
			case "preempt":
				if accepted, interrupted := r.SteerManagerMessageNow(schema.UserMessage("Interrupt this wait.")); !accepted || !interrupted {
					t.Fatal("preempt refused")
				}
			}
			<-finished
			if mode == "preempt" {
				if !errors.Is(err, context.Canceled) || output != "" || len(r.PendingAgents()) != 1 || !r.HasPendingSteers() {
					t.Fatalf("preempt consumed a worker or its steering: %q %v", output, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var report waitReport
			if err := json.Unmarshal([]byte(output), &report); err != nil || len(report.Agents) != 3 {
				t.Fatalf("invalid roster: %s, %v", output, err)
			}
			if report.Agents[0].Result != "Earlier result" || report.Agents[2].Status != "unknown" ||
				report.Agents[1].AgentID != id || report.Agents[1].Generation != 1 {
				t.Fatalf("wait changed the requested roster: %s", output)
			}
			if mode == "worker" {
				waitSettlementDone(t, handle)
				if report.TimedOut || report.ManagerMessage || report.Agents[1].Status != "done" || len(r.PendingAgents()) != 0 {
					t.Fatalf("new result was not collected: %s", output)
				}
				return
			}
			messageExpected := mode == "inbox before wait" || mode == "inbox during wait"
			if report.ManagerMessage != messageExpected || report.TimedOut != (mode == "timeout") || r.HasPendingSteers() != messageExpected ||
				report.Agents[1].Status != "running" || len(r.PendingAgents()) != 1 {
				t.Fatalf("wait corrupted the running worker, inbox or deadline: %s", output)
			}
		})
	}
}
