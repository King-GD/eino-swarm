package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestInvalidAskLeavesAToolErrorAndOnlyTheCorrectedQuestionWaits(t *testing.T) {
	for _, key := range []string{"OPENAI_BASE_URL", "OPENAI_API_KEY", "OPENAI_MODEL"} {
		t.Setenv(key, "")
	}
	const invalid = `{"questions":[{"id":"scope","prompt":"Which scope?","options":[{"id":"brief","label":"Brief"},{"id":"other","label":"Anything else"}]}]}`
	const corrected = `{"questions":[{"id":"scope","prompt":"Which scope?","options":[{"id":"brief","label":"Brief"},{"id":"full","label":"Full"},{"id":"other","label":"Anything else"}]}]}`
	var requests atomic.Int32
	type message struct {
		Role, Content string
		ToolCallID    string `json:"tool_call_id"`
	}
	continuation := make(chan []message, 1)
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Stream   bool
			Tools    []struct{ Function struct{ Name string } }
			Messages []message
		}
		if len(req.Messages) > 0 && strings.HasPrefix(req.Messages[0].Content, "## Schedule answer claims") {
			slashReply(w, req.Stream, map[string]any{"content": `{"claims":[]}`}, "stop")
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		for _, tool := range req.Tools {
			if tool.Function.Name != "ask_user" {
				continue
			}
			step := requests.Add(1)
			if step <= 2 {
				id, args := "ask-invalid", invalid
				if step == 2 {
					id, args = "ask-corrected", corrected
				}
				slashReply(w, req.Stream, map[string]any{"tool_calls": []any{map[string]any{
					"index": 0, "id": id, "type": "function",
					"function": map[string]any{"name": "ask_user", "arguments": args},
				}}}, "tool_calls")
				return
			}
			if step == 3 {
				continuation <- req.Messages
			}
			break
		}
		slashReply(w, req.Stream, map[string]any{"content": "Recorded the scope."}, "stop")
	}))
	t.Cleanup(model.Close)
	h, _ := newRestartAskHTTPHarness(t, t.TempDir(), model.URL)
	thread := h.json(http.MethodPost, "/api/threads", map[string]any{"title": "Question admission"},
		http.StatusCreated)["thread"].(map[string]any)["id"].(string)
	started := h.json(http.MethodPost, "/api/threads/"+thread+"/turns",
		map[string]any{"text": "Review the material."}, http.StatusAccepted)
	turn := started["turn"].(map[string]any)["id"].(string)
	waitHTTPRestartAsk(t, h, thread, turn)
	events, err := h.app.Store.ListTurnEvents(turn)
	if err != nil {
		t.Fatal(err)
	}
	var rejected, ready int
	for _, event := range events {
		if event.Kind == "tool_result" && event.ToolCallID == "ask-invalid" && strings.Contains(event.Text, "each question needs 2 to 4 options") {
			rejected++
		}
		if event.Kind == "ask_ready" {
			ready++
			if event.ToolCallID != "ask-corrected" || strings.Contains(event.Text, "Anything else") {
				t.Fatalf("unexpected public question: %+v", event)
			}
		}
	}
	if rejected != 1 || ready != 1 || requests.Load() != 2 {
		t.Fatalf("rejected=%d ready=%d model requests=%d", rejected, ready, requests.Load())
	}
	h.json(http.MethodPost, "/api/threads/"+thread+"/answers",
		map[string]any{"call_id": "ask-corrected", "answers": map[string]any{"scope": map[string]any{"answers": []string{"Brief"}}}}, http.StatusAccepted)
	select {
	case messages := <-continuation:
		var answers int
		for _, message := range messages {
			if message.Role != "tool" || message.ToolCallID != "ask-corrected" {
				continue
			}
			var result struct{ Answers engine.AskAnswers }
			if err := json.Unmarshal([]byte(message.Content), &result); err != nil {
				t.Fatal(err)
			}
			if got := result.Answers["scope"].Answers; len(got) != 1 || got[0] != "Brief" {
				t.Fatalf("wrong continued answer: %v", got)
			}
			answers++
		}
		if answers != 1 {
			t.Fatalf("the continued model request received %d confirmed answers, want one", answers)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("the answer never reached the model continuation")
	}
}

