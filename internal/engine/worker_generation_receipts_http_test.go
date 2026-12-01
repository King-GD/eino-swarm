package engine

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestResumedWorkerHTTPRejectionRetainsItsInvocationIdentity(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/chat/completions" {
			t.Error("worker did not use the configured model transport")
			http.NotFound(w, r)
			return
		}
		switch requests.Add(1) {
		case 1:
			writeAccountingStream(w, map[string]any{"role": "assistant", "content": "The check completed."}, "stop")
		case 2:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":{"message":"fixture rejected the model request","type":"invalid_request_error"}}`)
		default:
			t.Error("worker dispatched an unexpected extra request")
			http.Error(w, "unexpected request", http.StatusBadRequest)
		}
	}))
	t.Cleanup(server.Close)
	e, thread := newAccountingEngine(t, server.URL)
	turn := plantUnfinishedTurn(t, e, thread.ID, "Inspect the current evidence.")
	reg := accountingRegistry(t, e, turn)
	builder := reg.WorkerConfiguration().ModelBuilder
	worker, err := reg.Spawn(t.Context(), "inspector", "Inspect the current evidence.", builder)
	if err != nil {
		t.Fatal(err)
	}
	awaitAccounting(t, worker.Done())
	if _, runErr, finished := worker.Result(); !finished || runErr != nil {
		t.Fatalf("initial worker did not complete: finished=%v err=%v", finished, runErr)
	}

	resumed, err := reg.Resume(t.Context(), worker.ID, "Check the remaining evidence.", builder)
	if err != nil || resumed == nil || resumed.ID != worker.ID {
		t.Fatalf("worker did not resume under the same ID: %v", err)
	}
	awaitAccounting(t, resumed.Done())
	if _, runErr, finished := resumed.Result(); !finished || runErr == nil || requests.Load() != 2 {
		t.Fatalf("resumed failure did not come from the actual HTTP request: finished=%v err=%v requests=%d", finished, runErr, requests.Load())
	}

	calls, err := e.store.ListLLMCalls(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 || calls[0].AgentID != worker.ID || calls[1].AgentID != worker.ID ||
		calls[0].WorkerGeneration != 1 || calls[1].WorkerGeneration != 2 ||
		calls[0].Err != "" || calls[1].Err == "" {
		t.Fatalf("Trace did not account for both worker invocations: %+v", calls)
	}
	events, err := e.store.ListGenerationEvents(thread.ID)
	if err != nil {
		t.Fatal(err)
	}
	wantKinds := []string{"generation_started", "generation_completed", "generation_started", "generation_interrupted"}
	wantGenerations := []int{1, 1, 2, 2}
	if len(events) != len(wantKinds) {
		t.Fatalf("unexpected model lifecycle receipt count %d", len(events))
	}
	for i, event := range events {
		if event.AgentID != worker.ID || event.TurnID != turn.ID || event.Kind != wantKinds[i] ||
			event.WorkerGeneration != wantGenerations[i] || event.MessageID == "" {
			t.Errorf("receipt %d has kind %s, worker generation %d, want %s in worker generation %d",
				i, event.Kind, event.WorkerGeneration, wantKinds[i], wantGenerations[i])
		}
	}
	if events[0].MessageID != events[1].MessageID || events[2].MessageID != events[3].MessageID ||
		events[0].MessageID == events[2].MessageID {
		t.Fatal("worker invocation attribution changed the independent output IDs")
	}
}
