package server_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/LubyRuffy/eino-swarm/internal/tools"
)

// Stop preserves waiting work. Leaving planning must not turn a retained
// planning message into an instruction to a write-capable manager.
func TestPlanningFollowupCannotJoinAnExecutionTurn(t *testing.T) {
	for _, mode := range []string{"idle", "steer", "interrupt"} {
		t.Run(mode, func(t *testing.T) {
			h, inputs, release := planningQueueModel(t)
			id := h.newThread()
			path := "/api/threads/" + id
			setPlan := func(on bool) { h.json(http.MethodPatch, path, map[string]any{"plan_mode": on}, http.StatusOK) }
			mutating := func(names []string) bool {
				return slices.ContainsFunc(tools.MutatingCatalogNames(), func(s string) bool { return slices.Contains(names, s) })
			}
			start := func(text string, planning bool) string {
				turn := h.json(http.MethodPost, path+"/turns", map[string]any{"text": text}, http.StatusAccepted)["turn"].(map[string]any)
				if names := waitPlanWorkerTools(t, inputs); mutating(names) == planning {
					t.Fatalf("unexpected manager tools, planning=%t: %v", planning, names)
				}
				return turn["id"].(string)
			}
			stop := func() {
				h.json(http.MethodPost, path+"/interrupt", nil, http.StatusAccepted)
				if got := h.waitTurnDone(id); got.Status != store.TurnCancelled {
					t.Fatalf("stop: %s", got.Status)
				}
			}
			setPlan(true)
			start("Inspect current records.", true)
			item := enqueueWhileRunning(t, h, id, "Check a second record.")
			fid := item["id"].(string)
			stop()
			setPlan(false)
			var body any
			if mode != "idle" {
				active := start("Process a separate request.", false)
				body = map[string]any{"mode": mode, "expected_turn_id": active}
			}
			endpoint := path + "/followups/" + fid + "/steer"
			res := h.do(http.MethodPost, endpoint, body)
			raw, err := io.ReadAll(res.Body)
			res.Body.Close()
			var refusal struct{ Code string }
			if res.StatusCode == http.StatusAccepted && mode == "idle" {
				names := waitPlanWorkerTools(t, inputs)
				t.Fatalf("queued planning request started a new turn: status=%d mutating=%t tools=%v", res.StatusCode, mutating(names), names)
			}
			if err != nil || res.StatusCode != http.StatusConflict || json.Unmarshal(raw, &refusal) != nil || refusal.Code != "followup_planning_required" {
				t.Fatalf("unsafe delivery response: %d %s %v", res.StatusCode, raw, err)
			}
			if mode != "idle" {
				stop()
			}
			pending, err := h.app.Store.ListFollowups(id)
			if err != nil || len(pending) != 1 || pending[0].ID != fid || pending[0].Text != item["text"] {
				t.Fatalf("waiting row lost: %v %v", pending, err)
			}
			setPlan(true)
			h.json(http.MethodPost, endpoint, nil, http.StatusAccepted)
			if names := waitPlanWorkerTools(t, inputs); mutating(names) {
				t.Fatalf("writable retry: %v", names)
			}
			release()
			if turn := h.waitTurnDone(id); turn.Status != store.TurnDone || turn.UserText != item["text"] {
				t.Fatalf("wrong retry: %+v", turn)
			}
			if pending, err := h.app.Store.ListFollowups(id); err != nil || len(pending) != 0 {
				t.Fatalf("retry duplicated: %v %v", pending, err)
			}
		})
	}
}

// Pause only the manager HTTP request. Worker roles can independently be
// read-only even when the manager can write.
func planningQueueModel(t *testing.T) (*harness, <-chan []string, func()) {
	t.Helper()
	names := make(chan []string, 12)
	done := make(chan struct{})
	var once sync.Once
	release := func() { once.Do(func() { close(done) }) }
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Stream bool
			Tools  []struct{ Function struct{ Name string } }
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		var tools []string
		for _, tool := range in.Tools {
			tools = append(tools, tool.Function.Name)
		}
		if !slices.Contains(tools, "spawn_agent") {
			slashReply(w, in.Stream, map[string]any{"content": `{"claims":[]}`}, "stop")
			return
		}
		names <- tools
		select {
		case <-r.Context().Done():
			return
		case <-done:
		}
		slashReply(w, in.Stream, map[string]any{"content": "Reviewed."}, "stop")
	}))
	t.Cleanup(model.Close)
	h, _ := newRestartAskHTTPHarness(t, t.TempDir(), model.URL)
	t.Cleanup(release)
	return h, names, release
}

// A client seeing a new user message may remove an ordinary queued
// duplicate. Every route that supplies a row must distinguish a retained
// planning request, including when it has since been edited outside planning.
func TestFollowupReceiptsPreservePlanningAcrossIdenticalMessages(t *testing.T) {
	h, input, release := planningQueueModel(t)
	defer release()
	id := h.newThread()
	base := "/api/threads/" + id
	path := base + "/followups"
	check := func(item map[string]any, want bool) {
		t.Helper()
		if item["planning_only"] != want || item["id"] == "" || item["execution_allowed"] != nil {
			t.Errorf("planning=%v, receipt %+v", want, item)
		}
	}
	text := "Compare the latest updates"
	var retained string
	for _, planning := range []bool{true, false} {
		h.json(http.MethodPatch, base, map[string]any{"plan_mode": planning}, http.StatusOK)
		h.json(http.MethodPost, base+"/turns", map[string]any{"text": "Check the inventory"}, http.StatusAccepted)
		waitPlanWorkerTools(t, input)
		form := map[string]any{"text": text, "planning_only": false}
		item := h.json(http.MethodPost, path, form, http.StatusAccepted)["followup"].(map[string]any)
		check(item, planning)
		if planning {
			retained = item["id"].(string)
		}
		check(h.json(http.MethodPost, base+"/deliver", map[string]any{"mode": "queue", "text": text}, http.StatusAccepted)["followup"].(map[string]any), planning)
		h.json(http.MethodPost, base+"/interrupt", nil, http.StatusAccepted)
		if h.waitTurnDone(id).Status != store.TurnCancelled {
			t.Fatal("manager did not stop")
		}
	}
	check(h.json(http.MethodPatch, path+"/"+retained, map[string]any{"text": text}, http.StatusOK)["followup"].(map[string]any), true)
	items := h.json(http.MethodGet, path, nil, http.StatusOK)["followups"].([]any)
	if len(items) != 4 {
		t.Fatalf("queue length %d", len(items))
	}
	for i, want := range []bool{true, false, false, true} {
		check(items[i].(map[string]any), want)
	}
}
