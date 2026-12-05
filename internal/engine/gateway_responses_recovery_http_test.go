package engine

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestGatewayResponsesRecoveryRespectsAdmissionAndKeepsSettledTools(t *testing.T) {
	const settledID = "settled-write"
	const finalAnswer = "The receipt is saved."
	const preflightMessage = "response state storage is unavailable"
	const commitMessage = "Response storage is temporarily unavailable. The gateway could not save this reply for follow-up."
	type rejectedAttempt struct {
		RequestID  string `json:"request_id"`
		HTTPStatus int    `json:"http_status"`
		Code       string `json:"code"`
		Phase      string `json:"phase"`
		Action     string `json:"action"`
	}
	for _, tc := range []struct {
		name, code, message     string
		action, status          string
		streamError, repeat     bool
		wantRequests, wantCalls int
	}{
		{"preflight state unavailable", "response_state_unavailable", preflightMessage, "full_history_without_store", store.TurnDone, false, false, 3, 2},
		{"pinned route unavailable", "provider_unavailable", "no healthy provider can serve this model", "full_history", store.TurnDone, false, false, 3, 2},
		{"pinned and unpinned route refusals", "provider_unavailable", "no healthy provider can serve this model", "full_history", store.TurnError, false, true, 5, 4},
		{"preflight fallback refused", "response_state_unavailable", preflightMessage, "full_history_without_store", store.TurnError, false, true, 3, 2},
		{"committed output and JSON refusal", "response_state_unavailable", commitMessage, "stop", store.TurnError, false, true, 2, 2},
		{"committed output and SSE failure", "response_state_unavailable", commitMessage, "stop", store.TurnError, true, true, 2, 2},
		{"unknown storage phase", "response_state_unavailable", "state unavailable", "stop", store.TurnError, false, true, 2, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			type request struct {
				Store      bool            `json:"store"`
				Previous   string          `json:"previous_response_id"`
				Input      json.RawMessage `json:"input"`
				Stream     bool            `json:"stream"`
				ToolChoice string          `json:"tool_choice"`
			}
			var mu sync.Mutex
			var requests []request
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var in request
				if r.Method != http.MethodPost || r.URL.Path != "/client/models/v1/gateway/responses" || json.NewDecoder(r.Body).Decode(&in) != nil {
					t.Error("unexpected model request")
					http.Error(w, "unexpected model request", http.StatusBadRequest)
					return
				}
				if replyNoScheduleClaimsResponsesFixture(t, w, in.Input, in.Stream, in.ToolChoice) {
					return
				}
				if !in.Stream {
					t.Error("manager must use the streaming Responses adapter")
				}
				mu.Lock()
				requests = append(requests, in)
				attempt := len(requests)
				mu.Unlock()
				w.Header().Set("X-Request-ID", fmt.Sprintf("%032x", attempt))
				if attempt >= 2 && (attempt == 2 || tc.repeat) {
					if tc.streamError {
						w.Header().Set("Content-Type", "text/event-stream")
						fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"Unconfirmed output.\"}\n\n")
						fmt.Fprintf(w, "event: error\ndata: {\"type\":\"error\",\"code\":%q,\"message\":%q}\n\n", tc.code, tc.message)
					} else {
						w.Header().Set("Content-Type", "application/json")
						w.WriteHeader(http.StatusServiceUnavailable)
						fmt.Fprintf(w, "{\"error\":{\"code\":%q,\"message\":%q}}", tc.code, tc.message)
					}
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				w.Header().Set("X-AIGateway-Responses-Mode", "native")
				w.Header().Set("X-AIGateway-Responses-Developer-History", "1")
				if attempt == 1 {
					fmt.Fprint(w, "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_settled\",\"status\":\"completed\",\"output\":[{\"type\":\"function_call\",\"call_id\":\"settled-write\",\"name\":\"write\",\"arguments\":\"{\\\"file_path\\\":\\\"receipt.txt\\\",\\\"content\\\":\\\"verified\\\"}\"}]}}\n\n")
					return
				}
				fmt.Fprintf(w, "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_finished\",\"status\":\"completed\",\"output\":[{\"type\":\"message\",\"role\":\"assistant\",\"content\":[{\"type\":\"output_text\",\"text\":%q}]}],\"usage\":{\"input_tokens\":140,\"output_tokens\":5,\"total_tokens\":145}}}\n\n", finalAnswer)
			}))
			t.Cleanup(upstream.Close)
			e, thread := gatewayResponsesFixtureEngine(t, upstream.URL)
			const userText = "Save the requested receipt."
			turn, err := e.StartTurn(thread.ID, userText)
			if err != nil {
				t.Fatal(err)
			}
			finished := waitForTurn(t, e, turn.ID)
			waitSettled(t, e, thread.ID)
			mu.Lock()
			sent := append([]request(nil), requests...)
			mu.Unlock()
			t.Logf("same-turn state=%s manager HTTP attempts=%d", finished.Status, len(sent))
			if finished.Status != tc.status || len(sent) != tc.wantRequests {
				t.Errorf("state=%s %q, manager requests=%d, want %s with %d requests", finished.Status, finished.Error, len(sent), tc.status, tc.wantRequests)
			}
			if (tc.status == store.TurnDone && finished.Final != finalAnswer) || (tc.status == store.TurnError && finished.Final != "") {
				t.Errorf("unexpected final answer after the storage decision: %q", finished.Final)
			}
			if len(sent) < 2 || !sent[0].Store || !sent[1].Store ||
				sent[1].Previous != "resp_settled" || !strings.Contains(string(sent[1].Input), `"type":"function_call_output"`) ||
				strings.Contains(string(sent[1].Input), userText) {
				t.Fatalf("the fixture did not fail an admitted continuation after a settled tool: %+v", sent)
			}
			for _, rebuild := range sent[2:] {
				input := string(rebuild.Input)
				if rebuild.Previous != "" || rebuild.Store != (tc.action == "full_history") || !strings.Contains(input, userText) ||
					strings.Count(input, `"type":"function_call_output"`) != 1 || strings.Count(input, `"type":"function_call"`) != 1 {
					t.Errorf("full-history attempt must preserve one settled call and receipt: %+v", rebuild)
				}
			}
			if body, err := os.ReadFile(filepath.Join(e.WorkspaceDir(thread.ID), "receipt.txt")); err != nil || string(body) != "verified" {
				t.Errorf("settled tool artifact changed: %q (%v)", body, err)
			}
			events, err := e.Store().ListTurnEvents(turn.ID)
			if err != nil {
				t.Fatal(err)
			}
			var attempts []rejectedAttempt
			toolResults := 0
			for _, event := range events {
				switch event.Kind {
				case swarm.NotifyToolResult.String():
					if event.ToolCallID == settledID {
						toolResults++
					}
				case KindModelAttemptRejected:
					var payload rejectedAttempt
					if err := json.Unmarshal([]byte(event.Text), &payload); err != nil || event.AgentID != "manager" {
						t.Fatalf("invalid attempt diagnostic: %+v (%v)", event, err)
					}
					attempts = append(attempts, payload)
				case KindModelRetry:
					t.Errorf("a storage outcome used the generic model retry budget: %s", event.Text)
				}
			}
			if toolResults != 1 {
				t.Errorf("settled tool receipts=%d, want one", toolResults)
			}
			phase, status := "preflight", http.StatusServiceUnavailable
			if tc.action == "stop" {
				phase = "unknown"
				if tc.message == commitMessage {
					phase = "response_commit"
				}
			}
			if tc.streamError {
				status = http.StatusOK
			}
			expected := []rejectedAttempt{{fmt.Sprintf("%032x", 2), status, tc.code, phase, tc.action}}
			var waits []time.Duration
			if tc.wantRequests >= 3 && tc.repeat {
				afterRebuild := "stop"
				if tc.code == "provider_unavailable" {
					afterRebuild = "return_refusal"
					waits = []time.Duration{5 * time.Second, 10 * time.Second}
				}
				for id := 3; id <= tc.wantRequests; id++ {
					expected = append(expected, rejectedAttempt{fmt.Sprintf("%032x", id), http.StatusServiceUnavailable, tc.code, "preflight", afterRebuild})
				}
			}
			if !reflect.DeepEqual(attempts, expected) {
				t.Errorf("Trace recorded refusals %+v, want all actual wire refusals %+v", attempts, expected)
			}
			assertFixtureBackoffWaits(t, e, waits...)
			var modelCalls int
			var usage int
			calls, err := e.Store().ListLLMCalls(turn.ID)
			if err != nil {
				t.Fatal(err)
			}
			for _, call := range calls {
				if call.AgentID == "manager" {
					modelCalls++
					usage += call.TotalTokens
				}
			}
			if modelCalls != tc.wantCalls || (tc.status == store.TurnDone && usage != 145) {
				t.Errorf("logical model calls=%d tokens=%d, want %d logical calls and one reported usage", modelCalls, usage, tc.wantCalls)
			}
		})
	}
}
