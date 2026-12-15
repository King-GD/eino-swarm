package server_test

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/engine"
)

// Two editors start from the same draft. A blur in the older editor must
// never silently undo a newer restriction or emit a misleading update.
func TestPlanEditCannotReplaceAnUnseenRevision(t *testing.T) {
	h, _, _ := planAdmissionHarness(t)
	id := h.newThread()
	path := "/api/threads/" + id
	const original = "# Draft\n\nRead the changes."
	const newer = "# Revised\n\nWait for review."
	h.json(http.MethodPatch, path, map[string]any{"plan_mode": true}, http.StatusOK)
	patch := func(base, next string, code int) {
		t.Helper()
		response := h.json(http.MethodPatch, path, map[string]any{"expected_plan_markdown": base, "plan_markdown": next}, code)
		if code == http.StatusConflict && response["code"] != "plan_changed" {
			t.Fatal("missing refresh signal", response)
		}
	}
	patch("", original, http.StatusOK)
	patch(original, newer, http.StatusOK)
	for _, stale := range []string{original, "", newer + " ", strings.ReplaceAll(newer, "\n", "\r\n")} {
		patch(stale, "# Stale", http.StatusConflict)
	}
	for _, invalid := range []string{
		`{"plan_markdown":"a","expected_plan_markdown":null}`,
		`{"plan_markdown":"a","expected_plan_markdown":true}`,
		`{"plan_markdown":"a","expected_plan_markdown":"b","expected_plan_markdown":"c"}`,
		`{"plan_markdown":"a","plan_markdown":"b","expected_plan_markdown":"c"}`,
		`{"expected_plan_markdown":"a"}`,
		`{"expected_plan_markdown":"a","plan_markdown":"b","plan_mode":false}`,
		`{"expected_plan_markdown":"a","plan_markdown":"b","title":"unintended"}`,
		`{"expected_plan_markdown":"a","plan_markdown":"b"}{}`,
	} {
		status, _ := planAdmissionResponse(t, planAdmissionRequest(t, h, http.MethodPatch, path, invalid))
		if status != http.StatusBadRequest {
			t.Fatalf("invalid conditional edit got %d for %s", status, invalid)
		}
	}
	th, err := h.app.Store.GetThread(id)
	if err != nil || !th.PlanMode || th.PlanMarkdown != newer || th.Title == "unintended" {
		t.Fatalf("draft or mode changed %v", err)
	}
	if data, err := os.ReadFile(h.app.Config.ThreadPlanFile(id)); err != nil || string(data) != newer {
		t.Fatalf("file changed: %q %v", data, err)
	}
	events, err := h.app.Store.ListEvents(id, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, event := range events {
		if event.Kind == engine.KindPlanUpdated {
			count++
		}
	}
	if count != 2 {
		t.Fatalf("got %d successful updates", count)
	}
	patch(newer, "# Third", http.StatusOK)
	h.json(http.MethodPatch, path, map[string]any{"plan_mode": false}, http.StatusOK)
	patch("# Third", "late", http.StatusConflict)
	if turns, err := h.app.Store.ListTurns(id); err != nil || len(turns) != 0 {
		t.Fatalf("started work during edit: %v", err)
	}
}

func TestOnlyOneConcurrentPlanSaveMayUseTheSameBasis(t *testing.T) {
	h, _, _ := planAdmissionHarness(t)
	id := h.newThread()
	path := "/api/threads/" + id
	h.json(http.MethodPatch, path, map[string]any{"plan_mode": true, "plan_markdown": "# Open"}, http.StatusOK)
	results := make([]<-chan planAdmissionReply, 2)
	for i, next := range []string{"# First", "# Second"} {
		body, err := json.Marshal(map[string]string{"plan_markdown": next, "expected_plan_markdown": "# Open"})
		if err != nil {
			t.Fatal(err)
		}
		results[i] = planAdmissionRequest(t, h, http.MethodPatch, path, string(body))
	}
	statuses := map[int]int{}
	for _, pending := range results {
		status, _ := planAdmissionResponse(t, pending)
		statuses[status]++
	}
	if statuses[200] != 1 || statuses[409] != 1 {
		t.Fatalf("expected one save and one conflict, got %v", statuses)
	}
	th, err := h.app.Store.GetThread(id)
	if err != nil || (th.PlanMarkdown != "# First" && th.PlanMarkdown != "# Second") {
		t.Fatalf("bad winning draft %v", err)
	}
	if data, err := os.ReadFile(h.app.Config.ThreadPlanFile(id)); err != nil || string(data) != th.PlanMarkdown {
		t.Fatalf("file and published plan diverged %v", err)
	}
}
