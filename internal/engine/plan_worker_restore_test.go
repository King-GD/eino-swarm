package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/LubyRuffy/eino-swarm/internal/tools"
	"gorm.io/gorm"
)

// The cold resolver rebuilds a tagged worker separately from the manager.
// Exercise the actual resumed HTTP request and the workspace tool, including
// a provider that returns an unadvertised write on a read-only turn.
func TestRestoredPlanningWorkerCannotWriteTheWorkspace(t *testing.T) {
	for _, planning := range []bool{true, false} {
		name := "working"
		if planning {
			name = "planning"
		}
		t.Run(name, func(t *testing.T) {
			var workers, managers atomic.Int32
			var child atomic.Value
			launched, waiting := make(chan struct{}), make(chan struct{})
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req scheduleCompletionRequest
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
					t.Error("invalid request", err)
					http.Error(w, "fixture", 400)
					return
				}
				if replyNoScheduleClaimsFixture(t, w, req.Messages[0].Content, req.Stream, len(req.Tools)) {
					return
				}
				done := func() { writeContextFlowReply(w, req.Stream, map[string]any{"content": "Checked."}, "stop") }
				if len(req.Tools) == 0 {
					done()
					return
				}
				manager := requestHasTool(req, "spawn_agent")
				if !requestHasTool(req, "read") || !requestHasTool(req, ToolQueryHistory) || !requestHasTool(req, "read_panel_state") {
					t.Errorf("lost read tools: %v", ownershipToolNames(req))
				}
				if manager {
					if requestHasTool(req, ToolProposePlan) != planning {
						t.Error("manager mode changed")
					}
					switch managers.Add(1) {
					case 1:
						graphToolCall(w, req, "scout", "spawn_agent", `{"role":"scout","task":"Inspect the evidence."}`)
					case 2:
						var c toolScopeWorkerID
						if json.Unmarshal([]byte(scriptedToolReceipt(req, "scout")), &c) != nil || c.AgentID == "" {
							t.Error("no worker id")
							done()
							return
						}
						child.Store(c.AgentID)
						close(waiting)
						<-r.Context().Done()
					case 3:
						arg, _ := json.Marshal(map[string]any{"agent_ids": []string{child.Load().(string)}, "timeout_s": 5})
						graphToolCall(w, req, "collect", "wait_agents", string(arg))
					default:
						done()
					}
					return
				}
				at := workers.Add(1)
				for _, tool := range append(tools.MutatingCatalogNames(), "open_task_panel", "publish_panel_update", "run_panel_source") {
					if planning && requestHasTool(req, tool) {
						t.Errorf("worker request %d exposed %s", at, tool)
					}
				}
				if !planning && !requestHasTool(req, "write") {
					t.Error("execution lost workspace write")
				}
				switch at {
				case 1:
					close(launched)
					<-r.Context().Done()
				case 2:
					graphToolCall(w, req, "attempt", "write", `{"file_path":"probe.txt","content":"reached"}`)
				default:
					done()
				}
			}))
			t.Cleanup(srv.Close)
			cfg := ownershipRecoveryConfig(t, srv.URL)
			cfg.Memory.AutoReview = false
			cfg.Memory.AutoDream = false
			cfg.Swarm.Graph = false
			e := openRestartReplayEngine(t, cfg)
			th, err := e.CreateThread("Workspace mode", recoveryProjectProvider, "")
			if err != nil {
				t.Fatal(err)
			}
			if err = e.SetPlanMode(th.ID, planning); err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(e.WorkspaceDir(th.ID), "probe.txt")
			turn, err := e.StartTurn(th.ID, "Review the local evidence.")
			if err != nil {
				t.Fatal(err)
			}
			ordinaryAwait(t, launched, "worker request missing")
			ordinaryAwait(t, waiting, "manager did not observe spawn")
			if _, err = os.Stat(file); !os.IsNotExist(err) {
				t.Fatal("unexpected file before restart", err)
			}
			next := coldRestartReplayEngine(t, e)
			if n, err := next.ResumeOrphanedTurns(); err != nil || n != 1 {
				t.Fatal("recovery", n, err)
			}
			after := waitRestartReplayTurn(t, next, turn.ID)
			waitSettled(t, next, th.ID)
			data, err := os.ReadFile(file)
			if planning && !os.IsNotExist(err) || !planning && (err != nil || string(data) != "reached") {
				t.Errorf("workspace after recovery: %q %v", data, err)
			}
			if workers.Load() < 2 || managers.Load() < 4 || after.Status != store.TurnDone {
				t.Errorf("manager=%d worker=%d status=%s %s", managers.Load(), workers.Load(), after.Status, after.Error)
			}
		})
	}
}

