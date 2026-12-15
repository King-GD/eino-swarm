package server_test

import (
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// Saving the file can succeed before the first database write fails.
// The file is then invisible to the plan editor. Implement must never
// treat that invisible text as the draft the user just reviewed.
func TestImplementCannotExecuteAnUnpublishedDraft(t *testing.T) {
	h, tools, release := planAdmissionHarness(t)
	id := h.newThread()
	path := "/api/threads/" + id
	h.json(http.MethodPatch, path, map[string]any{"plan_mode": true}, http.StatusOK)
	db := h.app.Store.DB()
	if err := db.Exec(`CREATE TRIGGER refuse_plan_draft BEFORE UPDATE OF plan_markdown ON threads BEGIN SELECT RAISE(ABORT, 'draft unavailable'); END`).Error; err != nil {
		t.Fatal(err)
	}
	const uncommitted = "# Uncommitted"
	refused := h.json(http.MethodPatch, path, map[string]any{"plan_markdown": uncommitted}, http.StatusBadRequest)
	if msg, ok := refused["error"].(string); !ok || !strings.Contains(msg, "draft unavailable") {
		t.Fatal(refused)
	}
	if err := db.Exec("DROP TRIGGER refuse_plan_draft").Error; err != nil {
		t.Fatal(err)
	}
	state := h.json(http.MethodGet, path, nil, http.StatusOK)["thread"].(map[string]any)
	if state["plan_mode"] != true || state["plan_markdown"] != nil && state["plan_markdown"] != "" {
		t.Fatalf("visible draft %v", state["plan_markdown"])
	}
	file := h.app.Config.ThreadPlanFile(id)
	if data, err := os.ReadFile(file); err != nil || string(data) != uncommitted {
		t.Fatalf("could not reproduce partial save %q %v", data, err)
	}
	status, body := planAdmissionResponse(t, planAdmissionRequest(t, h, http.MethodPost, path+"/plan/implement", ""))
	if status == http.StatusAccepted {
		seen := waitPlanWorkerTools(t, tools)
		release()
		h.waitTurnDone(id)
		t.Fatalf("unpublished plan started, status %d, worker offered write %t", status, slices.Contains(seen, "write"))
	}
	if status != http.StatusBadRequest || !strings.Contains(body, "no plan") {
		t.Fatalf("admission status=%d body=%s", status, body)
	}
	if turns, err := h.app.Store.ListTurns(id); err != nil || len(turns) != 0 {
		t.Fatalf("unexpected turn %v %v", turns, err)
	}
	if th, err := h.app.Store.GetThread(id); err != nil || !th.PlanMode || th.PlanMarkdown != "" {
		t.Fatal("planning state changed", err)
	}
	const approved = "# Reviewed"
	h.json(http.MethodPatch, path, map[string]any{"plan_markdown": approved}, http.StatusOK)
	if err := os.WriteFile(file, []byte(uncommitted), 0o600); err != nil {
		t.Fatal(err)
	}
	h.json(http.MethodPost, path+"/plan/implement", nil, http.StatusAccepted)
	seen := waitPlanWorkerTools(t, tools)
	release()
	if !slices.Contains(seen, "write") {
		t.Fatal("normal implementation lost worker write")
	}
	if got := h.waitTurnDone(id); got.Status != store.TurnDone || !got.MatchesImplementation(approved) {
		t.Fatalf("wrong approved plan %v", got.Status)
	}
}
