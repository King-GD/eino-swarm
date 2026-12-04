package server_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/LubyRuffy/eino-swarm/internal/tools"
	"gorm.io/gorm"
)

func TestPlanChangeDuringSendCannotStartTheOldToolSurface(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		planning, planCommand bool
	}{
		{name: "entering planning", planning: true},
		{name: "leaving planning"},
		{name: "leaving planning entered by the submitted command", planCommand: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, workerTools, releaseWorker := planAdmissionHarness(t)
			id := h.newThread()
			path := "/api/threads/" + id
			input := `{"text":"Inspect the available evidence."}`
			if tc.planCommand {
				input = `{"text":"/plan Inspect the available evidence."}`
			} else {
				h.json(http.MethodPatch, path, map[string]any{"plan_mode": !tc.planning}, http.StatusOK)
			}
			prepared, finishPreparation := pauseAfterPlanSnapshot(t, h)
			submit := planAdmissionRequest(t, h, http.MethodPost, path+"/turns", input)
			waitPlanPreparation(t, prepared)
			h.json(http.MethodPatch, path, map[string]any{"plan_mode": tc.planning}, http.StatusOK)
			finishPreparation()
			status, body := planAdmissionResponse(t, submit)
			if status == http.StatusAccepted {
				// Capture actual worker model tool names on the failing build.
				seen := waitPlanWorkerTools(t, workerTools)
				t.Fatalf("an old tool snapshot started after the plan change: planning=%v worker tools=%v", tc.planning, seen)
			}
			if status != http.StatusConflict || !strings.Contains(body, "plan_changed") {
				t.Fatalf("stale plan response=%d %s", status, body)
			}
			if turns, err := h.app.Store.ListTurns(id); err != nil || len(turns) != 0 {
				t.Fatalf("refusal left a turn: %+v error=%v", turns, err)
			}
			h.json(http.MethodPost, path+"/turns", map[string]any{"text": "Inspect the available evidence."}, http.StatusAccepted)
			seen := waitPlanWorkerTools(t, workerTools)
			if !slices.Contains(seen, "read_file") && !slices.Contains(seen, "read") {
				t.Fatalf("the accepted turn lost read tools: %v", seen)
			}
			if mutating := slices.ContainsFunc(tools.MutatingCatalogNames(), func(name string) bool {
				return slices.Contains(seen, name)
			}); mutating == tc.planning {
				t.Fatalf("the worker did not use the accepted mode: planning=%v tools=%v", tc.planning, seen)
			}
			h.json(http.MethodPatch, path, map[string]any{"plan_mode": !tc.planning}, http.StatusConflict)
			releaseWorker()
			if got := h.waitTurnDone(id); got.Status != store.TurnDone {
				t.Fatalf("accepted turn did not finish: %+v", got)
			}
		})
	}
}

func TestImplementPlanCannotRollBackANewerPlanAfterLosingAdmission(t *testing.T) {
	h, workerTools, releaseWorker := planAdmissionHarness(t)
	id := h.newThread()
	path := "/api/threads/" + id
	h.json(http.MethodPatch, path, map[string]any{"plan_mode": true, "plan_markdown": "# First draft"}, http.StatusOK)
	prepared, finishPreparation := pauseAfterPlanSnapshot(t, h)
	implement := planAdmissionRequest(t, h, http.MethodPost, path+"/plan/implement", "")
	waitPlanPreparation(t, prepared)
	before := h.json(http.MethodGet, path, nil, http.StatusOK)["thread"].(map[string]any)
	// A competing client edits the current plan and starts a planning turn.
	h.json(http.MethodPatch, path, map[string]any{"plan_mode": true, "plan_markdown": "# Second draft"}, http.StatusOK)
	h.json(http.MethodPost, path+"/turns", map[string]any{"text": "Review my revised draft."}, http.StatusAccepted)
	waitPlanWorkerTools(t, workerTools)
	finishPreparation()
	status, body := planAdmissionResponse(t, implement)
	if status != http.StatusConflict {
		t.Fatalf("the losing implementation response=%d %s", status, body)
	}
	after := h.json(http.MethodGet, path, nil, http.StatusOK)["thread"].(map[string]any)
	if before["plan_mode"] != true || after["plan_mode"] != true || after["plan_markdown"] != "# Second draft" {
		t.Fatalf("implementation published a tentative mode or rolled back a newer draft: before=%+v after=%+v", before, after)
	}
	if turns, err := h.app.Store.ListTurns(id); err != nil || len(turns) != 1 {
		t.Fatalf("the losing implementation created another turn: %+v error=%v", turns, err)
	}
	releaseWorker()
	if got := h.waitTurnDone(id); got.Status != store.TurnDone {
		t.Fatalf("the admitted planning turn did not finish: %+v", got)
	}
}

