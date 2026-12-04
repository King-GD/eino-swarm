package server_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"gorm.io/gorm"
)

func TestConcurrentTurnPostKeepsBusyDraftOutOfHistory(t *testing.T) {
	provider.SetMockAskUser(true)
	t.Cleanup(func() { provider.SetMockAskUser(false) })
	t.Run("ordinary", func(t *testing.T) { checkConcurrentTurnPost(t, false) })
	t.Run("history report", func(t *testing.T) { checkConcurrentTurnPost(t, true) })
}

func checkConcurrentTurnPost(t *testing.T, historyReport bool) {
	t.Helper()
	h := newHarness(t)
	created := h.json(http.MethodPost, "/api/threads", map[string]any{"title": "Competing sends"}, http.StatusCreated)
	id := created["thread"].(map[string]any)["id"].(string)
	path := "/api/threads/" + id + "/turns"
	reached, release := make(chan struct{}), make(chan struct{})
	var intercepted atomic.Bool
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	defer unblock()
	if err := h.app.Store.DB().Callback().Query().After("gorm:query").Register("test:competing_turn_history_read", func(tx *gorm.DB) {
		if tx.Statement.Table == "messages" && intercepted.CompareAndSwap(false, true) {
			close(reached)
			<-release
		}
	}); err != nil {
		t.Fatal(err)
	}
	type result struct {
		status int
		err    error
	}
	first := make(chan result, 1)
	rawDraft, err := json.Marshal(map[string]any{
		"text": "Keep this draft if busy.", "images": []any{pngBody()}, "history_report": historyReport,
	})
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		resp, err := h.srv.Client().Post(h.srv.URL+path, "application/json", bytes.NewReader(rawDraft))
		if err != nil {
			first <- result{err: err}
			return
		}
		_ = resp.Body.Close()
		first <- result{status: resp.StatusCode}
	}()
	select {
	case <-reached:
	case <-time.After(5 * time.Second):
		t.Fatal("first send did not reach the original history read")
	}
	// The other send has now seen the same idle conversation and claimed it.
	// Its actual manager runs to a human pause so it keeps the slot.
	h.json(http.MethodPost, path, map[string]any{"text": "Work on the accepted request."}, http.StatusAccepted)
	unblock()
	select {
	case got := <-first:
		if got.err != nil || got.status != http.StatusConflict {
			t.Fatalf("the competing HTTP send did not lose admission: %+v", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the first send did not return its admission result")
	}
	turns, err := h.app.Store.ListTurns(id)
	if err != nil || len(turns) != 1 || turns[0].UserText != "Work on the accepted request." {
		t.Fatalf("the busy draft created a visible turn: %+v, %v", turns, err)
	}
	messages, err := h.app.Store.ListMessages(id)
	if err != nil {
		t.Fatal(err)
	}
	for _, message := range messages {
		if strings.Contains(message.Content, "Keep this draft if busy.") {
			t.Fatal("the refused draft entered the model's replay history")
		}
	}
	if events, err := h.app.Store.ListEvents(id, 0, 0); err != nil {
		t.Fatal(err)
	} else {
		for _, event := range events {
			if event.Kind == "history_report_requested" {
				t.Fatalf("the rejected report left its mode in the conversation: %+v", event)
			}
		}
	}
	if images, err := os.ReadDir(h.app.Config.ThreadInputsDir(id)); len(images) != 0 || err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the refused draft left a stored image: %+v, %v", images, err)
	}
	h.json(http.MethodPost, "/api/threads/"+id+"/interrupt", nil, http.StatusAccepted)
	h.waitTurnDone(id)
}
