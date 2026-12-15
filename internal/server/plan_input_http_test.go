package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/LubyRuffy/eino-swarm/internal/tools"
)

// The handler has already observed the thread when it starts reading JSON.
// Another client can leave planning while a large request is still arriving.
type duringPlanningInput struct {
	*strings.Reader
	once   sync.Once
	before func()
}

func (r *duringPlanningInput) Read(b []byte) (int, error) {
	r.once.Do(r.before)
	return r.Reader.Read(b)
}

func (h *harness) planningRequest(method, path, body string, change func()) *httptest.ResponseRecorder {
	h.t.Helper()
	r := &duringPlanningInput{Reader: strings.NewReader(body), before: change}
	req := httptest.NewRequest(method, path, r)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.srv.Config.Handler.ServeHTTP(w, req)
	return w
}

func TestLeavingPlanningDuringSendCannotStartAnExecutionTurn(t *testing.T) {
	for _, endpoint := range []string{"/turns", "/steer", "/deliver"} {
		t.Run(endpoint, func(t *testing.T) {
			h, requests, release := planningQueueModel(t)
			id := h.newThread()
			path := "/api/threads/" + id
			plan := func(on bool) { h.json(http.MethodPatch, path, map[string]any{"plan_mode": on}, http.StatusOK) }
			plan(true)
			before, err := h.app.Store.ListTurns(id)
			if err != nil {
				t.Fatal(err)
			}
			const body = `{"text":"Compare the two routes.","mode":"queue"}`
			w := h.planningRequest(http.MethodPost, path+endpoint, body, func() { plan(false) })
			if w.Code == http.StatusAccepted {
				names := waitPlanWorkerTools(t, requests)
				release()
				turn := h.waitTurnDone(id)
				t.Fatalf("stale mode returned %d, user text %q, write=%t edit=%t exec=%t", w.Code, turn.UserText, slices.Contains(names, "write"), slices.Contains(names, "edit"), slices.Contains(names, "exec"))
			}
			var failure struct{ Code string }
			if w.Code != http.StatusConflict || json.Unmarshal(w.Body.Bytes(), &failure) != nil || failure.Code != "plan_changed" {
				t.Fatalf("unsafe response %d %s", w.Code, w.Body)
			}
			if got, err := h.app.Store.ListTurns(id); err != nil || len(got) != len(before) || len(requests) != 0 {
				t.Fatalf("refusal opened a turn, turns=%d requests=%d err=%v", len(got), len(requests), err)
			}
			plan(true)
			w = h.planningRequest(http.MethodPost, path+endpoint, body, func() {})
			if w.Code != http.StatusAccepted {
				t.Fatalf("planning input rejected: %d %s", w.Code, w.Body)
			}
			names := waitPlanWorkerTools(t, requests)
			if slices.ContainsFunc(tools.MutatingCatalogNames(), func(s string) bool { return slices.Contains(names, s) }) {
				t.Fatal("writable planning request", names)
			}
			release()
			if turn := h.waitTurnDone(id); turn.Status != store.TurnDone {
				t.Fatalf("retry %s", turn.Status)
			}
		})
	}
}