func TestImplementPlanRejectsAChangedDraftWithoutStartingTheModel(t *testing.T) {
	h, workerTools, releaseWorker := planAdmissionHarness(t)
	id := h.newThread()
	path := "/api/threads/" + id
	h.json(http.MethodPatch, path, map[string]any{"plan_mode": true, "plan_markdown": "# First draft"}, http.StatusOK)
	prepared, finishPreparation := pauseAfterPlanSnapshot(t, h)
	implement := planAdmissionRequest(t, h, http.MethodPost, path+"/plan/implement", "")
	waitPlanPreparation(t, prepared)
	h.json(http.MethodPatch, path, map[string]any{"plan_markdown": "# Current draft"}, http.StatusOK)
	finishPreparation()
	status, body := planAdmissionResponse(t, implement)
	if status != http.StatusConflict || !strings.Contains(body, "plan_changed") {
		t.Fatalf("the stale plan edit response=%d %s", status, body)
	}
	if turns, err := h.app.Store.ListTurns(id); err != nil || len(turns) != 0 {
		t.Fatalf("the stale plan was admitted: %+v error=%v", turns, err)
	}
	h.json(http.MethodPost, path+"/plan/implement", nil, http.StatusAccepted)
	seen := waitPlanWorkerTools(t, workerTools)
	if !slices.ContainsFunc(tools.MutatingCatalogNames(), func(name string) bool { return slices.Contains(seen, name) }) {
		t.Fatalf("implementing the latest draft did not remount execution tools: %v", seen)
	}
	state := h.json(http.MethodGet, path, nil, http.StatusOK)["thread"].(map[string]any)
	if state["plan_mode"] != false || state["plan_markdown"] != "# Current draft" {
		t.Fatalf("the admitted turn lost the accepted plan state: %+v", state)
	}
	releaseWorker()
	if got := h.waitTurnDone(id); got.Status != store.TurnDone {
		t.Fatalf("the accepted plan did not complete: %+v", got)
	}
}

