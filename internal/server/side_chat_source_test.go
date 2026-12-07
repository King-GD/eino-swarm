package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestSideChatIncludesTheSavedMessageBehindAnOldSelection(t *testing.T) {
	const message = "The answer is amber."
	const question = "What is this?"
	type line struct {
		Role string
		Text string
	}
	type reference struct {
		Quote  string `json:"selected_quotation"`
		Source line   `json:"selected_message"`
		Recent []line `json:"recent_main_transcript"`
	}
	received := make(chan reference, 1)
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Stream   bool
			Messages []struct{ Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil || len(input.Messages) != 3 || input.Messages[2].Content != question {
			t.Errorf("unexpected provider input: %+v (%v)", input, err)
			http.Error(w, "unexpected input", http.StatusBadRequest)
			return
		}
		var body reference
		if err := json.Unmarshal([]byte(input.Messages[1].Content), &body); err != nil {
			t.Error(err)
			http.Error(w, "unexpected reference", http.StatusBadRequest)
			return
		}
		received <- body
		answer := "The excerpt lacks context."
		if body.Source.Text == message {
			answer = "Amber is the answer."
		}
		slashReply(w, input.Stream, map[string]any{"role": "assistant", "content": answer}, "stop")
	}))
	t.Cleanup(fixture.Close)
	for _, key := range []string{"OPENAI_BASE_URL", "OPENAI_API_KEY", "OPENAI_MODEL"} {
		t.Setenv(key, "")
	}
	h, _ := newRestartAskHTTPHarness(t, t.TempDir(), fixture.URL)
	id := h.newThread()
	turn := &store.Turn{ThreadID: id, Status: store.TurnDone}
	if err := h.app.Store.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	selected := store.Event{ThreadID: id, TurnID: turn.ID, Kind: "user_message", Text: message}
	if err := h.app.Store.AppendEvent(&selected); err != nil {
		t.Fatal(err)
	}
	for i := range 12 {
		if err := h.app.Store.AppendEvent(&store.Event{ThreadID: id, TurnID: turn.ID, Kind: "user_message", Text: fmt.Sprintf("Update %d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	got := h.json(http.MethodPost, "/api/threads/"+id+"/side-chat", map[string]any{
		"question": question, "quote": "amber",
		"quote_source": map[string]any{"turn_id": turn.ID, "seq": selected.Seq},
	}, http.StatusOK)
	ref := <-received
	if ref.Quote != "amber" || ref.Source != (line{Role: "user", Text: message}) || got["answer"] != "Amber is the answer." {
		t.Fatalf("old selected message did not reach the model: %+v, answer=%v", ref, got)
	}
	if len(ref.Recent) != 12 || ref.Recent[0].Text != "Update 0" {
		t.Fatalf("recent preview changed: %+v", ref.Recent)
	}
	events, err := h.app.Store.ListEvents(id, 0, 20)
	if err != nil || len(events) != 13 {
		t.Fatalf("side chat changed the task record: %v, %v", events, err)
	}
}