// A toolbar still showing planning on one client can outlive the other
// client's exit. Test both ordinary text and an execution-capable saved row.
func TestStalePlanningComposerCannotSteerOrInterruptAnotherTurn(t *testing.T) {
	h, requests, release := planningQueueModel(t)
	id := h.newThread()
	path := "/api/threads/" + id
	post := func(route string, body map[string]any, status int) map[string]any {
		t.Helper()
		res := h.json(http.MethodPost, path+route, body, status)
		if status == http.StatusConflict && res["code"] != "plan_changed" {
			t.Fatalf("wrong refusal: %v", res)
		}
		return res
	}
	thread := func(on bool) { h.json(http.MethodPatch, path, map[string]any{"plan_mode": on}, http.StatusOK) }
	thread(true)
	thread(false)
	stale := map[string]any{"text": "A second check.", "planning_only": true}
	for _, route := range []string{"/turns", "/steer", "/followups"} {
		post(route, stale, http.StatusConflict)
	}
	post("/turns", map[string]any{"text": "/goal deliver an update", "planning_only": true}, http.StatusConflict)
	if th, err := h.app.Store.GetThread(id); err != nil || th.Goal != "" {
		t.Fatal("stale send activated a goal", err)
	}
	turn := post("/turns", map[string]any{"text": "Start a new operation."}, http.StatusAccepted)["turn"].(map[string]any)["id"].(string)
	if names := waitPlanWorkerTools(t, requests); !slices.Contains(names, "write") {
		t.Fatal("missing writable control", names)
	}
	f := post("/followups", map[string]any{"text": "Existing task."}, http.StatusAccepted)["followup"].(map[string]any)
	row := "/followups/" + f["id"].(string)
	post("/steer", stale, http.StatusConflict)
	post("/followups", stale, http.StatusConflict)
	post(row+"/steer", map[string]any{"planning_only": true}, http.StatusConflict)
	if reply := h.json(http.MethodPatch, path+row, stale, http.StatusConflict); reply["code"] != "plan_changed" {
		t.Fatal(reply)
	}
	for _, mode := range []string{"steer", "interrupt"} {
		post("/deliver", map[string]any{"mode": mode, "expected_turn_id": turn, "text": "A second check.", "planning_only": true}, http.StatusConflict)
		post(row+"/steer", map[string]any{"mode": mode, "expected_turn_id": turn, "planning_only": true}, http.StatusConflict)
	}
	got, err := h.app.Store.GetTurn(turn)
	if err != nil || got.Status != store.TurnRunning {
		t.Fatalf("stale input interrupted turn %+v %v", got, err)
	}
	events, err := h.app.Store.ListTurnEvents(turn)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range events {
		if ev.Kind == "steer" || ev.Kind == "steer_preempted" {
			t.Fatal("an insertion was persisted", ev.Kind)
		}
	}
	pending, err := h.app.Store.ListFollowups(id)
	if err != nil || len(pending) != 1 || pending[0].ID != f["id"] || pending[0].Text != f["text"] || !pending[0].ExecutionAllowed {
		t.Fatalf("unexpected queue: %+v %v", pending, err)
	}
	post("/interrupt", nil, http.StatusAccepted)
	if turn := h.waitTurnDone(id); turn.Status != store.TurnCancelled {
		t.Fatalf("stop failed: %s", turn.Status)
	}
	post(row+"/steer", map[string]any{"planning_only": true}, http.StatusConflict)
	thread(true)
	w := h.planningRequest(http.MethodPatch, path+row, `{"text":"Edit this waiting message."}`, func() { thread(false) })
	if w.Code != http.StatusConflict {
		t.Fatalf("late edit: %d %s", w.Code, w.Body)
	}
	thread(true)
	h.json(http.MethodPatch, path+row, stale, http.StatusOK)
	post(row+"/steer", map[string]any{"planning_only": true}, http.StatusAccepted)
	if names := waitPlanWorkerTools(t, requests); slices.Contains(names, "write") {
		t.Fatal("retry acquired execution", names)
	}
	release()
	if done := h.waitTurnDone(id); done.UserText != stale["text"] || done.Status != store.TurnDone {
		t.Fatalf("wrong row resumed: %+v", done)
	}
}

// A free text answer may target a different question after the user
// switches computers. Keep the live question open on a stale input.
func TestPlanningReplyCannotAnswerAnExecutionQuestion(t *testing.T) {
	provider.SetMockAskUser(true)
	t.Cleanup(func() { provider.SetMockAskUser(false) })
	for _, planning := range []bool{false, true} {
		h := newHarness(t)
		id := h.newThread()
		path := "/api/threads/" + id
		if planning {
			h.json(http.MethodPatch, path, map[string]any{"plan_mode": true}, http.StatusOK)
		}
		res := h.json(http.MethodPost, path+"/turns", map[string]any{"text": "Choose a route."}, http.StatusAccepted)
		turn := res["turn"].(map[string]any)["id"].(string)
		waitHTTPRestartAsk(t, h, id, turn)
		answer := map[string]any{"expected_turn_id": turn, "planning_only": true, "text": "First route."}
		if !planning {
			if r := h.json(http.MethodPost, path+"/answers", answer, http.StatusConflict); r["code"] != "plan_changed" {
				t.Fatal(r)
			}
			answer["planning_only"] = false
		}
		h.json(http.MethodPost, path+"/answers", answer, http.StatusAccepted)
		if done := h.waitTurnDone(id); done.ID != turn || done.Status != store.TurnDone {
			t.Fatalf("question was lost: %+v", done)
		}
	}
}
