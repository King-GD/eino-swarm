package engine

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestGatewayStreamLossDoesNotReplayObservedHostedWork(t *testing.T) {
	const requestID = "0123456789abcdef0123456789abcdef"
	const foreignID = "fedcba9876543210fedcba9876543210"
	const answer = "The fixture is available."
	const interrupted = "the gateway response was interrupted after a hosted tool started"
	for _, tc := range []struct {
		name, receiptID, receiptStatus, tail, traceCause, publicCause string
		goal                                                          bool
	}{
		{name: "known running", receiptID: requestID, receiptStatus: "started", traceCause: "unexpected EOF"},
		{name: "known completed", receiptID: requestID, receiptStatus: "completed", traceCause: "unexpected EOF"},
		{name: "known failed then malformed response", receiptID: requestID, receiptStatus: "failed",
			tail: "data: {\"type\":true}\n\n", traceCause: "cannot unmarshal"},
		{name: "known completed then explicit server error", receiptID: requestID, receiptStatus: "completed",
			tail:       "data: " + `{"type":"response.failed","response":{"status":"failed","error":{"code":"server_error","message":"unexpected EOF from upstream"}}}` + "\n\n",
			traceCause: "unexpected EOF from upstream", publicCause: "model API request failed: unexpected EOF from upstream"},
		{name: "context limit after hosted work does not compact or continue the goal", receiptID: requestID, receiptStatus: "completed",
			tail:       "data: " + `{"type":"response.failed","response":{"status":"failed","error":{"code":"context_length_exceeded","message":"context length exceeded"}}}` + "\n\n",
			traceCause: "context length exceeded", publicCause: "model API request failed: context length exceeded", goal: true},
		{name: "remote iteration limit does not resume the local manager", receiptID: requestID, receiptStatus: "completed",
			tail:       "data: " + `{"type":"response.failed","response":{"status":"failed","error":{"code":"server_error","message":"child exceeds max iterations"}}}` + "\n\n",
			traceCause: "child exceeds max iterations", publicCause: "model API request failed: child exceeds max iterations"},
		{name: "unrelated request can recover", receiptID: foreignID},
		{name: "absence of a receipt can recover"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests atomic.Int32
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
				if replyNoScheduleClaimsResponsesFixture(t, w, body.Input, body.Stream, strings.Trim(string(body.ToolChoice), "\"")) {
					return
				}
				if r.Method != http.MethodPost || r.URL.Path != "/client/desktop/v1/responses" ||
					!body.Stream || body.ToolEvents.Version != "2" {
					t.Errorf("wrong negotiated manager request: %s %s stream=%t v=%q", r.Method, r.URL.Path, body.Stream, body.ToolEvents.Version)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				if requests.Add(1) > 1 {
					w.Header().Set("X-Request-ID", foreignID)
					fmt.Fprintf(w, "data: "+`{"type":"response.completed","response":{"id":"second","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":%q}]}]}}`+"\n\n", answer)
					return
				}
				w.Header().Set("X-Request-ID", requestID)
				fmt.Fprint(w, "data: "+`{"type":"response.reasoning_summary_text.delta","delta":"Reading the fixture."}`+"\n\n")
				if tc.receiptID != "" {
					writeTool := func(status string) {
						fmt.Fprintf(w, "event: aigateway.tool\ndata: "+`{"type":"aigateway.tool","version":"2","request_id":%q,"kind":"lifecycle","call_id":"fixture-call","tool_name":"inventory_lookup","status":%q}`+"\n\n", tc.receiptID, status)
					}
					writeTool("started")
					if tc.receiptStatus != "" && tc.receiptStatus != "started" {
						writeTool(tc.receiptStatus)
					}
				}
				fmt.Fprint(w, tc.tail)
				w.(http.Flusher).Flush()
			}))
			t.Cleanup(remote.Close)
			e := newTestEngineAt(t, t.TempDir())
			e.cfg.Product.Mode = config.ProductModeFOFA
			e.cfg.Swarm.AutoTitle, e.cfg.Swarm.ComposerPredictions = false, false
			e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview, e.cfg.Memory.AutoDream = false, false, false
			useEngineBackoffClock(t, e)
			source, err := provider.NewAccountSource("gateway:replay-fixture", "Gateway fixture", remote.URL+"/client/desktop/v1", "fixture-only-token", provider.Catalog{Names: []string{"conversation"}})
			if err != nil {
				t.Fatal(err)
			}
			source.SetModelPolicy(false, map[string]string{"conversation": "conversation"})
			source.SetCatalogGroup("third_party")
			source.SetCapabilities(&provider.SourceCapabilities{Authorized: true, Available: true,
				Capabilities: map[string]provider.RoleCapability{
					"conversation": {Supported: true, Available: true, Endpoints: []string{config.APIModeResponses}, ToolEventsVersion: "2"},
				}})
			e.pool.SetAccountSource(source)
			thread, err := e.CreateThread("Inventory fixture", "", "")
			if err != nil {
				t.Fatal(err)
			}
			if tc.goal {
				if err := e.SetThreadGoal(thread.ID, "Summarize the fixture when it is available."); err != nil {
					t.Fatal(err)
				}
			}
			turn, err := e.StartTurn(thread.ID, "Summarize the fixture.")
			if err != nil {
				t.Fatal(err)
			}
			got := waitForTurn(t, e, turn.ID)
			waitSettled(t, e, thread.ID)
			events, err := e.Store().ListTurnEvents(turn.ID)
			if err != nil {
				t.Fatal(err)
			}
			var receiptStatus string
			retries := 0
			for _, ev := range events {
				switch ev.Kind {
				case KindBuiltinTool:
					var receipt provider.GatewayToolLifecycle
					if err := json.Unmarshal([]byte(ev.Text), &receipt); err != nil || receipt.RequestID != requestID {
						t.Fatalf("unbound receipt: %s", ev.Text)
					}
					receiptStatus = receipt.Status
				case KindModelRetry:
					retries++
				case swarm.NotifyToolCall.String(), swarm.NotifyToolResult.String(), KindMaxIterations:
					t.Errorf("hosted work entered the local executor: %s", ev.Kind)
				}
			}
			calls, err := e.Store().ListLLMCalls(turn.ID)
			if err != nil {
				t.Fatal(err)
			}
			var managerCalls []store.LLMCall
			for _, call := range calls {
				if call.AgentID == swarm.DefaultManagerID {
					managerCalls = append(managerCalls, call)
				}
			}
			if tc.traceCause == "" {
				if got.Status != store.TurnDone || got.Final != answer || requests.Load() != 2 ||
					len(managerCalls) != 2 || retries != 1 || receiptStatus != "" {
					t.Fatalf("ordinary recovery was lost: status=%s final=%q requests=%d calls=%d retries=%d receipt=%q err=%q",
						got.Status, got.Final, requests.Load(), len(managerCalls), retries, receiptStatus, got.Error)
				}
				return
			}
			wantError := tc.publicCause
			if wantError == "" {
				wantError = interrupted
			}
			if got.Status != store.TurnError || got.Final != "" || got.Error != wantError ||
				requests.Load() != 1 || retries != 0 || receiptStatus != tc.receiptStatus {
				t.Fatalf("interrupted hosted request was replayed or lost: status=%s final=%q requests=%d retries=%d receipt=%q err=%q",
					got.Status, got.Final, requests.Load(), retries, receiptStatus, got.Error)
			}
			if len(managerCalls) != 1 || !strings.Contains(managerCalls[0].Err, tc.traceCause) || !strings.Contains(managerCalls[0].Err, "request_id="+requestID) {
				t.Fatalf("Trace lost the actual interruption cause or request identity: %+v", managerCalls)
			}
			if tc.goal {
				thread, err := e.Store().GetThread(thread.ID)
				if err != nil || !thread.GoalBlocked || thread.GoalAutoTurns != 0 {
					t.Fatalf("failed hosted work did not block automatic goal pursuit: %+v err=%v", thread, err)
				}
			}
		})
	}
}
