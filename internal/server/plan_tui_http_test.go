package server_test

import (
	"github.com/LubyRuffy/eino-swarm/internal/tools"
	"github.com/LubyRuffy/eino-swarm/internal/tui"
	"slices"
	"testing"
)

// The normal terminal connects to the shared engine. Test that path with
// a real delegated worker as well as the standalone session tests.
func TestTerminalPlanRequestPausesGoalAndRestrictsTheWorker(t *testing.T) {
	h, workerTools, releaseWorker := planAdmissionHarness(t)
	client := tui.NewClient(h.srv.URL)
	cfg := tui.ClientConfig{Task: "/plan Review the pending items.", Plan: "Review the pending items.", Goal: "Continue the catalog.", Interactive: true}
	id, err := client.OpenThread(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Send(t.Context(), id, cfg.Task, false); err != nil {
		t.Fatal(err)
	}
	names := waitPlanWorkerTools(t, workerTools)
	releaseWorker()
	if !slices.Contains(names, "read") || slices.ContainsFunc(tools.MutatingCatalogNames(), func(name string) bool { return slices.Contains(names, name) }) {
		t.Errorf("worker tools %v", names)
	}
	turn := h.waitTurnDone(id)
	th, err := h.app.Store.GetThread(id)
	if err != nil {
		t.Fatal(err)
	}
	if turn.UserText != cfg.Plan || !th.PlanMode || !th.GoalCapped || th.Goal != cfg.Goal {
		t.Fatalf("wrong plan or goal state %q %t %t", turn.UserText, th.PlanMode, th.GoalCapped)
	}
}
