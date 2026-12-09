package server_test

import (
	"encoding/json"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

func TestDelayedContinueCannotDecideANewerManagerPause(t *testing.T) {
	h := newHarness(t, func(c *config.Config) {
		c.Swarm.ManagerMaxIterations = 1
		c.Swarm.AutoTitle = false
	})
	id := h.newThread()
	path := "/api/threads/" + id
	sub := h.app.Engine.Subscribe(id)
	defer sub.Close()
	waitPause := func(turnID string) string {
		t.Helper()
		timer := time.NewTimer(10 * time.Second)
		defer timer.Stop()
		for {
			select {
			case ev, ok := <-sub.C:
				if !ok {
					t.Fatal("subscription closed before the manager paused")
				}
				if ev.Kind != engine.KindMaxIterations || ev.TurnID != turnID {
					continue
				}
				var pause struct {
					ID string `json:"continue_pause_id"`
				}
				if err := json.Unmarshal([]byte(ev.Text), &pause); err != nil {
					t.Fatal(err)
				}
				return pause.ID
			case <-timer.C:
				t.Fatal("manager never reached its next pause")
			}
		}
	}
	start := h.json(http.MethodPost, path+"/turns", map[string]any{"text": "Investigate the request"}, http.StatusAccepted)
	turn := start["turn"].(map[string]any)["id"].(string)
	first := waitPause(turn)
	// Another attached client can settle the original card while this decision
	// is still in flight. Keep its legacy call to cover backward compatibility.
	h.json(http.MethodPost, path+"/continue", map[string]any{"continue": true}, http.StatusAccepted)
	second := waitPause(turn)
	stale := first
	if stale == "" {
		stale = "unrecognized_pause"
	}
	h.json(http.MethodPost, path+"/continue", map[string]any{
		"continue": false, "expected_turn_id": turn, "continue_pause_id": stale,
	}, http.StatusConflict)
	if first == "" || second == "" || first == second {
		t.Fatalf("successive pauses need distinct identities: %q and %q", first, second)
	}
	h.json(http.MethodPost, path+"/continue", map[string]any{
		"continue": false, "expected_turn_id": turn,
	}, http.StatusBadRequest)
	h.json(http.MethodPost, path+"/continue", map[string]any{
		"continue": false, "expected_turn_id": "previous_turn", "continue_pause_id": second,
	}, http.StatusConflict)
	status := h.json(http.MethodGet, path, nil, http.StatusOK)["status"].(map[string]any)
	if status["continue_pause_id"] != second || status["awaiting_continue"] != true {
		t.Fatalf("stale decision changed the active pause: %+v", status)
	}
	h.json(http.MethodPost, path+"/continue", map[string]any{
		"continue": false, "expected_turn_id": turn, "continue_pause_id": second,
	}, http.StatusAccepted)
	if done := h.waitTurnDone(id); done.ID != turn || done.Status != store.TurnCancelled {
		t.Fatalf("matching decision did not settle the original turn: %+v", done)
	}
	next := h.json(http.MethodPost, path+"/turns", map[string]any{"text": "Check the result"}, http.StatusAccepted)
	nextTurn := next["turn"].(map[string]any)["id"].(string)
	nextPause := waitPause(nextTurn)
	h.json(http.MethodPost, path+"/continue", map[string]any{
		"continue": true, "expected_turn_id": turn, "continue_pause_id": second,
	}, http.StatusConflict)
	h.json(http.MethodPost, path+"/continue", map[string]any{
		"continue": false, "expected_turn_id": nextTurn, "continue_pause_id": nextPause,
	}, http.StatusAccepted)
	if done := h.waitTurnDone(id); done.ID != nextTurn || done.Status != store.TurnCancelled {
		t.Fatalf("the successor did not retain its own decision: %+v", done)
	}
}

func TestContinueCannotBeOverwrittenAfterTheWaiterReceivesIt(t *testing.T) {
	h := newHarness(t, func(c *config.Config) {
		c.Swarm.ManagerMaxIterations = 2
		c.Swarm.AutoTitle = false
	})
	id := h.newThread()
	entered, allowWrite := make(chan struct{}), make(chan struct{})
	var waitOnce, releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(allowWrite) }) }
	t.Cleanup(release)
	// Gate the original decision after the real waiter receives it, while the
	// event writer still has not acquired the only SQLite connection.
	if err := h.app.Store.DB().Callback().Create().Before("gorm:begin_transaction").
		Register("delay_continue_receipt", func(tx *gorm.DB) {
			if ev, ok := tx.Statement.Dest.(*store.Event); ok && ev.Kind == engine.KindMaxIterationsContinued {
				waitOnce.Do(func() { close(entered); <-allowWrite })
			}
		}); err != nil {
		t.Fatal(err)
	}
	path := "/api/threads/" + id
	sub := h.app.Engine.Subscribe(id)
	defer sub.Close()
	start := h.json(http.MethodPost, path+"/turns", map[string]any{"text": "Investigate the request"}, http.StatusAccepted)
	turn := start["turn"].(map[string]any)["id"].(string)
	waitForPause := time.NewTimer(10 * time.Second)
	defer waitForPause.Stop()
waitPause:
	for {
		select {
		case event := <-sub.C:
			if event.Kind == engine.KindMaxIterations && event.TurnID == turn {
				break waitPause
			}
		case <-waitForPause.C:
			t.Fatal("manager never paused")
		}
	}
	h.json(http.MethodPost, path+"/continue", map[string]any{"continue": true}, http.StatusAccepted)
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the waiter never received Continue")
	}
	h.json(http.MethodPost, path+"/continue", map[string]any{"continue": false}, http.StatusConflict)
	release()
	if done := h.waitTurnDone(id); done.ID != turn || done.Status != store.TurnDone {
		t.Fatalf("the first Continue did not finish the same turn: %+v", done)
	}
}
