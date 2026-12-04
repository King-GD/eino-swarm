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
	"gorm.io/gorm"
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

func TestAnswerCannotCrossTurnsWithTheSameProviderCallID(t *testing.T) {
	const callID = "reused-decision"
	const args = `{"questions":[{"id":"decision","prompt":"Which option?","options":[{"id":"one","label":"First"},{"id":"two","label":"Second"}]}]}`
	var requested atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Stream   bool
			Tools    []struct{ Function struct{ Name string } }
			Messages []struct{ Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if len(req.Messages) > 0 && strings.HasPrefix(req.Messages[0].Content, "## Schedule answer claims") {
			slashReply(w, req.Stream, map[string]any{"content": `{"claims":[]}`}, "stop")
			return
		}
		for _, tool := range req.Tools {
			if tool.Function.Name == "ask_user" && requested.Add(1) <= 2 {
				slashReply(w, req.Stream, map[string]any{"tool_calls": []any{map[string]any{
					"index": 0, "id": callID, "type": "function",
					"function": map[string]any{"name": "ask_user", "arguments": args},
				}}}, "tool_calls")
				return
			}
		}
		slashReply(w, req.Stream, map[string]any{"content": "Decision recorded."}, "stop")
	}))
	t.Cleanup(model.Close)
	h, _ := newRestartAskHTTPHarness(t, t.TempDir(), model.URL)
	thread := h.json(http.MethodPost, "/api/threads", map[string]any{"title": "Question ownership"},
		http.StatusCreated)["thread"].(map[string]any)["id"].(string)
	path := "/api/threads/" + thread
	start := func(text string) string {
		started := h.json(http.MethodPost, path+"/turns", map[string]any{"text": text}, http.StatusAccepted)
		turn := started["turn"].(map[string]any)["id"].(string)
		waitHTTPRestartAsk(t, h, thread, turn)
		return turn
	}
	original := start("First task")
	if err := h.app.Engine.Interrupt(thread); err != nil {
		t.Fatal(err)
	}
	if got := h.waitTurnDone(thread); got.ID != original || got.Status != store.TurnCancelled {
		t.Fatalf("original question did not finish with Stop: %+v", got)
	}
	current := start("Second task")
	answers := engine.AskAnswers{"decision": {Answers: []string{"First"}}}
	h.json(http.MethodPost, path+"/answers",
		map[string]any{"expected_turn_id": original, "call_id": callID, "answers": answers}, http.StatusConflict)
	h.json(http.MethodPost, path+"/answers",
		map[string]any{"expected_turn_id": original, "call_id": callID, "text": "old text"}, http.StatusConflict)
	waitHTTPRestartAsk(t, h, thread, current)
	h.json(http.MethodPost, path+"/answers",
		map[string]any{"expected_turn_id": current, "call_id": "wrong", "text": "wrong call"}, http.StatusConflict)
	h.json(http.MethodPost, path+"/answers",
		map[string]any{"expected_turn_id": current, "call_id": callID, "text": " \t "}, http.StatusBadRequest)
	waitHTTPRestartAsk(t, h, thread, current)
	h.json(http.MethodPost, path+"/answers",
		map[string]any{"expected_turn_id": current, "call_id": callID, "answers": answers}, http.StatusAccepted)
	if got := h.waitTurnDone(thread); got.ID != current || got.Status != store.TurnDone || got.Final != "Decision recorded." {
		t.Fatalf("the current question did not complete its original turn: %+v", got)
	}
}

