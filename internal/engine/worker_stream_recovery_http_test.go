package engine

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
)

const (
	priorInspectionCall         = "previous-inspection"
	priorInspectionResult       = "The inspection has a recorded result."
	incompleteInspectionThought = "Checking the remaining entries."
	incompleteInspectionAnswer  = "I have a preliminary observation."
	recoveredInspectionAnswer   = "The remaining entries have been inspected."
)

type workerResetScenario struct {
	name              string
	repeatReset       bool
	stopBeforeHeaders bool
	partialTool       bool
}

const incompleteInspectionCall = "unconfirmed-inspection"

type workerStreamInspection struct {
	calls atomic.Int32
}

func (*workerStreamInspection) Info(context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{Name: "inspect_entry", Desc: "Inspect one entry.", ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{})}, nil
}

func (inspection *workerStreamInspection) InvokableRun(context.Context, string, ...tool.Option) (string, error) {
	inspection.calls.Add(1)
	return priorInspectionResult, nil
}

// Use a subprocess so the actual model pool can trust just the loopback
// certificate without changing certificate verification for other tests.
func TestWorkerHTTP2ResetRecoversTheSameExecutionWithoutRepeatingTools(t *testing.T) {
	const child = "ZWAI_TEST_WORKER_H2_RECOVERY_CHILD"
	if os.Getenv(child) != "1" {
		binary, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 38*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binary, "-test.run=^TestWorkerHTTP2ResetRecoversTheSameExecutionWithoutRepeatingTools$", "-test.timeout=32s", "-test.v")
		debug := strings.Trim(os.Getenv("GODEBUG")+",x509usefallbackroots=1", ",")
		cmd.Env = append(os.Environ(), child+"=1", "GODEBUG="+debug)
		cmd.WaitDelay = time.Second
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("real worker transport regression: %v\n%s", err, output)
		}
		return
	}

	// httptest uses the same loopback certificate across these fixture servers.
	scenarios := []workerResetScenario{
		{name: "replacement succeeds"},
		{name: "replacement also resets", repeatReset: true},
		{name: "stop before replacement headers", stopBeforeHeaders: true},
		{name: "partial tool blocks replacement", partialTool: true},
	}
	for i, scenario := range scenarios {
		t.Run(scenario.name, func(t *testing.T) {
			runWorkerHTTP2Recovery(t, i == 0, scenario)
		})
	}
}