// A panel registration without a known mode may still offer inspection.
// It must never offer publishing, even for one transient store failure.
func TestWorkerWithoutKnownPlanModeCannotPublishPanels(t *testing.T) {
	var workers atomic.Int32
	e, _ := distillWire(t, func(w http.ResponseWriter, req scheduleCompletionRequest, _ int) {
		if replyNoScheduleClaimsFixture(t, w, req.Messages[0].Content, req.Stream, len(req.Tools)) {
			return
		}
		done := func() { writeContextFlowReply(w, req.Stream, map[string]any{"content": "Checked."}, "stop") }
		if len(req.Tools) == 0 {
			done()
			return
		}
		if requestHasTool(req, "spawn_agent") {
			if scriptedToolReceipt(req, "scout") == "" {
				graphToolCall(w, req, "scout", "spawn_agent", `{"role":"scout","task":"Inspect the evidence."}`)
				return
			}
			var child toolScopeWorkerID
			if scriptedToolReceipt(req, "collect") == "" && json.Unmarshal([]byte(scriptedToolReceipt(req, "scout")), &child) == nil && child.AgentID != "" {
				arg, _ := json.Marshal(map[string]any{"agent_ids": []string{child.AgentID}, "timeout_s": 5})
				graphToolCall(w, req, "collect", "wait_agents", string(arg))
				return
			}
		} else {
			if !requestHasTool(req, "read_panel_state") || requestHasTool(req, "open_task_panel") || requestHasTool(req, "run_panel_source") || requestHasTool(req, "publish_panel_update") || !strings.Contains(req.Messages[0].Content, "Task panels are read-only") {
				t.Errorf("worker offered wrong panel operations %v", ownershipToolNames(req))
			}
			if workers.Add(1) == 1 {
				panelAdmissionCall(w, req, "attempt", "open_task_panel", `{"plugin_id":"fofa-world-map"}`)
				return
			}
		}
		done()
	})
	e.cfg.Memory.AutoReview = false
	e.cfg.Memory.AutoDream = false
	e.cfg.Swarm.AutoTitle = false
	th := distillFixtureThread(t, e, "", "Planning reader")
	if err := e.SetPlanMode(th.ID, true); err != nil {
		t.Fatal(err)
	}
	var fault atomic.Bool
	if err := e.store.DB().Callback().Query().Before("gorm:query").Register("test:plan-worker-unavailable", func(db *gorm.DB) {
		if db.Statement.Table == "threads" && !fault.Load() && bytes.Contains(debug.Stack(), []byte("(*Engine).wireTaskPanelRegistry(")) && fault.CompareAndSwap(false, true) {
			db.AddError(errors.New("mode unavailable"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	turn, err := e.StartTurn(th.ID, "Inspect the project.")
	if err != nil {
		t.Fatal(err)
	}
	got := waitForTurn(t, e, turn.ID)
	waitSettled(t, e, th.ID)
	if !fault.Load() || workers.Load() == 0 || got.Status != store.TurnDone {
		t.Fatal("mode failure did not reach the real worker", fault.Load(), got.Status)
	}
	if panels, err := e.store.TaskPanels(t.Context(), th.ID); err != nil || len(panels) != 0 {
		t.Fatalf("planning worker opened %d panels: %v", len(panels), err)
	}
}
