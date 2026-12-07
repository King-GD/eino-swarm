package server_test

import (
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

func TestRawAskCannotAcceptAnAnswerAfterReadinessPersistenceFails(t *testing.T) {
	provider.SetMockAskUser(true)
	t.Cleanup(func() { provider.SetMockAskUser(false) })
	h := newHarness(t)
	if err := h.app.Config.Update(func(c *config.Config) error {
		c.Swarm.AutoTitle = false
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	id := h.newThread()
	err := h.app.Store.DB().Exec(`CREATE TRIGGER refuse_ask_admission BEFORE INSERT ON events
		WHEN NEW.kind='ask_ready' BEGIN SELECT RAISE(ABORT, 'ask readiness storage unavailable'); END`).Error
	if err != nil {
		t.Fatal(err)
	}
	if err := h.app.Store.DB().Exec(`CREATE TRIGGER refuse_rejected_result BEFORE INSERT ON events
		WHEN NEW.kind='tool_result' AND instr(NEW.text, 'ask readiness storage unavailable') > 0
		BEGIN SELECT RAISE(ABORT, 'ask result storage unavailable'); END`).Error; err != nil {
		t.Fatal(err)
	}
	failureVisible := make(chan string, 1)
	allowResult := make(chan struct{})
	var once sync.Once
	release := func() { once.Do(func() { close(allowResult) }) }
	t.Cleanup(release)
	// The question has already failed admission, while its raw call is still
	// the only event visible to an older client. Keep the read connection free.
	if err := h.app.Store.DB().Callback().Create().Before("gorm:begin_transaction").
		Register("hold_rejected_ask_result", func(tx *gorm.DB) {
			if ev, ok := tx.Statement.Dest.(*store.Event); ok && ev.Kind == "tool_result" &&
				strings.Contains(ev.Text, "ask readiness storage unavailable") {
				failureVisible <- ev.ToolCallID
				<-allowResult
			}
		}); err != nil {
		t.Fatal(err)
	}
	path := "/api/threads/" + id
	start := h.json(http.MethodPost, path+"/turns", map[string]any{"text": "Choose a direction"}, http.StatusAccepted)
	turn := start["turn"].(map[string]any)["id"].(string)
	var callID string
	select {
	case callID = <-failureVisible:
	case <-time.After(5 * time.Second):
		t.Fatal("the actual Ask did not fail readiness persistence")
	}
	events, err := h.app.Store.ListTurnEvents(turn)
	if err != nil {
		t.Fatal(err)
	}
	var rawCall bool
	for _, event := range events {
		if event.ToolCallID != callID {
			continue
		}
		if event.Kind == "tool_call" {
			rawCall = true
		} else if event.Kind == "tool_result" || event.Kind == "ask_ready" {
			t.Fatalf("fixture published the result or readiness too early: %+v", event)
		}
	}
	if !rawCall {
		t.Fatal("fixture has no original raw call event")
	}
	h.json(http.MethodPost, path+"/answers",
		map[string]any{"expected_turn_id": turn, "call_id": callID, "text": "use the existing approach"},
		http.StatusConflict)
	release()
	if got := h.waitTurnDone(id); got.ID != turn || got.Status != store.TurnDone {
		t.Fatalf("the manager did not handle its actual tool refusal: %+v", got)
	}
}
