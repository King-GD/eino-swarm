package engine

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestGatewayToolLifecycleWhileModelStreamWaits(t *testing.T) {
	const requestID = "0123456789abcdef0123456789abcdef"
	const tool = "mcp_icp_query"
	const failureCode = "mcp_tool_timeout"
	const failureMessage = "The tool request timed out after 30 seconds."
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Input      json.RawMessage
			Stream     bool
			ToolEvents struct{ Version string } `json:"tool_events"`
			ToolChoice json.RawMessage          `json:"tool_choice"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("invalid request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if replyNoScheduleClaimsResponsesFixture(t, w, body.Input, body.Stream, string(body.ToolChoice)) {
			return
		}
		if r.URL.Path != "/client/desktop/v1/responses" || !body.Stream || body.ToolEvents.Version != "2" {
			t.Errorf("desktop did not opt in to negotiated v2: %s stream=%t v=%q", r.URL.Path, body.Stream, body.ToolEvents.Version)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("X-Request-ID", requestID)
		event := func(id string, status string) {
			fmt.Fprintf(w, "event: aigateway.tool\ndata: {\"type\":\"aigateway.tool\",\"version\":\"2\",\"request_id\":%q,\"kind\":\"lifecycle\",\"call_id\":%q,\"tool_name\":%q,\"status\":%q}\n\n", requestID, id, tool, status)
		}
		event("first", "started")
		event("second", "started")
		event("second", "completed")
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		fmt.Fprintf(w, "event: aigateway.tool\ndata: {\"type\":\"aigateway.tool\",\"version\":\"2\",\"request_id\":%q,\"kind\":\"lifecycle\",\"call_id\":\"first\",\"tool_name\":%q,\"status\":\"failed\",\"error_code\":%q,\"message\":%q}\n\n", requestID, tool, failureCode, failureMessage)
		fmt.Fprint(w, "event: response.incomplete\ndata: {\"type\":\"response.incomplete\",\"response\":{\"status\":\"incomplete\"}}\n\n")
	}))
	t.Cleanup(remote.Close)
	e := newTestEngineAt(t, t.TempDir())
	t.Cleanup(unblock)
	e.cfg.Product.Mode = config.ProductModeFOFA
	e.cfg.Swarm.AutoTitle, e.cfg.Swarm.ComposerPredictions = false, false
	e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview, e.cfg.Memory.AutoDream = false, false, false
	useEngineBackoffClock(t, e)
	source, err := provider.NewAccountSource("gateway:tool-events-fixture", "Tool fixture", remote.URL+"/client/desktop/v1", "fixture-only-token", provider.Catalog{Names: []string{"conversation"}})
	if err != nil {
		t.Fatal(err)
	}
	source.SetModelPolicy(false, map[string]string{"conversation": "conversation"})
	source.SetCatalogGroup("third_party")
	capabilities, err := provider.ParseCapabilities([]byte(`{"data":{"version":1,"model_roles_version":3,"sources":{"preset":{"authorized":true,"available":true,"capabilities":{"conversation":{"supported":true,"available":true,"endpoints":["responses"],"tool_events_version":"2"}}},"gateway":{"capabilities":{}}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	source.SetCapabilities(capabilities.Sources["preset"])
	e.pool.SetAccountSource(source)
	thread, err := e.CreateThread("Tool observation fixture", "", "")
	if err != nil {
		t.Fatal(err)
	}
	watch := e.Subscribe(thread.ID)
	defer watch.Close()
	turn, err := e.StartTurn(thread.ID, "Check the fixture record.")
	if err != nil {
		t.Fatal(err)
	}
	waitTool := func(id string, status string) {
		t.Helper()
		timeout := time.NewTimer(5 * time.Second)
		defer timeout.Stop()
		for {
			select {
			case ev := <-watch.C:
				if ev.Kind != KindBuiltinTool || ev.TurnID != turn.ID {
					continue
				}
				var payload struct {
					ID           string
					Status       string
					ToolName     string `json:"tool_name"`
					ErrorCode    string `json:"error_code"`
					ErrorMessage string `json:"error_message"`
				}
				if err := json.Unmarshal([]byte(ev.Text), &payload); err != nil || payload.ID != id || payload.Status != status || payload.ToolName != tool || ev.Seq <= 0 {
					t.Fatalf("wrong durable live receipt: %+v, %v", payload, err)
				}
				if status == "failed" && (payload.ErrorCode != failureCode || payload.ErrorMessage != failureMessage) {
					t.Fatalf("missing public tool diagnostic: %+v", payload)
				}
				return
			case <-timeout.C:
				t.Fatalf("missing live %s for %s", status, id)
			}
		}
	}
	waitTool("first", "started")
	waitTool("second", "started")
	waitTool("second", "completed")
	if got, err := e.store.GetTurn(turn.ID); err != nil || got.Status != store.TurnRunning {
		t.Fatalf("start was not observable during the blocked request: %+v err=%v", got, err)
	}
	unblock()
	waitTool("first", "failed")
	if got := waitForTurn(t, e, turn.ID); got.Status != store.TurnError {
		t.Fatalf("model terminal was lost: %+v", got)
	}
	waitSettled(t, e, thread.ID)
	calls, err := e.store.ListLLMCalls(turn.ID)
	if err != nil || len(calls) != 1 {
		t.Fatalf("tool receipts changed model call accounting: %d err=%v", len(calls), err)
	}
}