func TestAnswerTurnEndpointIdleIsConflict(t *testing.T) {
	h := newHarness(t)
	id := h.newThread()
	got := h.json(http.MethodPost, "/api/threads/"+id+"/answers",
		map[string]any{"text": "x"}, http.StatusConflict)
	if got["code"] != "idle" {
		t.Fatalf("code=%v", got["code"])
	}
}

func TestAnswerTurnEndpointContinuesTheSameTurn(t *testing.T) {
	provider.SetMockAskUser(true)
	t.Cleanup(func() { provider.SetMockAskUser(false) })

	h := newHarness(t)
	id := h.newThread()
	h.json(http.MethodPost, "/api/threads/"+id+"/turns",
		map[string]any{"text": "choose an approach"}, http.StatusAccepted)

	deadline := time.Now().Add(15 * time.Second)
	var waiting bool
	for time.Now().Before(deadline) {
		got := h.json(http.MethodGet, "/api/threads/"+id, nil, http.StatusOK)
		status, _ := got["status"].(map[string]any)
		if status["awaiting_answer"] == true {
			waiting = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !waiting {
		t.Fatal("the turn never paused for ask_user")
	}
	listed := h.json(http.MethodGet, "/api/threads", nil, http.StatusOK)
	rows, _ := listed["threads"].([]any)
	var sawAsk bool
	for _, raw := range rows {
		row, _ := raw.(map[string]any)
		if row["id"] == id && row["awaiting_answer"] == true && row["running"] == true {
			sawAsk = true
			break
		}
	}
	if !sawAsk {
		t.Fatalf("the listing must mark the blocked row so the sidebar is not a working pulse: %+v", rows)
	}
	h.json(http.MethodPost, "/api/threads/"+id+"/answers",
		map[string]any{"text": "use the existing layout"}, http.StatusAccepted)
	turn := h.waitTurnDone(id)
	if turn.Status != store.TurnDone {
		t.Fatalf("status=%s err=%s", turn.Status, turn.Error)
	}
}

func TestPlanImplementEndpoint(t *testing.T) {
	h := newHarness(t)
	id := h.newThread()
	h.json(http.MethodPost, "/api/threads/"+id+"/plan/implement", nil, http.StatusBadRequest)

	h.json(http.MethodPatch, "/api/threads/"+id, map[string]any{"plan_mode": true}, http.StatusOK)
	got := h.json(http.MethodGet, "/api/threads/"+id, nil, http.StatusOK)
	th, _ := got["thread"].(map[string]any)
	if th["plan_mode"] != true {
		t.Fatalf("thread=%v", th)
	}

	h.json(http.MethodPost, "/api/threads/"+id+"/turns",
		map[string]any{"text": "draft the approach"}, http.StatusAccepted)
	_ = h.waitTurnDone(id)

	h.json(http.MethodPost, "/api/threads/"+id+"/plan/implement", nil, http.StatusAccepted)
	got = h.json(http.MethodGet, "/api/threads/"+id, nil, http.StatusOK)
	th, _ = got["thread"].(map[string]any)
	if th["plan_mode"] == true {
		t.Fatal("implement must leave planning")
	}
}

func TestPlanMarkdownPatch(t *testing.T) {
	h := newHarness(t)
	id := h.newThread()
	h.json(http.MethodPatch, "/api/threads/"+id,
		map[string]any{"plan_markdown": "# Plan\n"}, http.StatusBadRequest)
	h.json(http.MethodPatch, "/api/threads/"+id, map[string]any{"plan_mode": true}, http.StatusOK)
	h.json(http.MethodPatch, "/api/threads/"+id,
		map[string]any{"plan_markdown": "# Plan\n\nDo the work.\n"}, http.StatusOK)
	got := h.json(http.MethodGet, "/api/threads/"+id, nil, http.StatusOK)
	th, _ := got["thread"].(map[string]any)
	md, _ := th["plan_markdown"].(string)
	if !strings.Contains(md, "Do the work.") {
		t.Fatalf("markdown=%q", md)
	}
}