func runWorkerHTTP2Recovery(t *testing.T, installRoot bool, scenario workerResetScenario) {
	t.Helper()
	var requests atomic.Int32
	abortFirst, abortReplacement := make(chan struct{}), make(chan struct{})
	replacementDispatched, replacementCancelled := make(chan struct{}), make(chan struct{})
	endpoint := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor != 2 || r.Method != http.MethodPost || r.URL.Path != "/chat/completions" || r.Header.Get("Authorization") != "" {
			t.Errorf("fixture request did not traverse the configured keyless HTTP/2 transport: %s %s %s", r.Proto, r.Method, r.URL.Path)
			http.Error(w, "unexpected transport", http.StatusBadRequest)
			return
		}
		var input ordinaryLifecycleInput
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Error(err)
			http.Error(w, "invalid model request", http.StatusBadRequest)
			return
		}
		if !input.Stream {
			t.Error("worker changed the streaming execution boundary")
		}
		switch request := requests.Add(1); request {
		case 1:
			writeAccountingStream(w, map[string]any{"role": "assistant", "tool_calls": []any{
				map[string]any{"index": 0, "id": priorInspectionCall, "type": "function", "function": map[string]any{"name": "inspect_entry", "arguments": "{}"}},
			}}, "tool_calls")
		case 2, 3:
			requireOneInspectionReceipt(t, input.Messages)
			switch {
			case request == 2:
				abortHTTP2WorkerStream(t, w, r, abortFirst, scenario.partialTool)
			case scenario.partialTool:
				t.Error("a partial tool call unexpectedly admitted a replacement request")
				http.Error(w, "unsafe retry", http.StatusBadRequest)
			case scenario.repeatReset:
				abortHTTP2WorkerStream(t, w, r, abortReplacement, false)
			case scenario.stopBeforeHeaders:
				close(replacementDispatched)
				<-r.Context().Done()
				close(replacementCancelled)
			default:
				writeAccountingStream(w, map[string]any{"role": "assistant", "content": recoveredInspectionAnswer}, "stop")
			}
		default:
			t.Errorf("worker exceeded its one automatic recovery: request %d", request)
			http.Error(w, "unexpected request", http.StatusBadRequest)
		}
	}))
	endpoint.EnableHTTP2 = true
	endpoint.StartTLS()
	t.Cleanup(endpoint.Close)
	if installRoot {
		roots := x509.NewCertPool()
		roots.AddCert(endpoint.Certificate())
		x509.SetFallbackRoots(roots)
	}

	e, thread := newAccountingEngine(t, endpoint.URL)
	useEngineBackoffClock(t, e)
	turn := plantUnfinishedTurn(t, e, thread.ID, "Inspect the entries and retain the evidence.")
	reg := accountingRegistry(t, e, turn)
	inspection := &workerStreamInspection{}
	sub := e.Subscribe(thread.ID)
	defer sub.Close()
	var toolProgress *Subscription
	if scenario.partialTool {
		toolProgress = e.Subscribe(thread.ID)
		defer toolProgress.Close()
	}
	worker, err := reg.Spawn(t.Context(), "inspector", "Inspect the entries and retain the evidence.", reg.WorkerConfiguration().ModelBuilder, inspection)
	if err != nil {
		t.Fatal(err)
	}
	failed := waitLive(t, sub, "delta", 5*time.Second)
	if failed.AgentID != worker.ID || failed.MessageID == "" || failed.Text != incompleteInspectionAnswer {
		t.Fatalf("partial output did not reach the live subscriber before the reset: %+v", failed)
	}
	if toolProgress != nil {
		fragment := waitLive(t, toolProgress, "tool_call_delta", 5*time.Second)
		if fragment.ToolCallID == priorInspectionCall {
			fragment = waitLive(t, toolProgress, "tool_call_delta", 5*time.Second)
		}
		if fragment.AgentID != worker.ID || fragment.MessageID != failed.MessageID || fragment.ToolCallID != incompleteInspectionCall {
			t.Fatalf("the HTTP reset did not follow a real partial tool call: %+v", fragment)
		}
	}
	close(abortFirst)

	if scenario.repeatReset {
		next := waitLive(t, sub, "delta", 5*time.Second)
		if next.AgentID != worker.ID || next.MessageID == "" || next.MessageID == failed.MessageID || next.Text != incompleteInspectionAnswer {
			t.Fatalf("replacement output did not independently reach the live subscriber: %+v", next)
		}
		close(abortReplacement)
	} else if scenario.stopBeforeHeaders {
		awaitAccounting(t, replacementDispatched)
		worker.Cancel()
		awaitAccounting(t, replacementCancelled)
	}

	awaitAccounting(t, worker.Done())
	answer, runErr, done := worker.Result()
	wantRequests := int32(3)
	if scenario.partialTool {
		wantRequests = 2
	}
	if !done || requests.Load() != wantRequests || inspection.calls.Load() != 1 {
		t.Fatalf("worker changed the authorized attempt count or replayed a tool: done=%v requests=%d want=%d executions=%d error=%v",
			done, requests.Load(), wantRequests, inspection.calls.Load(), runErr)
	}
	switch {
	case scenario.stopBeforeHeaders:
		if runErr == nil || !strings.Contains(runErr.Error(), "swarm: agent "+worker.ID+" cancelled:") || answer != "" {
			t.Fatalf("Stop before replacement headers did not cancel the worker: finish=%q err=%v", answer, runErr)
		}
	case scenario.repeatReset || scenario.partialTool:
		if runErr == nil || !strings.Contains(runErr.Error(), "INTERNAL_ERROR; received from peer") || answer != "" {
			t.Fatalf("worker did not terminate with the actual reset cause: finish=%q err=%v", answer, runErr)
		}
	default:
		if runErr != nil || answer != recoveredInspectionAnswer {
			t.Fatalf("replacement generation did not finish the original worker: finish=%q err=%v", answer, runErr)
		}
	}

	calls, err := e.store.ListLLMCalls(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != int(wantRequests) || calls[0].Err != "" || !strings.Contains(calls[1].Err, "INTERNAL_ERROR; received from peer") ||
		!strings.Contains(calls[1].Err, "received_bytes=") ||
		calls[1].OutputChars < len(incompleteInspectionThought)+len(incompleteInspectionAnswer) ||
		!scenario.partialTool && (calls[2].Err != "") != (scenario.repeatReset || scenario.stopBeforeHeaders) {
		t.Fatalf("Trace lost a real model attempt or classified partial output as a header failure: %+v", calls)
	}
	for _, call := range calls {
		if call.AgentID != worker.ID || call.WorkerGeneration != 1 {
			t.Fatalf("automatic model recovery changed the worker invocation: %+v", call)
		}
	}

	events, err := e.store.ListTurnEvents(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertWorkerHTTP2RecoveryEvents(t, events, worker.ID, failed.MessageID, scenario)
}

func requireOneInspectionReceipt(t *testing.T, messages []*schema.Message) {
	t.Helper()
	receipts, assistantCalls := 0, 0
	for _, message := range messages {
		if message == nil {
			continue
		}
		if message.Role == schema.Tool && message.ToolCallID == priorInspectionCall && message.Content == priorInspectionResult {
			receipts++
		}
		for _, call := range message.ToolCalls {
			if call.ID == priorInspectionCall && call.Function.Name == "inspect_entry" {
				assistantCalls++
			}
		}
		if strings.Contains(message.Content, incompleteInspectionAnswer) || strings.Contains(message.ReasoningContent, incompleteInspectionThought) {
			t.Error("the interrupted model output entered the replacement request")
		}
	}
	if receipts != 1 || assistantCalls != 1 {
		t.Errorf("request did not preserve the original tool call and result exactly once: calls=%d receipts=%d", assistantCalls, receipts)
	}
}

func abortHTTP2WorkerStream(t *testing.T, w http.ResponseWriter, r *http.Request, abort <-chan struct{}, partialTool bool) {
	t.Helper()
	w.Header().Set("Content-Type", "text/event-stream")
	deltas := []map[string]any{
		{"role": "assistant", "reasoning_content": incompleteInspectionThought},
		{"content": incompleteInspectionAnswer},
	}
	if partialTool {
		deltas = append(deltas, map[string]any{"tool_calls": []any{
			map[string]any{"index": 0, "id": incompleteInspectionCall, "type": "function", "function": map[string]any{"name": "inspect_entry", "arguments": "{"}},
		}})
	}
	for _, delta := range deltas {
		body, err := json.Marshal(map[string]any{"id": "worker-h2-fixture", "choices": []any{
			map[string]any{"index": 0, "delta": delta, "finish_reason": nil},
		}})
		if err != nil {
			t.Error(err)
			return
		}
		if _, err := fmt.Fprintf(w, "data: %s\n\n", body); err != nil {
			t.Error(err)
			return
		}
	}
	w.(http.Flusher).Flush()
	select {
	case <-abort:
		// net/http emits an actual HTTP/2 RST_STREAM with INTERNAL_ERROR.
		panic(http.ErrAbortHandler)
	case <-r.Context().Done():
	}
}

func assertWorkerHTTP2RecoveryEvents(t *testing.T, events []store.Event, workerID, failedID string, scenario workerResetScenario) {
	t.Helper()
	var starts []store.Event
	var interrupted, recovered, completed, finished int
	var partialThought, partialAnswer bool
	var interruptionSeq, recoverySeq int64
	for _, event := range events {
		if event.AgentID != workerID {
			continue
		}
		switch event.Kind {
		case "tool_call", "tool_result":
			if event.ToolCallID == incompleteInspectionCall {
				t.Fatalf("incomplete tool arguments entered the actual executor: %+v", event)
			}
		case "reasoning":
			partialThought = partialThought || event.MessageID == failedID && event.Text == incompleteInspectionThought
		case "agent_message":
			partialAnswer = partialAnswer || event.MessageID == failedID && event.Text == incompleteInspectionAnswer
		case "generation_started":
			starts = append(starts, event)
			if event.WorkerGeneration != 1 || event.MessageID == "" {
				t.Fatalf("model attempt changed worker generation or lost output identity: %+v", event)
			}
		case "generation_interrupted":
			interrupted++
			var body swarm.GenerationInterruption
			if err := json.Unmarshal([]byte(event.Text), &body); err != nil {
				t.Fatalf("invalid generation interruption: %+v, %v", event, err)
			}
			if interrupted == 2 && scenario.stopBeforeHeaders {
				if body.Reason != "cancelled" || body.Recovery != "none" {
					t.Fatalf("replacement cancellation did not retain the user Stop: %+v", event)
				}
				continue
			}
			if body.Reason != "model_error" || !strings.Contains(body.Detail, "INTERNAL_ERROR; received from peer") {
				t.Fatalf("interruption lost the HTTP/2 cause: %+v", event)
			}
			if interrupted == 1 {
				if event.MessageID != failedID {
					t.Fatalf("interruption was not bound to its partial live output: %+v", event)
				}
				interruptionSeq = event.Seq
			} else if !scenario.repeatReset || body.Recovery != "none" {
				t.Fatalf("exhausted worker published a further recovery promise: %+v", event)
			}
		case "generation_recovered":
			recovered++
			var body swarm.GenerationInterruption
			if err := json.Unmarshal([]byte(event.Text), &body); err != nil || body.Recovery != "recovered" || event.MessageID != failedID {
				t.Fatalf("recovery settled the wrong interrupted output: %+v, %v", event, err)
			}
			recoverySeq = event.Seq
		case "generation_completed":
			completed++
		case "finished":
			finished++
			if (event.Err != "") != (scenario.repeatReset || scenario.stopBeforeHeaders || scenario.partialTool) {
				t.Fatalf("worker terminal event disagreed with its actual replacement: %+v", event)
			}
		}
	}
	if !partialThought || !partialAnswer {
		t.Fatal("durable history lost the interrupted output's partial thought or answer")
	}
	wantStarts, wantInterrupted, wantCompleted, wantRecovered := 3, 1, 2, 1
	if scenario.repeatReset || scenario.stopBeforeHeaders {
		wantInterrupted, wantCompleted = 2, 1
	}
	if scenario.stopBeforeHeaders {
		wantRecovered = 0
	}
	if scenario.partialTool {
		wantStarts, wantCompleted, wantRecovered = 2, 1, 0
	}
	if len(starts) != wantStarts || starts[1].MessageID != failedID || starts[0].MessageID == failedID ||
		interrupted != wantInterrupted || recovered != wantRecovered || completed != wantCompleted || finished != 1 ||
		interruptionSeq <= starts[1].Seq {
		t.Fatalf("inconsistent generation lifecycle: starts=%+v interruptions=%d completed=%d recovered=%d finished=%d interruption_seq=%d",
			starts, interrupted, completed, recovered, finished, interruptionSeq)
	}
	if wantStarts == 3 && (starts[2].MessageID == failedID || starts[2].MessageID == starts[0].MessageID ||
		starts[2].Seq <= interruptionSeq || wantRecovered > 0 && recoverySeq <= starts[2].Seq) {
		t.Fatalf("replacement did not preserve distinct, ordered outputs: starts=%+v interruption_seq=%d recovery_seq=%d",
			starts, interruptionSeq, recoverySeq)
	}
}
