package server_test

import (
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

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
