package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cloudwego/eino/components/tool"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/memory"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// Exercise a delegated call through the same Registry and adapters that send
// the worker request, including the persisted owner used by a parked worker.
func runCatalogWorker(t *testing.T, e *Engine, th *store.Thread, prompt string) {
	t.Helper()
	provider := e.cfg.Models.Providers[0]
	builder, err := e.pool.ModelBuilder(t.Context(), provider.ID, provider.Model, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	set, err := e.conversationTools(t.Context(), th)
	if err != nil {
		t.Fatal(err)
	}
	pc, err := e.projectContextForQuery(th, prompt)
	if err != nil {
		t.Fatal(err)
	}
	owner := mustStoredTurn(t, e, th.ID, store.Turn{ProjectID: th.ProjectID, UserText: prompt})
	reg := e.newTurnRegistry(builder, set, pc, owner)
	defer reg.Close()
	attachHostNotify(reg, newAccumulator(e, th.ID, owner.ID, 0))
	ctx := withHistoryReadOwner(t.Context(), th.ID, owner.ID)
	endpoints := map[string]tool.InvokableTool{}
	for _, base := range reg.Tools() {
		info, err := base.Info(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if info.Name == "spawn_agent" || info.Name == "wait_agents" {
			endpoints[info.Name] = base.(tool.InvokableTool)
		}
	}
	args, _ := json.Marshal(map[string]any{"role": "reviewer", "task": prompt})
	reply, err := endpoints["spawn_agent"].InvokableRun(ctx, string(args))
	var worker struct {
		ID string `json:"agent_id"`
	}
	if err != nil || json.Unmarshal([]byte(reply), &worker) != nil || worker.ID == "" {
		t.Fatal("worker creation", err)
	}
	args, _ = json.Marshal(map[string]any{"agent_ids": []string{worker.ID}, "timeout_s": 10})
	out, err := endpoints["wait_agents"].InvokableRun(ctx, string(args))
	if err != nil || !strings.Contains(out, "observed catalog") {
		t.Fatal("worker wait did not return the result", err)
	}
}

// The provider can respond after the master, catalog or topic switch changed.
// A stale read must neither reveal new text nor count as a successful view.
// Keep other tools, including independently enabled history, available.
func TestTaskCatalogStopsServingDisabledMemoryAtManagerAndWorkerHTTP(t *testing.T) {
	for _, role := range []string{"manager", "plan", "worker", "shared", "shared-worker"} {
		shared := strings.HasPrefix(role, "shared")
		worker := strings.HasSuffix(role, "worker")
		for _, action := range []string{"keep", "master", "project", "topic"} {
			if shared && (action == "project" || action == "topic") {
				continue
			}
			t.Run(role+"/"+action, func(t *testing.T) {
				const body = "Inspect the outgoing bundle inventory."
				const item = "The inspection sheet includes a count."
				const request = "Check the last inspection."
				ready := make(chan struct{})
				var e *Engine
				var th *store.Thread
				var requests atomic.Int32
				allowSkill := action == "keep" || action == "topic"
				allowTopic := !shared && action == "keep"
				e, _ = distillWire(t, func(w http.ResponseWriter, req scheduleCompletionRequest, _ int) {
					if replyNoScheduleClaimsFixture(t, w, req.Messages[0].Content, req.Stream, len(req.Tools)) {
						return
					}
					done := func() { writeContextFlowReply(w, req.Stream, map[string]any{"content": "observed catalog"}, "stop") }
					if !worker && !requestHasTool(req, "spawn_agent") {
						done()
						return
					}
					<-ready
					n := requests.Add(1)
					if requestHasTool(req, memory.ToolSkillView) != (n == 1 || allowSkill) || requestHasTool(req, memory.ToolProjectTopic) != (!shared && (n == 1 || allowTopic)) {
						t.Errorf("incorrect catalog tools at request %d", n)
					}
					if (role == "plan" || shared || worker) && (requestHasTool(req, memory.ToolMemory) || requestHasTool(req, memory.ToolSkillManage)) {
						t.Error("read-only role received memory writers")
					}
					if !requestHasTool(req, ToolQueryHistory) {
						t.Error("history tool missing")
					}
					if n == 1 {
						var err error
						switch action {
						case "master":
							err = e.cfg.Update(func(c *config.Config) error { c.Memory.Enabled = false; return nil })
						case "project":
							_, err = e.UpdateProject(th.ProjectID, nil, nil, nil, new(false))
						case "topic":
							err = e.cfg.Update(func(c *config.Config) error { c.Memory.RelevantContext = false; return nil })
						}
						if err != nil {
							t.Error(err)
						}
						if !shared {
							scriptedToolReply(w, req, "entry", memory.ToolProjectTopic, `{"query":"inspection"}`)
							return
						}
					}
					verify := func(id, original string, permitted bool) {
						data := scriptedToolReceipt(req, id)
						var reply struct {
							Success bool
							Code    string
						}
						if err := json.Unmarshal([]byte(data), &reply); err != nil || reply.Success != permitted || strings.Contains(data, original) != permitted || !permitted && (reply.Code != "scope_changed" || !store.ToolResultCannotSettle(data)) {
							t.Errorf("unexpected %s result success=%t code=%s original=%t", id, reply.Success, reply.Code, strings.Contains(data, original))
						}
					}
					if shared && n == 1 || !shared && n == 2 {
						if !shared {
							verify("entry", item, allowTopic)
						}
						scriptedToolReply(w, req, "guide", memory.ToolSkillView, `{"name":"inspection"}`)
						return
					}
					verify("guide", body, allowSkill)
					done()
				})
				e.cfg.Memory.RelevantContext = true
				e.cfg.Memory.AutoReview = false
				var catalog *memory.Store
				if shared {
					var err error
					th, err = e.CreateThread("Shared task", "", "")
					if err != nil {
						t.Fatal(err)
					}
					catalog = e.LibraryMemory()
				} else {
					_, th = projectThread(t, e)
					catalog = e.ProjectMemory(th.ProjectID)
					k, err := catalog.Knowledge()
					if err != nil {
						t.Fatal(err)
					}
					if _, err := e.SaveProjectKnowledge(th.ProjectID, k.Rev, "# Inspection\n\n"+item); err != nil {
						t.Fatal(err)
					}
					if role == "plan" {
						if err := e.SetPlanMode(th.ID, true); err != nil {
							t.Fatal(err)
						}
					}
				}
				if _, err := catalog.WriteSkill("inspection", "Review a delivery record.", body); err != nil {
					t.Fatal(err)
				}
				close(ready)
				if worker {
					runCatalogWorker(t, e, th, request)
				} else {
					turn, err := e.StartTurn(th.ID, request)
					if err != nil {
						t.Fatal(err)
					}
					if got := waitForTurn(t, e, turn.ID); got.Status != store.TurnDone {
						t.Errorf("turn %s", got.Status)
					}
				}
				if n := requests.Load(); (shared && n != 2) || (!shared && n != 3) {
					t.Errorf("model requests %d", n)
				}
				got, err := catalog.ReadSkill("inspection")
				if err != nil || allowSkill && got.Views != 1 || !allowSkill && got.Views != 0 {
					t.Errorf("skill views=%d permitted=%v, err=%v", got.Views, allowSkill, err)
				}
			})
		}
	}
}

// Reading a topic resolves note sources after obtaining a local snapshot.
// A change during that lookup must suppress the whole result without
// holding the settings lock across the source resolver.
func TestTaskCatalogWithholdsAnAlreadyReadTopicOnWithdrawal(t *testing.T) {
	e := newTestEngine(t)
	e.cfg.Memory.RelevantContext = true
	_, th := projectThread(t, e)
	pc, err := e.projectContextFor(th)
	if err != nil {
		t.Fatal(err)
	}
	const text = "Each inspection needs an inventory."
	if _, err := pc.memory.Overwrite(text); err != nil {
		t.Fatal(err)
	}
	turn := mustStoredTurn(t, e, th.ID, store.Turn{ProjectID: th.ProjectID})
	scope := e.turnMemoryScope(th.ID, turn.ID, pc, false)
	called := 0
	reader := memory.NewTopicTool(pc.memory, func(context.Context, memory.NoteRecord) any {
		called++
		if err := e.cfg.Update(func(c *config.Config) error { c.Memory.RelevantContext = false; return nil }); err != nil {
			t.Fatal(err)
		}
		return nil
	})
	other := &workerStreamInspection{}
	tools := []tool.BaseTool{reader, other}
	if err := scope.bindTaskTools(t.Context(), tools); err != nil || tools[1] != other {
		t.Fatalf("catalog binding affected an unrelated tool: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	offer := scope.offer(ctx)
	if offer.allows(memory.ToolSkillView) || offer.allows(memory.ToolMemory) || offer.allows(memory.ToolProjectTopic) || !offer.allows(ToolQueryHistory) {
		t.Fatal("unknown scope did not isolate catalog tools")
	}
	for _, test := range []struct {
		ctx  context.Context
		code string
		want int
	}{
		{ctx, "memory_scope_unavailable", 0}, {t.Context(), "scope_changed", 1}, {t.Context(), "scope_changed", 1},
	} {
		data, err := tools[0].(tool.InvokableTool).InvokableRun(test.ctx, `{"query":"inspection"}`)
		if err != nil || called != test.want || strings.Contains(data, text) || !strings.Contains(data, test.code) || !store.ToolResultCannotSettle(data) {
			t.Fatalf("lookup callbacks=%d receipt=%q err=%v", called, data, err)
		}
	}
}

// If the suffix is malformed, never give a worker an unguarded reader,
// even when another catalog tool already passed the binding check.
func TestTaskCatalogWorkerRetainsWorkspaceWithoutUnverifiedReaders(t *testing.T) {
	e := newTestEngine(t)
	_, th := projectThread(t, e)
	pc, err := e.projectContextFor(th)
	if err != nil {
		t.Fatal(err)
	}
	turn := mustStoredTurn(t, e, th.ID, store.Turn{ProjectID: th.ProjectID})
	set, err := e.conversationTools(t.Context(), th)
	if err != nil {
		t.Fatal(err)
	}
	bad := &reviewBoundaryBadInfoTool{}
	pc.viewTools = append(pc.viewTools, bad)
	reg := e.newTurnRegistry(nil, set, pc, turn)
	defer reg.Close()
	history := false
	for _, base := range reg.WorkerConfiguration().SubAgentTools {
		info, err := base.Info(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if info.Name == memory.ToolSkillView || info.Name == memory.ToolProjectTopic {
			t.Fatal("invalid catalog was still mounted")
		}
		history = history || info.Name == ToolQueryHistory
	}
	if !history || bad.invoked.Load() {
		t.Fatalf("workspace history=%v invalid tool invoked=%v", history, bad.invoked.Load())
	}
}