func TestParallelQuestionnairesKeepOneAnswerableWaiter(t *testing.T) {
	const arguments = `{"questions":[{"id":"decision","prompt":"Which direction?","options":[{"id":"left","label":"Left"},{"id":"right","label":"Right"}]}]}`
	for _, tc := range []struct {
		name                string
		firstValid, restart bool
	}{
		{name: "both valid", firstValid: true},
		{name: "malformed first call"},
		{name: "malformed first call without durable refusal at handoff", restart: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requested atomic.Bool
			model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					Stream   bool
					Tools    []struct{ Function struct{ Name string } }
					Messages []struct{ Content string }
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				if len(req.Messages) > 0 && strings.HasPrefix(req.Messages[0].Content, "## Schedule answer claims") {
					slashReply(w, req.Stream, map[string]any{"content": `{"claims":[]}`}, "stop")
					return
				}
				for _, tool := range req.Tools {
					if tool.Function.Name != "ask_user" || !requested.CompareAndSwap(false, true) {
						continue
					}
					first := arguments
					if !tc.firstValid {
						first = `{"questions":[]}`
					}
					slashReply(w, req.Stream, map[string]any{"tool_calls": []any{
						map[string]any{"index": 0, "id": "first", "type": "function",
							"function": map[string]any{"name": "ask_user", "arguments": first}},
						map[string]any{"index": 1, "id": "second", "type": "function",
							"function": map[string]any{"name": "ask_user", "arguments": arguments}},
					}}, "tool_calls")
					return
				}
				slashReply(w, req.Stream, map[string]any{"content": "Decision recorded."}, "stop")
			}))
			t.Cleanup(model.Close)
			dir := t.TempDir()
			h, closeFirst := newRestartAskHTTPHarness(t, dir, model.URL)
			var refusalWrites atomic.Int32
			if tc.restart {
				if err := h.app.Store.DB().Callback().Create().Before("gorm:create").
					Register("observe_lost_refusal", func(tx *gorm.DB) {
						if event, ok := tx.Statement.Dest.(*store.Event); ok && event.Kind == "tool_result" && event.ToolCallID == "first" {
							refusalWrites.Add(1)
						}
					}); err != nil {
					t.Fatal(err)
				}
				err := h.app.Store.DB().Exec(`CREATE TRIGGER lose_first_question_refusal BEFORE INSERT ON events
					WHEN NEW.kind='tool_result' AND NEW.tool_call_id='first'
					BEGIN SELECT RAISE(ABORT, 'question refusal storage unavailable'); END`).Error
				if err != nil {
					t.Fatal(err)
				}
			}
			thread := h.json(http.MethodPost, "/api/threads", map[string]any{"title": "Parallel questions"},
				http.StatusCreated)["thread"].(map[string]any)["id"].(string)
			path := "/api/threads/" + thread
			started := h.json(http.MethodPost, path+"/turns", map[string]any{"text": "Review the options."}, http.StatusAccepted)
			turn := started["turn"].(map[string]any)["id"].(string)
			waitHTTPRestartAsk(t, h, thread, turn)
			allowed, refused := "first", "second"
			if !tc.firstValid {
				allowed, refused = refused, allowed
			}
			// The other tool must settle before answering so the first waiter
			// cannot be overwritten after this test has already sent its reply.
			deadline := time.Now().Add(3 * time.Second)
			for {
				events, err := h.app.Store.ListTurnEvents(turn)
				if err != nil {
					t.Fatal(err)
				}
				var ready, rejected, raw bool
				for _, event := range events {
					if event.Kind == engine.KindAskReady {
						if event.ToolCallID != allowed {
							t.Fatalf("the extra questionnaire got a visible waiter: %+v", event)
						}
						ready = true
					}
					if event.Kind == "tool_result" && event.ToolCallID == refused {
						rejected = strings.Contains(event.Text, `"ok":false`)
					}
					if event.Kind == "tool_call" && event.ToolCallID == refused {
						raw = true
					}
				}
				if ready && (rejected || tc.restart && raw && refusalWrites.Load() > 0) {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("the extra questionnaire did not settle")
				}
				time.Sleep(10 * time.Millisecond)
			}
			if tc.restart {
				if got := h.json(http.MethodPost, "/api/engine/restart", nil, http.StatusOK); got["ready"] != true {
					t.Fatalf("question was not checkpointed: %+v", got)
				}
				events, err := h.app.Store.ListTurnEvents(turn)
				if err != nil {
					t.Fatal(err)
				}
				for _, event := range events {
					if event.Kind == "tool_result" && event.ToolCallID == refused {
						t.Fatalf("fixture unexpectedly persisted the rejected question result: %+v", event)
					}
				}
				closeFirst()
				h, _ = newRestartAskHTTPHarness(t, dir, model.URL)
				if err := h.app.Store.DB().Exec("DROP TRIGGER lose_first_question_refusal").Error; err != nil {
					t.Fatal(err)
				}
				if n, err := h.app.Engine.ResumeOrphanedTurns(); err != nil || n != 1 {
					t.Fatalf("question was not restored: resumed=%d error=%v", n, err)
				}
				waitHTTPRestartAsk(t, h, thread, turn)
			}
			h.json(http.MethodPost, path+"/answers",
				map[string]any{"expected_turn_id": turn, "call_id": refused, "text": "wrong"}, http.StatusConflict)
			h.json(http.MethodPost, path+"/answers",
				map[string]any{"expected_turn_id": turn, "call_id": allowed, "text": "Left"}, http.StatusAccepted)
			if got := h.waitTurnDone(thread); got.Status != store.TurnDone || got.Final != "Decision recorded." {
				t.Fatalf("manager did not continue after its one questionnaire: %+v", got)
			}
		})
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
