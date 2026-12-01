package engine

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestReasoningOnlyFinalAfterWorkerCollectionOverResponses(t *testing.T) {
	for _, tc := range []struct {
		name         string
		emptyAgain   bool
		rejectRepair bool
		restart      bool
		reasoning    bool
		hostedItem   bool
		recoveryWant bool
	}{
		{name: "answer from existing result", reasoning: true, recoveryWant: true},
		{name: "empty repair fails visibly", emptyAgain: true, reasoning: true, recoveryWant: true},
		{name: "unverified reply cannot reopen tools", rejectRepair: true, reasoning: true, recoveryWant: true},
		{name: "restart cannot repeat a claimed repair", restart: true, reasoning: true, recoveryWant: true},
		{name: "other hosted output unchanged", reasoning: true, hostedItem: true},
		{name: "ordinary textless return unchanged"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const prompt = "Ask one reader for the known inventory total, then give me the result."
			const workerTask = "Read the inventory fixture and return its total."
			const workerAnswer = "The fixture inventory has 71 entries."
			const finalAnswer = "The inventory contains 71 entries."
			const waitCall = "inventory-wait"
			var managerCalls, workerCalls, repairs atomic.Int32
			var workerID atomic.Value
			var restoring atomic.Bool
			repairStarted := make(chan struct{})
			endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/responses" || r.Header.Get("Authorization") != "" {
					t.Error("unexpected fixture route")
				}
				var req struct {
					Stream     bool                  `json:"stream"`
					Model      string                `json:"model"`
					Input      []answerResponsesItem `json:"input"`
					Tools      []map[string]any      `json:"tools"`
					ToolChoice string                `json:"tool_choice"`
					PreviousID string                `json:"previous_response_id"`
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
					http.Error(w, "invalid fixture request", http.StatusBadRequest)
					return
				}
				if req.Model != "offline-visible-final" {
					t.Errorf("unexpected fixture model %q", req.Model)
				}
				var system string
				if len(req.Input) > 0 {
					for _, part := range req.Input[0].Content {
						system += part.Text
					}
				}
				if strings.HasPrefix(system, "Write a dense briefing of the conversation") {
					if len(req.Tools) != 0 {
						t.Error("post-turn briefing had tool definitions")
					}
					writeVisibleFinalFixture(w, req.Stream, "briefing", "The original worker result was collected.")
					return
				}
				if strings.HasPrefix(system, "## Schedule answer claims") {
					classification := `{"claims":[]}`
					for _, item := range req.Input {
						for _, part := range item.Content {
							if tc.rejectRepair && strings.Contains(part.Text, fixtureScheduleClaim) {
								classification = `{"claims":[{"stance":"affirmed","temporal":"current","attribution":"assistant","quote":"` +
									fixtureScheduleClaim + `","scope":"thread","scope_quote":"on this conversation","new":true,"every_s":90}]}`
							}
						}
					}
					writeVisibleFinalFixture(w, req.Stream, "policy", classification)
					return
				}
				for _, item := range req.Input {
					for _, part := range item.Content {
						if item.Role == "user" && part.Text == workerTask {
							workerCalls.Add(1)
							writeVisibleFinalFixture(w, true, "worker", workerAnswer)
							return
						}
					}
				}
				if !req.Stream {
					t.Error("manager and worker requests must stream")
				}
				toolCall := func(id, name string, args any) {
					body, _ := json.Marshal(args)
					writeAnswerResponses(w, true, []map[string]any{{"type": "function_call", "id": id + "-item", "call_id": id, "name": name, "arguments": string(body)}})
				}
				checkWait := func() {
					calls, outputs, originalPrompt := 0, 0, 0
					for _, item := range req.Input {
						if item.Type == "function_call" && item.CallID == waitCall && item.Name == "wait_agents" {
							calls++
						}
						if item.Type == "function_call_output" && item.CallID == waitCall && strings.Contains(item.Output, workerAnswer) &&
							strings.Contains(item.Output, `"status":"done"`) && strings.Contains(item.Output, `"generation":1`) {
							outputs++
						}
						for _, part := range item.Content {
							if item.Role == "user" && part.Text == prompt {
								originalPrompt++
							}
						}
					}
					if calls != 1 || outputs != 1 || originalPrompt != 1 {
						t.Errorf("request lost original prompt or call/receipt: calls=%d outputs=%d prompt=%d", calls, outputs, originalPrompt)
					}
				}
				switch step := managerCalls.Add(1); step {
				case 1:
					toolCall("inventory-spawn", "spawn_agent", map[string]any{"role": "inventory-reader", "task": workerTask})
				case 2:
					for _, item := range req.Input {
						if item.Type != "function_call_output" || item.CallID != "inventory-spawn" {
							continue
						}
						var receipt struct {
							AgentID string `json:"agent_id"`
						}
						if err := json.Unmarshal([]byte(item.Output), &receipt); err == nil && receipt.AgentID != "" {
							workerID.Store(receipt.AgentID)
							toolCall(waitCall, "wait_agents", map[string]any{"agent_ids": []string{receipt.AgentID}, "timeout_s": 10})
							return
						}
					}
					t.Error("actual spawn receipt was absent from manager HTTP request")
					http.Error(w, "missing worker receipt", http.StatusBadRequest)
				case 3:
					checkWait()
					var items []map[string]any
					if tc.reasoning {
						items = []map[string]any{{"type": "reasoning", "id": "planned-only", "summary": []map[string]any{
							{"type": "summary_text", "text": "Review the worker result before presenting it."},
						}}}
					}
					if tc.hostedItem {
						items = append(items, map[string]any{"type": "web_search_call", "id": "hosted-fixture", "status": "completed"})
					}
					writeAnswerResponses(w, true, items)
				case 4:
					repairs.Add(1)
					checkWait()
					if len(req.Tools) != 0 || req.ToolChoice != "none" || req.PreviousID != "" {
						t.Errorf("repair request may execute tools or depend on hidden state: tools=%d choice=%q previous=%q", len(req.Tools), req.ToolChoice, req.PreviousID)
					}
					if tc.emptyAgain {
						writeAnswerResponses(w, true, []map[string]any{{"type": "reasoning", "id": "repair-planned-only"}})
						return
					}
					if tc.restart {
						w.Header().Set("Content-Type", "text/event-stream")
						w.(http.Flusher).Flush()
						close(repairStarted)
						<-r.Context().Done()
						return
					}
					if tc.rejectRepair {
						writeVisibleFinalFixture(w, true, "manager-repair", fixtureScheduleClaim)
						return
					}
					writeVisibleFinalFixture(w, true, "manager-repair", finalAnswer)
				default:
					var inputs []string
					for _, item := range req.Input {
						inputs = append(inputs, item.Type+":"+item.Role)
						if item.Role == "user" {
							for _, part := range item.Content {
								inputs = append(inputs, part.Text)
							}
						}
					}
					t.Errorf("unexpected extra manager request %d (restoring=%v stream=%v tools=%d input=%q)", step, restoring.Load(), req.Stream, len(req.Tools), inputs)
					http.Error(w, "unexpected extra manager request", http.StatusBadRequest)
				}
			}))
			t.Cleanup(endpoint.Close)
			cfg, err := config.Load(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			cfg.Models.Default = "offline-visible-final"
			cfg.Models.Providers = []config.Provider{{ID: "offline-visible-final", BaseURL: endpoint.URL, Model: "offline-visible-final", APIMode: config.APIModeResponses, ContextWindow: 128000}}
			cfg.Swarm.AutoTitle = false
			cfg.Memory.Enabled, cfg.Memory.AutoReview = false, false
			e := openRestartReplayEngine(t, cfg)
			th, err := e.CreateThread("Visible answer after delegation", "", "")
			if err != nil {
				t.Fatal(err)
			}
			turn, err := e.StartTurn(th.ID, prompt)
			if err != nil {
				t.Fatal(err)
			}
			if tc.restart {
				select {
				case <-repairStarted:
				case <-time.After(5 * time.Second):
					t.Fatal("the actual final-only repair request never started")
				}
				e = coldRestartReplayEngine(t, e)
				restoring.Store(true)
				if count, err := e.ResumeOrphanedTurns(); err != nil || count != 1 {
					t.Fatalf("original repair turn was not restored: count=%d err=%v", count, err)
				}
			}
			got := waitForTurn(t, e, turn.ID)
			waitSettled(t, e, th.ID)
			if workerCalls.Load() != 1 {
				t.Fatalf("worker was absent or repeated: %d", workerCalls.Load())
			}
			if tc.recoveryWant && (managerCalls.Load() != 4 || repairs.Load() != 1) {
				t.Fatalf("expected one bounded visible-final correction, got %d manager calls, %d repairs, status %s, final %q", managerCalls.Load(), repairs.Load(), got.Status, got.Final)
			}
			if !tc.recoveryWant && (managerCalls.Load() != 3 || got.Status != store.TurnDone || got.Final != "") {
				t.Fatalf("plain empty terminal changed: requests=%d turn=%+v", managerCalls.Load(), got)
			}
			failed := tc.emptyAgain || tc.rejectRepair || tc.restart
			if tc.recoveryWant && !failed && (got.Status != store.TurnDone || got.Final != finalAnswer) {
				t.Fatalf("recovery failed to publish a visible final: %+v", got)
			}
			if failed && (got.Status != store.TurnError || got.Final != "" || got.Error == "") {
				t.Fatalf("final-only repair did not fail visibly: %+v", got)
			}
			events, err := e.store.ListTurnEvents(turn.ID)
			if err != nil {
				t.Fatal(err)
			}
			var finished, waits, corrections, finals int
			for _, event := range events {
				switch {
				case event.Kind == swarm.NotifyFinished.String() && event.AgentID == workerID.Load():
					finished++
				case event.Kind == swarm.NotifyToolResult.String() && event.ToolCallID == waitCall:
					waits++
				case event.Kind == KindModelRetry:
					corrections++
				case event.Kind == swarm.NotifyAgentMessage.String() && isManagerAgent(event.AgentID) && event.Text == finalAnswer:
					finals++
				}
			}
			wantCorrections, wantFinals := 0, 0
			if tc.recoveryWant {
				wantCorrections++
				if !failed {
					wantFinals++
				}
			}
			if finished != 1 || waits != 1 || corrections != wantCorrections || finals != wantFinals {
				t.Errorf("unexpected durable receipt counts: finished=%d waits=%d repairs=%d final=%d", finished, waits, corrections, finals)
			}
		})
	}
}

func writeVisibleFinalFixture(w http.ResponseWriter, stream bool, id, text string) {
	writeAnswerResponses(w, stream, []map[string]any{{"type": "message", "id": id,
		"role": "assistant", "content": []map[string]any{{"type": "output_text", "text": text}}}})
}