func TestImplementPlanRemountsWorkerTaskPanelTools(t *testing.T) {
	for _, tc := range []struct {
		name       string
		implements bool
	}{
		{name: "planning"},
		{name: "implementation", implements: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, workerTools, releaseWorker := planAdmissionHarness(t)
			if err := h.app.Config.Update(func(cfg *config.Config) error {
				enabled := true
				cfg.TaskPanels.Enabled = &enabled
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			id := h.newThread()
			path := "/api/threads/" + id
			h.json(http.MethodPatch, path, map[string]any{"plan_mode": true, "plan_markdown": "# Inspect the current evidence"}, http.StatusOK)
			if tc.implements {
				h.json(http.MethodPost, path+"/plan/implement", nil, http.StatusAccepted)
			} else {
				h.json(http.MethodPost, path+"/turns", map[string]any{"text": "Review the draft."}, http.StatusAccepted)
			}
			seen := waitPlanWorkerTools(t, workerTools)
			if !slices.Contains(seen, "read_panel_state") {
				t.Fatalf("the worker lost the task panel reader: %v", seen)
			}
			for _, name := range []string{"open_task_panel", "publish_panel_update", "run_panel_source"} {
				if slices.Contains(seen, name) != tc.implements {
					t.Errorf("tool %s offered=%t during %s: %v", name, !tc.implements, tc.name, seen)
				}
			}
			releaseWorker()
			if got := h.waitTurnDone(id); got.Status != store.TurnDone {
				t.Fatalf("the admitted turn did not finish: %+v", got)
			}
		})
	}
}

func TestImplementPlanRequiresADurableAcceptanceMarker(t *testing.T) {
	h, workerTools, releaseWorker := planAdmissionHarness(t)
	id := h.newThread()
	path := "/api/threads/" + id
	const draft = "# Plan being reviewed"
	h.json(http.MethodPatch, path, map[string]any{"plan_mode": true, "plan_markdown": draft}, http.StatusOK)
	db := h.app.Store.DB()
	if err := db.Exec(`CREATE TRIGGER refuse_plan_marker BEFORE INSERT ON events
		WHEN NEW.kind = 'plan_implemented' BEGIN SELECT RAISE(ABORT, 'fixture refused plan marker'); END`).Error; err != nil {
		t.Fatal(err)
	}
	// Acknowledging without the marker would let a restart recover this turn
	// as an ordinary human message and drop the plan execution guards.
	refused := h.json(http.MethodPost, path+"/plan/implement", nil, http.StatusBadRequest)
	if message, ok := refused["error"].(string); !ok || !strings.Contains(message, "fixture refused plan marker") {
		t.Fatalf("lost the original admission error: %+v", refused)
	}
	state := h.json(http.MethodGet, path, nil, http.StatusOK)["thread"].(map[string]any)
	if state["plan_mode"] != true || state["plan_markdown"] != draft {
		t.Fatalf("a refused marker changed the accepted plan: %+v", state)
	}
	if turns, err := h.app.Store.ListTurns(id); err != nil || len(turns) != 0 {
		t.Fatalf("a refused marker left an executable turn: %+v error=%v", turns, err)
	}
	if err := db.Exec("DROP TRIGGER refuse_plan_marker").Error; err != nil {
		t.Fatal(err)
	}
	h.json(http.MethodPost, path+"/plan/implement", nil, http.StatusAccepted)
	waitPlanWorkerTools(t, workerTools)
	releaseWorker()
	if got := h.waitTurnDone(id); got.Status != store.TurnDone {
		t.Fatalf("the accepted execution did not finish: %+v", got)
	}
	events, err := h.app.Store.ListEvents(id, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	markers := 0
	for _, event := range events {
		if event.Kind == "plan_implemented" {
			markers++
		}
	}
	if markers != 1 {
		t.Fatalf("expected one durable plan acceptance, got %d", markers)
	}
}

func TestPlanSaveAndImplementCannotDisagreeOnTheAcceptedDraft(t *testing.T) {
	h, workerTools, releaseWorker := planAdmissionHarness(t)
	id := h.newThread()
	path := "/api/threads/" + id
	h.json(http.MethodPatch, path, map[string]any{"plan_mode": true, "plan_markdown": "# Original draft"}, http.StatusOK)
	saving, allowSave := make(chan struct{}), make(chan struct{})
	var reads atomic.Int32
	var once sync.Once
	releaseSave := func() { once.Do(func() { close(allowSave) }) }
	t.Cleanup(releaseSave)
	if err := h.app.Store.DB().Callback().Query().After("gorm:query").
		Register("hold_plan_save", func(tx *gorm.DB) {
			if row, ok := tx.Statement.Dest.(*store.Thread); ok && row.ID == id && reads.Add(1) == 2 {
				// The editor has passed its own planning check after the
				// route lookup but has yet to write the file or the row.
				close(saving)
				<-allowSave
			}
		}); err != nil {
		t.Fatal(err)
	}
	prepared, finishPreparation := pauseAfterPlanSnapshot(t, h)
	edit := planAdmissionRequest(t, h, http.MethodPatch, path, `{"plan_markdown":"# Latest draft"}`)
	waitPlanPreparation(t, saving)
	implement := planAdmissionRequest(t, h, http.MethodPost, path+"/plan/implement", "")
	waitPlanPreparation(t, prepared)
	finishPreparation()
	// Keep the original read/Stop paths responsive while the save owns only
	// the plan lock and the implementation is waiting to claim the slot.
	h.json(http.MethodGet, path, nil, http.StatusOK)
	h.json(http.MethodPost, path+"/interrupt", nil, http.StatusConflict)
	select {
	case response := <-implement:
		t.Fatalf("implementation overtook the draft save: %+v", response)
	case <-time.After(250 * time.Millisecond):
	}
	releaseSave()
	if status, body := planAdmissionResponse(t, edit); status != http.StatusOK {
		t.Fatalf("saving the current draft=%d %s", status, body)
	}
	if status, body := planAdmissionResponse(t, implement); status != http.StatusConflict || !strings.Contains(body, "plan_changed") {
		t.Fatalf("implementing an obsolete draft=%d %s", status, body)
	}
	h.json(http.MethodPost, path+"/plan/implement", nil, http.StatusAccepted)
	waitPlanWorkerTools(t, workerTools)
	state := h.json(http.MethodGet, path, nil, http.StatusOK)["thread"].(map[string]any)
	if state["plan_mode"] != false || state["plan_markdown"] != "# Latest draft" {
		t.Fatalf("the final execute turn lost the accepted plan: %+v", state)
	}
	releaseWorker()
	if got := h.waitTurnDone(id); got.Status != store.TurnDone {
		t.Fatalf("the accepted execution did not finish: %+v", got)
	}
}

func planAdmissionHarness(t *testing.T) (*harness, <-chan []string, func()) {
	t.Helper()
	workerTools := make(chan []string, 4)
	allowWorker := make(chan struct{})
	var once sync.Once
	releaseWorker := func() { once.Do(func() { close(allowWorker) }) }
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Stream   bool
			Tools    []struct{ Function struct{ Name string } }
			Messages []struct {
				Role, Content string
				ToolCallID    string `json:"tool_call_id"`
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if len(input.Messages) > 0 && strings.HasPrefix(input.Messages[0].Content, "## Schedule answer claims") {
			slashReply(w, input.Stream, map[string]any{"content": `{"claims":[]}`}, "stop")
			return
		}
		var names []string
		for _, tool := range input.Tools {
			names = append(names, tool.Function.Name)
		}
		if !slices.Contains(names, "spawn_agent") {
			if len(names) > 0 {
				workerTools <- names
				select {
				case <-allowWorker:
				case <-r.Context().Done():
					return
				}
			}
			slashReply(w, input.Stream, map[string]any{"content": "Evidence inspected."}, "stop")
			return
		}
		var agentID string
		for _, msg := range input.Messages {
			switch msg.ToolCallID {
			case "plan-admission-spawn":
				var result struct {
					AgentID string `json:"agent_id"`
				}
				_ = json.Unmarshal([]byte(msg.Content), &result)
				agentID = result.AgentID
			case "plan-admission-wait":
				slashReply(w, input.Stream, map[string]any{"content": "Evidence inspected."}, "stop")
				return
			}
		}
		id, name, args := "plan-admission-spawn", "spawn_agent", `{"role":"reviewer","task":"Inspect the available evidence"}`
		if agentID != "" {
			id, name = "plan-admission-wait", "wait_agents"
			body, _ := json.Marshal(map[string]any{"agent_ids": []string{agentID}, "timeout_s": 8})
			args = string(body)
		}
		slashReply(w, input.Stream, map[string]any{"tool_calls": []any{map[string]any{
			"index": 0, "id": id, "type": "function",
			"function": map[string]any{"name": name, "arguments": args},
		}}}, "tool_calls")
	}))
	t.Cleanup(model.Close)
	h, _ := newRestartAskHTTPHarness(t, t.TempDir(), model.URL)
	t.Cleanup(releaseWorker)
	return h, workerTools, releaseWorker
}

