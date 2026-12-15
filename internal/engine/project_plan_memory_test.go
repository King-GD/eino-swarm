package engine

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/memory"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// A tool can be correctly absent yet the model still gets an instruction
// to call it. Exercise the actual manager, delegated worker and the first
// implementation request without a manual prompt or middleware invocation.
func TestPlanningDoesNotInviteProjectMemoryWrites(t *testing.T) {
	var managers, workers, execution atomic.Int32
	const note = "The catalog uses a separate approval list."
	const fact = "Catalog document marker."
	e, _ := distillWire(t, func(w http.ResponseWriter, req scheduleCompletionRequest, _ int) {
		system := req.Messages[0].Content
		if replyNoScheduleClaimsFixture(t, w, system, req.Stream, len(req.Tools)) {
			return
		}
		answer := func() {
			writeContextFlowReply(w, req.Stream, map[string]any{"content": "Checked."}, "stop")
		}
		if len(req.Tools) == 0 {
			answer()
			return
		}
		manager := requestHasTool(req, "spawn_agent")
		plan := requestHasTool(req, ToolProposePlan)
		writable := manager && !plan
		// The opt-in capture tool saves a local file, even with no path
		// argument. Inspect its actual offer without capturing a display.
		if requestHasTool(req, "screenshot") != writable {
			t.Errorf("wrong capture permission for manager=%t planning manager=%t", manager, plan)
		}
		for _, name := range []string{memory.ToolMemory, memory.ToolSkillManage} {
			if requestHasTool(req, name) != writable {
				t.Errorf("wrong admission for %q; manager=%t plan=%t", name, manager, plan)
			}
		}
		for _, name := range []string{memory.ToolSkillView, memory.ToolProjectTopic} {
			if !requestHasTool(req, name) {
				t.Errorf("missing %s", name)
			}
		}
		if !strings.Contains(system, note) || !strings.Contains(system, "review-index") {
			t.Error("lost project snapshot")
		}
		if strings.Contains(system, memory.ToolSkillManage) != writable || strings.Contains(system, "Use the "+memory.ToolMemory+" tool") != writable {
			t.Errorf("memory guidance contradicts offered tools; manager=%t plan=%t", manager, plan)
		}
		if !writable && (!strings.Contains(system, "read-only") || strings.Contains(system, "manager can store") || !strings.Contains(system, fact)) {
			t.Errorf("inconsistent planning evidence or reporting; manager=%t", manager)
		}
		if !manager {
			workers.Add(1)
			if strings.Contains(system, "manager-only-policy") {
				t.Error("worker inherited manager policy")
			}
			answer()
			return
		}
		if !strings.Contains(system, "manager-only-policy") {
			t.Error("manager lost project instruction")
		}
		if !plan {
			execution.Add(1)
			answer()
			return
		}
		switch managers.Add(1) {
		case 1:
			graphToolCall(w, req, "plan-reader", "spawn_agent", `{"role":"scout","task":"Check the catalog."}`)
		case 2:
			var child toolScopeWorkerID
			if err := json.Unmarshal([]byte(scriptedToolReceipt(req, "plan-reader")), &child); err != nil || child.AgentID == "" {
				t.Error("worker not launched", err)
				answer()
				return
			}
			args, _ := json.Marshal(map[string]any{"agent_ids": []string{child.AgentID}, "timeout_s": 5})
			graphToolCall(w, req, "plan-wait", "wait_agents", string(args))
		default:
			answer()
		}
	})
	e.cfg.Memory.AutoReview = false
	e.cfg.Memory.AutoDream = false
	e.cfg.Swarm.AutoTitle = false
	e.cfg.Memory.RelevantContext = true
	e.cfg.Tools.Enabled = append(e.cfg.Tools.Enabled, "screenshot")
	p, err := e.CreateProject("P", "manager-only-policy", "", true)
	if err != nil {
		t.Fatal(err)
	}
	th := distillFixtureThread(t, e, p.ID, "planning")
	m := e.ProjectMemory(p.ID)
	if _, _, err = m.Add(note); err != nil {
		t.Fatal(err)
	}
	plantProjectSkill(t, e, p.ID, "review-index", "When reviewing a catalog", "Check the references.")
	k, err := m.Knowledge()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.SaveKnowledge(k.Rev, fact); err != nil {
		t.Fatal(err)
	}
	if err = e.SetPlanMode(th.ID, true); err != nil {
		t.Fatal(err)
	}
	finish := func(turn *store.Turn, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		if got := waitForTurn(t, e, turn.ID); got.Status != store.TurnDone {
			t.Fatal(got.Status, got.Error)
		}
		waitSettled(t, e, th.ID)
	}
	finish(e.StartTurn(th.ID, "Review the catalog"))
	if err = e.SavePlanMarkdown(th.ID, "Review the catalog."); err != nil {
		t.Fatal(err)
	}
	finish(e.ImplementPlan(th.ID))
	if managers.Load() < 3 || workers.Load() != 1 || execution.Load() != 1 {
		t.Fatalf("missing model request: %d %d %d", managers.Load(), workers.Load(), execution.Load())
	}
}
