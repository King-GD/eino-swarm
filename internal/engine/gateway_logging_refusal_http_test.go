package engine

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/schema"
)

// A logging error can arrive after the Gateway has sent work upstream.
// The original tool result and the failed request should settle this turn.
func TestGatewayLoggingRefusalStopsWithoutRepeatingTheRequest(t *testing.T) {
	const callID = "settled-catalog-write"
	const toolArgs = `{"file_path":"receipt.txt","content":"verified"}`
	const loggingRefusal = "request logging is temporarily unavailable"
	const edge = "/client/models/v1/gateway"
	for _, tt := range []struct {
		name, mode, path string
		sse              bool
	}{
		{"chat-completions", config.APIModeChatCompletions, "chat/completions", false},
		{"responses", config.APIModeResponses, "responses", false},
		{"responses-stream-error", config.APIModeResponses, "responses", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var requests atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var input struct {
					Messages   []*schema.Message `json:"messages"`
					Input      json.RawMessage   `json:"input"`
					Stream     bool              `json:"stream"`
					Tools      []any             `json:"tools"`
					ToolChoice string            `json:"tool_choice"`
				}
				if r.Method != http.MethodPost || r.URL.Path != edge+"/"+tt.path || json.NewDecoder(r.Body).Decode(&input) != nil {
					t.Error("unexpected offline Gateway request shape")
					http.Error(w, "invalid fixture request", http.StatusBadRequest)
					return
				}
				if tt.mode == config.APIModeResponses && replyNoScheduleClaimsResponsesFixture(t, w, input.Input, input.Stream, input.ToolChoice) ||
					len(input.Messages) > 0 && replyNoScheduleClaimsFixture(t, w, input.Messages[0].Content, input.Stream, len(input.Tools)) {
					return
				}
				attempt := requests.Add(1)
				w.Header().Set("X-Request-ID", fmt.Sprintf("%032x", attempt))
				if attempt == 1 {
					if tt.mode == config.APIModeChatCompletions {
						writeContextFlowReply(w, input.Stream, map[string]any{"tool_calls": []any{map[string]any{
							"index": 0, "id": callID, "type": "function", "function": map[string]any{"name": "write", "arguments": toolArgs},
						}}}, "tool_calls")
					} else {
						w.Header().Set("Content-Type", "text/event-stream")
						w.Header().Set("X-AIGateway-Responses-Mode", "native")
						w.Header().Set("X-AIGateway-Responses-Developer-History", "1")
						fmt.Fprintf(w, "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_settled\",\"status\":\"completed\",\"output\":[{\"type\":\"function_call\",\"call_id\":%q,\"name\":\"write\",\"arguments\":%q}]}}\n\n", callID, toolArgs)
					}
					return
				}
				if tt.sse {
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"Unsettled response.\"}\n\n")
					fmt.Fprintf(w, "event: error\ndata: {\"type\":\"error\",\"code\":\"logging_unavailable\",\"message\":%q}\n\n", loggingRefusal)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusServiceUnavailable)
				fmt.Fprintf(w, `{"error":{"code":"logging_unavailable","message":%q}}`, loggingRefusal)
			}))
			t.Cleanup(upstream.Close)
			e, thread := gatewayLoggingRefusalFixture(t, upstream.URL+edge, tt.mode)
			turn, err := e.StartTurn(thread.ID, "Save the requested receipt.")
			if err != nil {
				t.Fatal(err)
			}
			finished := waitForTurn(t, e, turn.ID)
			waitSettled(t, e, thread.ID)
			t.Logf("model requests=%d, final turn status=%s", requests.Load(), finished.Status)
			if requests.Load() != 2 || finished.Status != store.TurnError || finished.Final != "" || !strings.Contains(finished.Error, loggingRefusal) {
				t.Errorf("ambiguous logging refusal changed the request or answer: requests=%d, status=%s, error=%q", requests.Load(), finished.Status, finished.Error)
			}
			if payload, err := os.ReadFile(filepath.Join(e.WorkspaceDir(thread.ID), "receipt.txt")); err != nil || string(payload) != "verified" {
				t.Fatalf("the settled tool's artifact was lost: %q, %v", payload, err)
			}
			events, err := e.Store().ListTurnEvents(turn.ID)
			if err != nil {
				t.Fatal(err)
			}
			var toolResults, refusals int
			for _, event := range events {
				switch event.Kind {
				case swarm.NotifyToolResult.String():
					if event.ToolCallID == callID {
						toolResults++
					}
				case KindModelRetry, KindModelBackoff:
					t.Errorf("the logging refusal reused another recovery budget: %s", event.Kind)
				case KindModelAttemptRejected:
					refusals++
					var diagnostic struct {
						RequestID  string `json:"request_id"`
						HTTPStatus int    `json:"http_status"`
						Code       string `json:"code"`
						Phase      string `json:"phase"`
						Action     string `json:"action"`
					}
					wantStatus := http.StatusServiceUnavailable
					if tt.sse {
						wantStatus = http.StatusOK
					}
					if err := json.Unmarshal([]byte(event.Text), &diagnostic); err != nil || diagnostic.RequestID != fmt.Sprintf("%032x", 2) ||
						diagnostic.HTTPStatus != wantStatus || diagnostic.Code != "logging_unavailable" || diagnostic.Phase != "unknown" || diagnostic.Action != "stop" {
						t.Errorf("expected the original refusal with its safe request ID and unknown phase: %+v (%v)", diagnostic, err)
					}
				}
			}
			if toolResults != 1 || refusals != 1 {
				t.Errorf("settled tool receipts=%d, refusal diagnostics=%d, want one of each", toolResults, refusals)
			}
			calls, err := e.Store().ListLLMCalls(turn.ID)
			if err != nil {
				t.Fatal(err)
			}
			var managerCalls int
			for _, call := range calls {
				if call.AgentID == "manager" {
					managerCalls++
				}
			}
			if managerCalls != 2 {
				t.Errorf("recorded %d manager calls, want the two actual work requests", managerCalls)
			}
			assertFixtureBackoffWaits(t, e)
		})
	}
}

func gatewayLoggingRefusalFixture(t *testing.T, endpoint, mode string) (*Engine, *store.Thread) {
	t.Helper()
	e := newTestEngineAt(t, t.TempDir())
	e.cfg.Product.Mode = config.ProductModeLocal
	e.cfg.Swarm.AutoTitle, e.cfg.Swarm.ComposerPredictions = false, false
	e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview, e.cfg.Memory.AutoDream = false, false, false
	useEngineBackoffClock(t, e)
	const sourceID, modelName = "gateway:logging-fixture", "fixture-model"
	source, err := provider.NewAccountSource(sourceID, "Gateway logging fixture", endpoint, "fixture-key", provider.Catalog{Names: []string{modelName}})
	if err != nil {
		t.Fatal(err)
	}
	source.SetModelPolicy(true, map[string]string{"conversation": modelName})
	source.SetCatalogGroup("original")
	source.SetCapabilities(&provider.SourceCapabilities{Authorized: true, Available: true, Configurable: true,
		Capabilities: map[string]provider.RoleCapability{
			"conversation": {Supported: true, Available: true, Configurable: true, Endpoints: []string{mode}, ResponsesModes: []string{"native"}, ResponsesDeveloperHistory: 1},
		}})
	e.pool.SetLocalAccountSources([]*provider.AccountSource{source})
	thread, err := e.CreateThread("Gateway logging fixture", sourceID, "")
	if err != nil {
		t.Fatal(err)
	}
	return e, thread
}