func pauseAfterPlanSnapshot(t *testing.T, h *harness) (<-chan struct{}, func()) {
	t.Helper()
	entered, allow := make(chan struct{}), make(chan struct{})
	var waitOnce, releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(allow) }) }
	t.Cleanup(release)
	if err := h.app.Store.DB().Callback().Query().After("gorm:query").
		Register("hold_after_plan_snapshot", func(tx *gorm.DB) {
			if tx.Statement.Table == "messages" {
				// Later queries may belong to the accepted competing request.
				ran := false
				waitOnce.Do(func() { close(entered); ran = true })
				if ran {
					<-allow
				}
			}
		}); err != nil {
		t.Fatal(err)
	}
	return entered, release
}

func waitPlanPreparation(t *testing.T, entered <-chan struct{}) {
	t.Helper()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the original request did not reach preparation")
	}
}

func waitPlanWorkerTools(t *testing.T, workerTools <-chan []string) []string {
	t.Helper()
	select {
	case seen := <-workerTools:
		return seen
	case <-time.After(8 * time.Second):
		t.Fatal("the actual worker model received no request")
		return nil
	}
}

type planAdmissionReply struct {
	status int
	body   string
	err    error
}

func planAdmissionRequest(t *testing.T, h *harness, method, path, body string) <-chan planAdmissionReply {
	t.Helper()
	result := make(chan planAdmissionReply, 1)
	req, err := http.NewRequestWithContext(t.Context(), method, h.srv.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	go func() {
		resp, err := h.srv.Client().Do(req)
		if err != nil {
			result <- planAdmissionReply{err: err}
			return
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(resp.Body)
		result <- planAdmissionReply{status: resp.StatusCode, body: string(raw), err: err}
	}()
	return result
}

func planAdmissionResponse(t *testing.T, send <-chan planAdmissionReply) (int, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	select {
	case response := <-send:
		if response.err != nil {
			t.Fatal(response.err)
		}
		return response.status, response.body
	case <-ctx.Done():
		t.Fatal("the HTTP plan request did not return")
		return 0, ""
	}
}
