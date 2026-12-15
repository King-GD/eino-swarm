package main

import (
	"context"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/cloudwego/eino/components/tool"
)

func TestTUIManagerMatchesTheApp(t *testing.T) {
	t.Setenv("OPENAI_BASE_URL", "")
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("OPENAI_MODEL", "")
	setup, err := assembleTUI(context.Background(), []string{
		"--mock", "--data-dir", t.TempDir(), "--task", "look into the thing",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer setup.cleanup()

	inst := setup.session.Instruction
	if inst == "" || inst == setup.session.Task {
		t.Fatal("the typed task must not be the manager system prompt")
	}
	for _, need := range []string{
		"save time or improve quality",
		"Reassess delegation as the task develops",
		"A single worker can improve quality",
		"## Environment",
	} {
		if !strings.Contains(inst, need) {
			t.Fatalf("missing %q in instruction:\n%s", need, inst)
		}
	}
	for _, name := range []string{"schedule_wake", "schedule_task", "report_schedule", "cancel_schedule"} {
		if strings.Contains(inst, name) || containsTool(t, setup.session.ManagerTools, name) {
			t.Fatalf("the CLI advertised %s without a scheduler", name)
		}
	}
	if !containsTool(t, setup.session.ManagerTools, "web_search") {
		t.Fatal("the manager must have web_search; otherwise it will spawn a worker just to search")
	}
	if !containsTool(t, setup.session.ManagerTools, engine.ToolAskUser) {
		t.Fatal("ask_user must be on the manager")
	}
	if !containsTool(t, setup.session.Registry.SubAgentTools, "web_search") {
		t.Fatal("workers lost web_search")
	}
}

func TestTUIGoalDoesNotHandCompleteGoalToWorkers(t *testing.T) {
	t.Setenv("OPENAI_BASE_URL", "")
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("OPENAI_MODEL", "")
	setup, err := assembleTUI(context.Background(), []string{
		"--mock", "--data-dir", t.TempDir(), "--goal", "keep the standing objective",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer setup.cleanup()
	if !containsTool(t, setup.session.ManagerTools, engine.ToolCompleteGoal) ||
		!containsTool(t, setup.session.ManagerTools, engine.ToolBlockGoal) ||
		!containsTool(t, setup.session.ManagerTools, engine.ToolReopenGoal) ||
		!containsTool(t, setup.session.ManagerTools, "web_search") {
		t.Fatal("the manager needs workspace tools plus complete_goal, block_goal and reopen_goal")
	}
	if containsTool(t, setup.session.Registry.SubAgentTools, engine.ToolCompleteGoal) ||
		containsTool(t, setup.session.Registry.SubAgentTools, engine.ToolReopenGoal) {
		t.Fatal("workers must not get complete_goal or reopen_goal")
	}
}

func TestTUIReopenGoalKeepsAutoContinue(t *testing.T) {
	t.Setenv("OPENAI_BASE_URL", "")
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("OPENAI_MODEL", "")
	setup, err := assembleTUI(context.Background(), []string{
		"--mock", "--data-dir", t.TempDir(), "--goal", "keep the standing objective",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer setup.cleanup()
	complete := invokableNamed(t, setup.session.ManagerTools, engine.ToolCompleteGoal)
	reopen := invokableNamed(t, setup.session.ManagerTools, engine.ToolReopenGoal)
	if _, err := complete.InvokableRun(context.Background(), `{}`); err != nil {
		t.Fatal(err)
	}
	if setup.session.ShouldContinue() {
		t.Fatal("complete_goal must stop TUI auto-continue")
	}
	if _, err := reopen.InvokableRun(context.Background(), `{}`); err != nil {
		t.Fatal(err)
	}
	if !setup.session.ShouldContinue() {
		t.Fatal("reopen_goal must keep TUI auto-continue")
	}
}

func invokableNamed(t *testing.T, tools []tool.BaseTool, name string) tool.InvokableTool {
	t.Helper()
	for _, x := range tools {
		info, err := x.Info(context.Background())
		if err != nil || info == nil {
			t.Fatalf("tool info: %v", err)
		}
		if info.Name != name {
			continue
		}
		tl, ok := x.(tool.InvokableTool)
		if !ok {
			t.Fatalf("%s is not invokable", name)
		}
		return tl
	}
	t.Fatalf("missing %s", name)
	return nil
}

func containsTool(t *testing.T, tools []tool.BaseTool, name string) bool {
	t.Helper()
	for _, x := range tools {
		info, err := x.Info(context.Background())
		if err != nil || info == nil {
			t.Fatalf("tool info: %v", err)
		}
		if info.Name == name {
			return true
		}
	}
	return false
}

// An initial --plan and an interactive plan must have the same worker scope.
// A held standing goal cannot still be advertised as executable after Leave.
func TestTUIPlanningAtStartupRestrictsWorkersAndHoldsTheGoal(t *testing.T) {
	for _, key := range []string{"OPENAI_BASE_URL", "OPENAI_API_KEY", "OPENAI_MODEL"} {
		t.Setenv(key, "")
	}
	setup, err := assembleTUI(t.Context(), []string{"--mock", "--data-dir", t.TempDir(), "--goal", "prior-intent", "--plan", "review-proposal"})
	if err != nil {
		t.Fatal(err)
	}
	defer setup.cleanup()
	s := setup.session
	if !s.Plan.On() || !strings.Contains(s.Instruction, "You are planning") {
		t.Fatal("planning was lost")
	}
	if s.Task != "review-proposal" {
		t.Errorf("planning started with a paused objective as input: %q", s.Task)
	}
	if !containsTool(t, s.Registry.SubAgentTools, "read") || containsTool(t, s.Registry.SubAgentTools, "write") || containsTool(t, s.Registry.SubAgentTools, "exec") {
		t.Error("startup exposed mutation or dropped read")
	}
	for _, on := range []bool{true, false} {
		s.Plan.SetOn(on)
		if strings.Contains(s.Plan.Instruction(), "prior-intent") || containsTool(t, s.Plan.ManagerTools(), engine.ToolCompleteGoal) {
			t.Errorf("held objective is still executable, planning=%v", on)
		}
		if err := s.Switcher.Install(); err != nil {
			t.Fatal(err)
		}
		c := s.Registry.WorkerConfiguration()
		if c.ModelBuilder == nil || c.ModelBuilder("inspector", "id") == nil {
			t.Fatal("missing worker model after switch")
		}
	}
}

// The attached client patches the goal before it sends a plan command.
// Sending the goal instead would lose the actual planning request.
func TestTUIRequestsThePlanBeforeTheStandingGoal(t *testing.T) {
	opts, err := tuiLaunch([]string{"--goal", "work", "--plan", "review"})
	if err != nil || opts.task != "/plan review" || opts.goal != "work" || !opts.interactive {
		t.Fatalf("combined planning launch %+v %v", opts, err)
	}
}
