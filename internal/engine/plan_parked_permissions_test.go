package engine

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// A human wake can keep a registry across turns. Resuming a worker reuses
// its earlier configuration, even when a new plan changed the active tools.
// A model response can also arrive after planning began.
func TestPlanningRestrictsRetainedWorkerAtRequestAndDispatch(t *testing.T) {
	for _, inflight := range []bool{false, true} {
		for _, planning := range []bool{true, false} {
			name := "resume"
			if inflight {
				name = "inflight"
			}
			if planning {
				name += "/planning"
			} else {
				name += "/working"
			}
			t.Run(name, func(t *testing.T) {
				var child atomic.Value
				var workers, managers, attempts atomic.Int32
				entered, release := make(chan struct{}), make(chan struct{})
				unblock := sync.OnceFunc(func() { close(release) })
				e, _ := distillWire(t, func(w http.ResponseWriter, req scheduleCompletionRequest, _ int) {
					if replyNoScheduleClaimsFixture(t, w, req.Messages[0].Content, req.Stream, len(req.Tools)) {
						return
					}
					done := func() { writeContextFlowReply(w, req.Stream, map[string]any{"content": "Inspected."}, "stop") }
					if len(req.Tools) == 0 {
						done()
						return
					}
					if !requestHasTool(req, "spawn_agent") {
						step := workers.Add(1)
						if step == 1 {
							if !requestHasTool(req, "write") {
								t.Error("first run was never writable")
							}
							close(entered)
							if !inflight {
								done()
								return
							}
							<-release
						} else if planning && (requestHasTool(req, "write") || requestHasTool(req, "exec") || requestHasTool(req, "edit") || requestHasTool(req, "publish_panel_update") || requestHasTool(req, "open_task_panel")) {
							t.Errorf("retained worker exposed mutations in planning %v", ownershipToolNames(req))
						}
						if !requestHasTool(req, "read") {
							t.Error("retained worker lost reading")
						}
						if attempts.Add(1) == 1 {
							graphToolCall(w, req, "probe", "write", `{"file_path":"retained.txt","content":"executed"}`)
							return
						}
						done()
						return
					}
					step := managers.Add(1)
					switch step {
					case 1:
						graphToolCall(w, req, "first", "spawn_agent", `{"role":"scout","task":"Inspect the current source."}`)
					case 2:
						var ref toolScopeWorkerID
						if json.Unmarshal([]byte(scriptedToolReceipt(req, "first")), &ref) != nil || ref.AgentID == "" {
							t.Error("missing worker id")
							done()
							return
						}
						child.Store(ref.AgentID)
						if inflight {
							<-entered
							done()
							return
						}
						args, _ := json.Marshal(map[string]any{"agent_ids": []string{ref.AgentID}, "timeout_s": 5})
						graphToolCall(w, req, "wait-first", "wait_agents", string(args))
					case 3:
						done()
					case 4:
						if requestHasTool(req, ToolProposePlan) != planning {
							t.Error("manager mode changed")
						}
						args, _ := json.Marshal(map[string]any{"agent_id": child.Load(), "task": "Continue checking the current input."})
						graphToolCall(w, req, "again", "resume_agent", string(args))
					case 5:
						args, _ := json.Marshal(map[string]any{"agent_ids": []string{child.Load().(string)}, "timeout_s": 5})
						graphToolCall(w, req, "collect", "wait_agents", string(args))
					default:
						done()
					}
				})
				t.Cleanup(unblock)
				e.cfg.Memory.AutoReview = false
				e.cfg.Memory.AutoDream = false
				e.cfg.Swarm.AutoTitle = false
				th := distillFixtureThread(t, e, "", "Retained worker plan")
				if _, err := e.CreateSchedule(ScheduleInput{Title: "Observe pending work", Kind: store.ScheduleThread, ThreadID: th.ID, Prompt: "Review the pending work.", EveryS: 3600, CreatedBy: store.ScheduleCreatedHuman}); err != nil {
					t.Fatal(err)
				}
				run := func() {
					t.Helper()
					turn, err := e.StartTurn(th.ID, "Inspect the assigned material.")
					if err != nil {
						t.Fatal(err)
					}
					done := waitForTurn(t, e, turn.ID)
					waitSettled(t, e, th.ID)
					if done.Status != store.TurnDone {
						t.Fatal("manager failure", done.Status, done.Error)
					}
				}
				run()
				ordinaryAwait(t, entered, "first worker never reached the provider")
				rt := e.runtimeFor(th.ID)
				rt.mu.Lock()
				parked := rt.parked
				rt.mu.Unlock()
				if parked == nil {
					t.Fatal("no registry retained by the scheduled check")
				}
				if err := e.SetPlanMode(th.ID, planning); err != nil {
					t.Fatal(err)
				}
				if inflight {
					pending := parked.PendingAgents()
					if len(pending) != 1 {
						t.Fatal("no running worker")
					}
					unblock()
					if err := parked.WaitPendingCompletion(t.Context(), pending); err != nil {
						t.Fatal(err)
					}
				} else {
					run()
				}
				if attempts.Load() < 1 {
					t.Fatal("no attempt", managers.Load(), workers.Load())
				}
				data, err := os.ReadFile(filepath.Join(e.WorkspaceDir(th.ID), "retained.txt"))
				if planning && !os.IsNotExist(err) || !planning && (err != nil || string(data) != "executed") {
					t.Fatal("workspace after worker attempt", string(data), err)
				}
			})
		}
	}
}
