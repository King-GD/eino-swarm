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

func TestGatewayHostedMCPRemainsOnThePresetRoute(t *testing.T) {
	const (
		answer               = "The inventory contains two fixture records."
		failure              = `Hosted MCP tool "inventory_lookup" timed out (configured timeout: 700 ms).`
		requestID            = "0123456789abcdef0123456789abcdef"
		hostedTimeoutMessage = "a hosted tool did not finish before its deadline"
	)
	chatError := fmt.Sprintf(`{"error":{"type":"mcp_tool_unavailable","code":"mcp_tool_unavailable","message":%q}}`, failure)
	responseError := fmt.Sprintf(`{"type":"error","code":"server_error","message":%q}`, failure)
	responseFailed := fmt.Sprintf(`{"type":"response.failed","response":{"id":"fixture-response","status":"failed","error":{"code":"server_error","message":%q}}}`, failure)
	hostedTimeout := `data: {"type":"response.reasoning_summary_text.delta","delta":"Waiting for inventory results."}` + "\n\n"
	for _, state := range []struct{ call, name, status string }{
		{"fast", "inventory_lookup", "started"},
		{"slow", "inventory_review", "started"},
		{"fast", "inventory_lookup", "completed"},
		{"slow", "inventory_review", "failed"},
	} {
		hostedTimeout += fmt.Sprintf("event: aigateway.tool\ndata: "+`{"type":"aigateway.tool","version":"2","kind":"lifecycle","request_id":%q,"call_id":%q,"tool_name":%q,"status":%q}`+"\n\n",
			requestID, state.call, state.name, state.status)
	}
	hostedTimeout += fmt.Sprintf("event: response.failed\ndata: "+`{"type":"response.failed","response":{"status":"failed","output":[],"error":{"code":"hosted_tool_timeout","message":%q}}}`+"\n\n", hostedTimeoutMessage)

	for _, tc := range []struct {
		name, protocol, path string
		status               int
		failed, toolTimeout  bool
		wire                 string
	}{
		{
			name: "chat completes", protocol: config.APIModeChatCompletions, path: "chat/completions", status: http.StatusOK,
			wire: "data: {\"id\":\"fixture-chat\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"content\":" + fmt.Sprintf("%q", answer) + "},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n",
		},
		{
			name: "responses completes", protocol: config.APIModeResponses, path: "responses", status: http.StatusOK,
			wire: "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"fixture-response\",\"status\":\"completed\",\"output\":[{\"id\":\"fixture-answer\",\"type\":\"message\",\"role\":\"assistant\",\"content\":[{\"type\":\"output_text\",\"text\":" + fmt.Sprintf("%q", answer) + "}]}]}}\n\n",
		},
		{
			name: "chat fails before publishing output", protocol: config.APIModeChatCompletions, path: "chat/completions", status: http.StatusBadGateway, failed: true,
			wire: chatError,
		},
		{
			name: "chat fails after starting the stream", protocol: config.APIModeChatCompletions, path: "chat/completions", status: http.StatusOK, failed: true,
			wire: "data: " + chatError + "\n\n",
		},
		{
			name: "responses publishes an error before the failed terminal", protocol: config.APIModeResponses, path: "responses", status: http.StatusOK, failed: true,
			wire: "event: error\ndata: " + responseError + "\n\nevent: response.failed\ndata: " + responseFailed + "\n\n",
		},
		{
			name: "responses reports a hosted timeout after sibling completion", protocol: config.APIModeResponses, path: "responses",
			status: http.StatusOK, failed: true, toolTimeout: true, wire: hostedTimeout,
		},
		{
			name: "responses publishes only the failed terminal", protocol: config.APIModeResponses, path: "responses", status: http.StatusOK, failed: true,
			wire: "event: response.failed\ndata: " + responseFailed + "\n\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests atomic.Int32
			const route = "/client/desktop/v1"
			const token = "fixture-desktop-token"
			const model = "conversation"
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != route+"/"+tc.path || r.Header.Get("Authorization") != "Bearer "+token {
					t.Errorf("wrong preset route or account credential: %s %s", r.Method, r.URL.Path)
					http.NotFound(w, r)
					return
				}
				var body struct {
					Model      string `json:"model"`
					Stream     bool   `json:"stream"`
					Messages   []struct{ Content string }
					Input      json.RawMessage `json:"input"`
					Tools      []struct{ Type string }
					ToolChoice json.RawMessage `json:"tool_choice"`
					ToolEvents json.RawMessage `json:"tool_events"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("invalid request shape: %v", err)
					http.Error(w, "invalid request", http.StatusBadRequest)
					return
				}
				if (tc.protocol == config.APIModeResponses && replyNoScheduleClaimsResponsesFixture(t, w, body.Input, body.Stream, strings.Trim(string(body.ToolChoice), "\""))) ||
					(len(body.Messages) > 0 && replyNoScheduleClaimsFixture(t, w, body.Messages[0].Content, body.Stream, len(body.Tools))) {
					return
				}
				requests.Add(1)
				if body.Model != model || !body.Stream || string(body.ToolChoice) == `"none"` || (len(body.ToolEvents) != 0) != tc.toolTimeout {
					t.Errorf("unexpected hosted MCP admission: model=%q stream=%t choice=%s events=%s", body.Model, body.Stream, body.ToolChoice, body.ToolEvents)
				}
				if len(body.Tools) == 0 {
					t.Error("manager lost its client tools on the preset route")
				}
				for _, tool := range body.Tools {
					if tool.Type != "function" {
						t.Errorf("client sent a hosted tool declaration instead of relying on Gateway grants: %q", tool.Type)
					}
				}
				w.Header().Set("X-Request-ID", requestID)
				if tc.status == http.StatusOK {
					w.Header().Set("Content-Type", "text/event-stream")
				} else {
					w.Header().Set("Content-Type", "application/json")
				}
				w.WriteHeader(tc.status)
				_, _ = fmt.Fprint(w, tc.wire)
			}))
			t.Cleanup(upstream.Close)

			e := newTestEngineAt(t, t.TempDir())
			e.cfg.Product.Mode = config.ProductModeFOFA
			e.cfg.Swarm.AutoTitle, e.cfg.Swarm.ComposerPredictions = false, false
			e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview, e.cfg.Memory.AutoDream = false, false, false
			useEngineBackoffClock(t, e)
			const sourceID = "gateway:managed-mcp-fixture"
			source, err := provider.NewAccountSource(sourceID, "Managed fixture", upstream.URL+route, token, provider.Catalog{Names: []string{model}})
			if err != nil {
				t.Fatal(err)
			}
			source.SetModelPolicy(false, map[string]string{"conversation": model})
			source.SetCatalogGroup("third_party")
			toolEvents := ""
			if tc.toolTimeout {
				toolEvents = "2"
			}
			source.SetCapabilities(&provider.SourceCapabilities{Authorized: true, Available: true,
				Capabilities: map[string]provider.RoleCapability{
					"conversation": {Supported: true, Available: true, Endpoints: []string{tc.protocol}, ToolEventsVersion: toolEvents},
				}})
			e.pool.SetAccountSource(source)
			thread, err := e.CreateThread("Managed inventory fixture", "", "")
			if err != nil {
				t.Fatal(err)
			}
			turn, err := e.StartTurn(thread.ID, "Summarize the current inventory.")
			if err != nil {
				t.Fatal(err)
			}
			if turn.ProviderID != sourceID || turn.Model != model {
				t.Fatalf("turn did not bind the managed preset: provider=%s model=%s", turn.ProviderID, turn.Model)
			}
			got := waitForTurn(t, e, turn.ID)
			waitSettled(t, e, thread.ID)
			if tc.failed {
				want := failure
				if tc.toolTimeout {
					want = hostedTimeoutMessage
					if got.Error != want {
						t.Errorf("turn obscured the specific hosted timeout: %q", got.Error)
					}
				}
				if got.Status != store.TurnError || got.Final != "" || !strings.Contains(got.Error, want) {
					t.Errorf("hosted failure did not reach the turn: %+v", got)
				}
				if strings.Contains(got.Error, requestID) {
					t.Error("Gateway request identifier belongs in Trace")
				}
				calls, err := e.Store().ListLLMCalls(turn.ID)
				if err != nil {
					t.Fatal(err)
				}
				if len(calls) != 1 || !strings.Contains(calls[0].Err, want) || !strings.Contains(calls[0].Err, "request_id="+requestID) {
					t.Errorf("Trace did not correlate the hosted failure with the Gateway request: %+v", calls)
				}
			} else if got.Status != store.TurnDone || got.Final != answer {
				t.Errorf("hosted answer did not reach the turn: %+v", got)
			}
			if requests.Load() != 1 {
				t.Errorf("desktop made %d manager requests; replay can repeat billable MCP calls", requests.Load())
			}
			events, err := e.Store().ListTurnEvents(turn.ID)
			if err != nil {
				t.Fatal(err)
			}
			toolStates := map[string]string{}
			interrupted := 0
			for _, ev := range events {
				switch ev.Kind {
				case KindBuiltinTool:
					var activity provider.GatewayToolLifecycle
					if err := json.Unmarshal([]byte(ev.Text), &activity); err != nil || activity.RequestID != requestID {
						t.Errorf("uncorrelated hosted tool receipt: %+v, %v", activity, err)
					}
					toolStates[activity.CallID] = activity.Status
				case swarm.NotifyGenerationInterrupted.String():
					interrupted++
					if tc.toolTimeout {
						var interruption swarm.GenerationInterruption
						if err := json.Unmarshal([]byte(ev.Text), &interruption); err != nil ||
							interruption.Detail != hostedTimeoutMessage || interruption.Recovery != "none" {
							t.Errorf("hosted timeout generation notice: %+v, %v", interruption, err)
						}
					}
				case swarm.NotifyToolCall.String(), swarm.NotifyToolResult.String(), KindModelRetry, KindModelBackoff:
					t.Errorf("desktop executed or replayed Gateway work: %s", ev.Kind)
				}
			}
			if tc.toolTimeout && (len(toolStates) != 2 || toolStates["fast"] != "completed" || toolStates["slow"] != "failed") {
				t.Errorf("hosted failure lost the sibling tool receipts: %+v", toolStates)
			}
			if tc.toolTimeout && interrupted != 1 {
				t.Errorf("hosted failure should emit one generation interruption, got %d", interrupted)
			}
		})
	}
}
