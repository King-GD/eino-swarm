package swarm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	openaimodel "github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
)

type waitReceiptPause struct {
	adk.BaseChatModelAgentMiddleware
	started  chan struct{}
	prepared chan string
	release  <-chan struct{}
}

func (m *waitReceiptPause) WrapInvokableToolCall(_ context.Context, endpoint adk.InvokableToolCallEndpoint, tc *adk.ToolContext) (adk.InvokableToolCallEndpoint, error) {
	if tc.CallID != "first-wait" {
		return endpoint, nil
	}
	return func(ctx context.Context, args string, opts ...tool.Option) (string, error) {
		close(m.started)
		out, err := endpoint(ctx, args, opts...)
		if err == nil {
			m.prepared <- out
			<-m.release
		}
		return out, err
	}, nil
}

// A steer can replace a prepared wait result before the manager sees it. Its
// genuine completed worker must stay collectible through the next real model
// input, even if the host prunes that worker from its live roster.
func TestLateManagerSteerDoesNotCollectAnUnacceptedWaitReceipt(t *testing.T) {
	const steer = "Keep the completed inspection available."
	const answer = "Collected the assigned inspection."
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	workerRelease := make(chan struct{})
	reg := newSettlementHTTPRegistry(t, workerRelease)
	workerID, worker := spawnSettlementWorker(t, reg)
	var requests atomic.Int32
	waitArgs := fmt.Sprintf(`{"agent_ids":[%q],"until_event":true}`, workerID)
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Messages []*schema.Message `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Errorf("invalid manager request: %v", err)
			http.Error(w, "invalid manager request", http.StatusBadRequest)
			return
		}
		switch requests.Add(1) {
		case 1:
			writeWaitReceiptHTTP(w, "first-wait", waitArgs, "")
		case 2:
			seenSteer, interrupted := false, false
			for _, msg := range input.Messages {
				seenSteer = seenSteer || msg.Role == schema.User && msg.Content == steer
				interrupted = interrupted || msg.Role == schema.Tool && msg.ToolCallID == "first-wait" && msg.Content == InterruptedToolResult
			}
			if !seenSteer || !interrupted {
				t.Errorf("manager input must carry the steer and interrupted tool receipt, got steer=%t interrupted=%t", seenSteer, interrupted)
			}
			pending := reg.PendingAgents()
			if len(pending) != 1 || pending[0].AgentID != workerID || pending[0].Generation != 1 || pending[0].Running {
				t.Errorf("a wait receipt the manager never received consumed generation 1: %+v", pending)
			}
			reg.Stats()
			writeWaitReceiptHTTP(w, "retry-wait", waitArgs, "")
		case 3:
			var receipt waitReport
			for _, msg := range input.Messages {
				if msg.Role == schema.Tool && msg.ToolCallID == "retry-wait" {
					if err := json.Unmarshal([]byte(msg.Content), &receipt); err != nil {
						t.Errorf("invalid retry-wait receipt: %v", err)
					}
				}
			}
			if len(receipt.Agents) != 1 || receipt.TimedOut || receipt.Agents[0].AgentID != workerID ||
				receipt.Agents[0].Generation != 1 || receipt.Agents[0].Status != "done" ||
				receipt.Agents[0].Result != "The assigned inspection finished." {
				t.Errorf("next wait lost the original worker's completed result: %+v", receipt)
			}
			writeWaitReceiptHTTP(w, "", "", answer)
		default:
			t.Error("unexpected manager model request")
			http.Error(w, "unexpected manager request", http.StatusBadRequest)
		}
	}))
	t.Cleanup(endpoint.Close)
	manager, err := openaimodel.NewChatModel(ctx, &openaimodel.ChatModelConfig{
		BaseURL: endpoint.URL, HTTPClient: endpoint.Client(), Model: "offline-wait-receipt",
	})
	if err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	var released sync.Once
	unblock := func() { released.Do(func() { close(release) }) }
	pause := &waitReceiptPause{started: make(chan struct{}), prepared: make(chan string, 1), release: release}
	var result RunResult
	var runErr error
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		result, runErr = reg.RunWith(ctx, RunConfig{
			Task: "Collect the worker result.", Model: manager, ManagerMiddlewares: []adk.ChatModelAgentMiddleware{pause},
		}, nil)
	}()
	defer func() { unblock(); cancel(); <-finished }()
	select {
	case <-pause.started:
	case <-ctx.Done():
		t.Fatal("the actual manager did not call wait_agents")
	}
	close(workerRelease)
	select {
	case out := <-pause.prepared:
		if !strings.Contains(out, "The assigned inspection finished.") {
			t.Fatalf("wait never prepared the actual HTTP worker result: %s", out)
		}
	case <-ctx.Done():
		t.Fatal("wait_agents did not prepare its receipt")
	}
	if accepted, interrupted := reg.SteerManagerMessageNow(schema.UserMessage(steer)); !accepted || !interrupted {
		t.Fatal("steer did not preempt the active wait result")
	}
	unblock()
	select {
	case <-finished:
	case <-ctx.Done():
		t.Fatal("the manager did not finish after recollecting")
	}
	waitSettlementDone(t, worker)
	if runErr != nil || result.Final != answer || requests.Load() != 3 || len(reg.PendingAgents()) != 0 {
		t.Fatalf("manager did not deliver exactly one accepted wait result: %q %v requests=%d pending=%+v",
			result.Final, runErr, requests.Load(), reg.PendingAgents())
	}
}

func writeWaitReceiptHTTP(w http.ResponseWriter, callID, args, answer string) {
	delta := map[string]any{"role": "assistant", "content": answer}
	finish := "stop"
	if callID != "" {
		delta["tool_calls"] = []any{map[string]any{"index": 0, "id": callID, "type": "function",
			"function": map[string]string{"name": "wait_agents", "arguments": args}}}
		finish = "tool_calls"
	}
	w.Header().Set("Content-Type", "text/event-stream")
	for _, choice := range []map[string]any{
		{"index": 0, "delta": delta, "finish_reason": nil},
		{"index": 0, "delta": map[string]any{}, "finish_reason": finish},
	} {
		raw, _ := json.Marshal(map[string]any{"id": "offline-manager", "object": "chat.completion.chunk", "choices": []any{choice}})
		_, _ = fmt.Fprintf(w, "data: %s\n\n", raw)
	}
	_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
}
