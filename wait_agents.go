package swarm

import (
	"context"
	"encoding/json"
	"time"
)

func (r *Registry) wait(ctx context.Context, args string) (string, error) {
	var options struct {
		AgentIDs   []string `json:"agent_ids"`
		TimeoutS   int      `json:"timeout_s"`
		UntilEvent bool     `json:"until_event"`
	}
	if err := json.Unmarshal([]byte(args), &options); err != nil {
		return ctlRefuse("wait_agents: could not read the arguments")
	}

	var running []<-chan struct{}
	var resultReady bool
	for _, id := range options.AgentIDs {
		h, ok := r.get(id)
		if !ok {
			continue
		}
		done, ready := h.waitSignal(options.UntilEvent)
		resultReady = resultReady || ready
		if done != nil {
			running = append(running, done)
		}
	}
	var timedOut, managerMessage bool
	if !resultReady && len(running) > 0 {
		var inbox <-chan struct{}
		if options.UntilEvent {
			inbox, managerMessage = r.waitManagerInbox()
		}
		if !managerMessage {
			var deadline <-chan time.Time
			if !options.UntilEvent || options.TimeoutS > 0 {
				delay := 30 * time.Second
				if options.TimeoutS > 0 {
					delay = time.Duration(options.TimeoutS) * time.Second
				}
				timer := time.NewTimer(delay)
				defer timer.Stop()
				deadline = timer.C
			}
			timedOut, managerMessage = waitOnWorkerSignals(ctx, running, inbox, deadline)
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	report, collected := r.waitSnapshotCollections(options.AgentIDs, timedOut)
	report.ManagerMessage = managerMessage
	if err := ctx.Err(); err != nil {
		return "", err
	}
	out := marshal(report)
	if !report.TimedOut && len(collected) > 0 {
		if receiver, ok := ctx.Value(managerWaitReceiptKey{}).(chan managerWaitReceipt); ok {
			// The middleware owns receipt acceptance. Cancellation can replace
			// this output while the underlying tool is already returning.
			select {
			case receiver <- managerWaitReceipt{output: out, collected: collected}:
			default:
			}
		} else {
			for _, token := range collected {
				r.collectWorker(token, false)
			}
		}
	}
	return out, nil
}

type managerWaitReceiptKey struct{}

type managerWaitReceipt struct {
	output    string
	collected []workerCollection
}

func withManagerWaitReceipt(ctx context.Context, name string) (context.Context, <-chan managerWaitReceipt) {
	if name != "wait_agents" {
		return ctx, nil
	}
	receipt := make(chan managerWaitReceipt, 1)
	return context.WithValue(ctx, managerWaitReceiptKey{}, receipt), receipt
}

func acceptedWaitCollections(receipts <-chan managerWaitReceipt, output string, err error) []workerCollection {
	if err != nil {
		return nil
	}
	select {
	case receipt := <-receipts:
		if receipt.output == output {
			return receipt.collected
		}
	default:
	}
	return nil
}

// Inspect terminal state and capture the running channel under one lock,
// so a resume cannot swap channels between these two observations.
func (h *Handle) waitSignal(untilEvent bool) (<-chan struct{}, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	select {
	case <-h.done:
		return nil, !untilEvent || (!h.collected && !h.closeRequested)
	default:
		return h.done, false
	}
}

// Observe queued messages and subscribe under the same lock as delivery.
// The next model boundary drains the inbox.
func (r *Registry) waitManagerInbox() (<-chan struct{}, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.mgrInbox) > 0 {
		return nil, true
	}
	if r.mgrInboxSignal == nil {
		r.mgrInboxSignal = make(chan struct{})
	}
	return r.mgrInboxSignal, false
}

func waitOnWorkerSignals(ctx context.Context, running []<-chan struct{}, inbox <-chan struct{}, deadline <-chan time.Time) (timedOut, managerMessage bool) {
	done := running[0]
	if len(running) > 1 {
		first := make(chan struct{}, 1)
		stop := make(chan struct{})
		defer close(stop)
		for _, worker := range running {
			go func() {
				select {
				case <-worker:
					select {
					case first <- struct{}{}:
					default:
					}
				case <-stop:
				}
			}()
		}
		done = first
	}
	select {
	case <-ctx.Done():
		return false, false
	case <-done:
		return false, false
	case <-inbox:
		return false, true
	case <-deadline:
		return true, false
	}
}

// waitEntry is one agent's line in a wait_agents result.
type waitEntry struct {
	AgentID     string   `json:"agent_id"`
	Generation  int      `json:"generation,omitempty"`
	Role        string   `json:"role,omitempty"`
	Status      string   `json:"status"` // running | done | failed | unknown
	Result      string   `json:"result,omitempty"`
	Err         string   `json:"error,omitempty"`
	Activity    string   `json:"activity,omitempty"` // last streamed tail, while running
	Elapsed     float64  `json:"elapsed_ms,omitempty"`
	Undelivered []string `json:"undelivered,omitempty"` // queued after the last model call
}

// waitReport is the shape wait_agents returns to the model.
type waitReport struct {
	Agents         []waitEntry `json:"agents"`
	TimedOut       bool        `json:"timed_out"`
	ManagerMessage bool        `json:"manager_message,omitempty"`
}
