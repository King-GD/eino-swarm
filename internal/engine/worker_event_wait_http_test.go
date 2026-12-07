package engine

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// A quiet worker's job outlasts two observation intervals. Compare the
// manager's actual provider requests with the same job and terminal result.
func TestManagerCanWaitForAWorkerWithoutRepeatedModelRequests(t *testing.T) {
	for _, tc := range []struct {
		name         string
		explicitPoll bool
		steer        bool
		wantRequests int32
		wantTimeouts int32
	}{
		{name: "timed", explicitPoll: true, wantRequests: 5, wantTimeouts: 2},
		{name: "event", wantRequests: 3},
		{name: "human steering", steer: true, wantRequests: 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const result = "The three entries have been verified."
			const final = "Collected the verification from the original worker."
			const steerText = "Keep the current worker while I review its inputs."
			runWorker := make(chan struct{})
			var managerCalls, workerCalls, timeouts atomic.Int32
			endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request scheduleCompletionRequest
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Errorf("decode model request: %v", err)
					http.Error(w, "invalid fixture request", http.StatusBadRequest)
					return
				}
				var manager, eventWait bool
				for _, spec := range request.Tools {
					manager = manager || spec.Function.Name == "spawn_agent"
					if spec.Function.Name == "wait_agents" {
						_, eventWait = spec.Function.Parameters.Properties["until_event"]
					}
				}
				if !manager {
					workerCalls.Add(1)
					select {
					case <-runWorker:
						writeContextFlowReply(w, request.Stream, map[string]any{"content": result}, "stop")
					case <-r.Context().Done():
					}
					return
				}
				step := managerCalls.Add(1)
				if step == 1 {
					scriptedToolReply(w, request, "spawn-worker", "spawn_agent", `{"role":"verifier","task":"Verify the three assigned entries."}`)
					return
				}
				var worker struct {
					AgentID string `json:"agent_id"`
				}
				if err := json.Unmarshal([]byte(scriptedToolReceipt(request, "spawn-worker")), &worker); err != nil || worker.AgentID == "" {
					t.Errorf("resume manager without the spawned worker: %s, %v", worker.AgentID, err)
					http.Error(w, "missing worker", http.StatusBadRequest)
					return
				}
				if step > 2 {
					receipt := scriptedToolReceipt(request, fmt.Sprintf("wait-%d", step-1))
					var wait struct {
						ordinaryLifecycleWait
						ManagerMessage bool `json:"manager_message"`
					}
					if err := json.Unmarshal([]byte(receipt), &wait); err != nil || len(wait.Agents) != 1 || wait.Agents[0].AgentID != worker.AgentID || wait.Agents[0].Generation != 1 {
						t.Errorf("wait lost the original worker generation: %s (%v)", receipt, err)
						http.Error(w, "invalid wait", http.StatusBadRequest)
						return
					}
					if tc.steer && step == 3 {
						steerSeen := false
						for _, message := range request.Messages {
							steerSeen = steerSeen || message.Content == "[steer] "+steerText
						}
						if !wait.ManagerMessage || wait.TimedOut || wait.Agents[0].Status != "running" || !steerSeen {
							t.Errorf("pending steering did not wake the same manager with its worker still running: %s", receipt)
						}
					} else if wait.TimedOut {
						timeouts.Add(1)
					} else {
						if wait.Agents[0].Status != "done" || wait.Agents[0].Result != result {
							t.Errorf("wait supplied an invalid terminal result: %s", receipt)
						}
						writeContextFlowReply(w, request.Stream, map[string]any{"content": final}, "stop")
						return
					}
				}
				options := `"timeout_s":1`
				if eventWait && !tc.explicitPoll {
					if len(request.Messages) == 0 || !strings.Contains(request.Messages[0].Content, "until_event") {
						t.Error("the manager prompt omits guidance for the new wait choice")
					}
					options = `"until_event":true`
				}
				scriptedToolReply(w, request, fmt.Sprintf("wait-%d", step), "wait_agents", fmt.Sprintf(`{"agent_ids":[%q],%s}`, worker.AgentID, options))
			}))
			t.Cleanup(endpoint.Close)
			e := newTestEngine(t)
			e.cfg.Swarm.AutoTitle = false
			e.cfg.Swarm.ComposerPredictions = false
			e.cfg.Swarm.ScheduleAnswerCheck = false
			e.cfg.Swarm.Graph = false
			e.cfg.Memory.Enabled = false
			e.cfg.Models.Providers[0].BaseURL = endpoint.URL
			e.cfg.Models.Providers[0].APIKey = ""
			e.cfg.Models.Providers[0].Model = "offline-worker-event-wait"
			e.pool = provider.New(e.cfg)
			thread, err := e.CreateThread("Worker wait replay", "", "")
			if err != nil {
				t.Fatal(err)
			}
			turn, err := e.StartTurn(thread.ID, "Delegate verification of the entries and collect the result.")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = e.Interrupt(thread.ID) })
			waitCalled := func(id string) bool {
				events, err := e.store.ListTurnEvents(turn.ID)
				if err == nil {
					for _, event := range events {
						if event.Kind == swarm.NotifyToolCall.String() && event.ToolCallID == id {
							return true
						}
					}
				}
				return false
			}
			ordinaryEventually(t, func() bool { return waitCalled("wait-2") }, "the manager never reached wait_agents")
			if tc.steer {
				if err := e.Steer(thread.ID, steerText); err != nil {
					t.Fatal(err)
				}
				ordinaryEventually(t, func() bool { return waitCalled("wait-3") }, "steering did not wake the original turn and rearm its wait")
			} else {
				time.Sleep(2400 * time.Millisecond)
			}
			releasedAt := time.Now()
			close(runWorker)
			got := waitForTurn(t, e, turn.ID)
			waitSettled(t, e, thread.ID)
			t.Logf("manager requests=%d, worker requests=%d, timed observations=%d, release to final=%s",
				managerCalls.Load(), workerCalls.Load(), timeouts.Load(), time.Since(releasedAt))
			if got.Status != store.TurnDone || got.Final != final || managerCalls.Load() != tc.wantRequests || workerCalls.Load() != 1 || timeouts.Load() != tc.wantTimeouts {
				t.Fatalf("status=%s, manager requests=%d (want %d), worker requests=%d (want 1), timed observations=%d (want %d)",
					got.Status, managerCalls.Load(), tc.wantRequests, workerCalls.Load(), timeouts.Load(), tc.wantTimeouts)
			}
		})
	}
}
