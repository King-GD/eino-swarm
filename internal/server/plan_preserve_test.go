package server_test

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/LubyRuffy/eino-swarm/internal/engine"
)

// An edit ending in a qualification must not leave an executable prefix.
func TestPlanEditKeepsTheEntireDraftOrRejectsIt(t *testing.T) {
	h, tools, release := planAdmissionHarness(t)
	id := h.newThread()
	path := "/api/threads/" + id
	const saved = "# Review"
	h.json(http.MethodPatch, path, map[string]any{"plan_mode": true, "plan_markdown": saved}, http.StatusOK)
	exact := strings.Repeat("🧮", engine.PlanMaxRunes-1) + "完"
	body, err := json.Marshal(map[string]string{"plan_markdown": exact + "\n\nOnly after a separate review."})
	if err != nil {
		t.Fatal(err)
	}
	status, _ := planAdmissionResponse(t, planAdmissionRequest(t, h, http.MethodPatch, path, string(body)))
	th, err := h.app.Store.GetThread(id)
	if err != nil {
		t.Fatal(err)
	}
	if status != http.StatusBadRequest || th.PlanMarkdown != saved || !th.PlanMode {
		t.Fatalf("overlong save HTTP %d, persisted %d runes, ellipsis=%v, retained full suffix=%v", status, utf8.RuneCountInString(th.PlanMarkdown), strings.HasSuffix(th.PlanMarkdown, " …"), strings.HasSuffix(th.PlanMarkdown, "review."))
	}
	filename := h.app.Config.ThreadPlanFile(id)
	if data, err := os.ReadFile(filename); err != nil || string(data) != saved {
		t.Fatalf("changed prior plan, bytes %d, err %v", len(data), err)
	}
	h.json(http.MethodPatch, path, map[string]any{"plan_markdown": "\n" + exact + "\n"}, http.StatusOK)
	if data, err := os.ReadFile(filename); err != nil || string(data) != exact {
		t.Fatalf("lost end of valid plan, bytes %d, err %v", len(data), err)
	}
	h.json(http.MethodPost, path+"/plan/implement", map[string]any{"expected_plan_markdown": exact}, http.StatusAccepted)
	_ = waitPlanWorkerTools(t, tools)
	release()
	if turn := h.waitTurnDone(id); !turn.MatchesImplementation(exact) {
		t.Fatal("approval lost valid last rune")
	}
}

// Earlier versions appended an ellipsis after clipping. Even a client that
// chooses the latest draft cannot approve a stored plan above the limit.
func TestPlanAbovePublishLimitNeedsANewCompleteSave(t *testing.T) {
	h, tools, release := planAdmissionHarness(t)
	id := h.newThread()
	path := "/api/threads/" + id
	h.json(http.MethodPatch, path, map[string]any{"plan_mode": true}, http.StatusOK)
	prefix := strings.Repeat("a", engine.PlanMaxRunes) + " …"
	if err := h.app.Store.UpdateThread(id, map[string]any{"plan_markdown": prefix}); err != nil {
		t.Fatal(err)
	}
	status, _ := planAdmissionResponse(t, planAdmissionRequest(t, h, http.MethodPost, path+"/plan/implement", "{}"))
	if status == http.StatusAccepted {
		_ = waitPlanWorkerTools(t, tools)
		release()
		turn := h.waitTurnDone(id)
		t.Fatalf("admitted clipped draft, HTTP %d, turn %s, matched prefix %t", status, turn.Status, turn.MatchesImplementation(prefix))
	}
	if status != http.StatusBadRequest {
		t.Fatalf("HTTP %d", status)
	}
	if turns, err := h.app.Store.ListTurns(id); err != nil || len(turns) != 0 {
		t.Fatalf("turns %d %v", len(turns), err)
	}
	if th, err := h.app.Store.GetThread(id); err != nil || !th.PlanMode || th.PlanMarkdown != prefix {
		t.Fatalf("discarded draft %v", err)
	}
}
