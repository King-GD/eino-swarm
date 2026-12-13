package server_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

func TestIdleExitWaitsForAPreparingHTTPStart(t *testing.T) {
	h, thread := idleWorkHarness(t)
	entered, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	var threadReads atomic.Int32
	if err := h.app.Store.DB().Callback().Query().Before("gorm:query").Register(t.Name(), func(tx *gorm.DB) {
		// The first lookup is the HTTP route's read. The second lookup is
		// inside StartTurnInput after it already owns the engine admission.
		if tx.Statement.Table == "threads" && threadReads.Add(1) == 2 {
			close(entered)
			<-release
		}
	}); err != nil {
		t.Fatal(err)
	}

	type result struct {
		status int
		err    error
	}
	finished := make(chan result, 1)
	go func() {
		resp, err := h.srv.Client().Post(h.srv.URL+"/api/threads/"+thread+"/turns", "application/json",
			bytes.NewBufferString(`{"text":"Inspect the recorded work."}`))
		if err != nil {
			finished <- result{err: err}
			return
		}
		defer resp.Body.Close()
		finished <- result{status: resp.StatusCode}
	}()
	awaitIdleWorkBoundary(t, entered)
	if work := h.app.Server.ActiveWork(); work == 0 {
		t.Error("the unheld HTTP start already owns work while preparing")
	}
	if h.app.Server.TryIdleShutdown() {
		t.Error("idle exit committed while an accepted start was preparing")
	}
	unblock()
	select {
	case got := <-finished:
		if got.err != nil || got.status != http.StatusAccepted {
			t.Fatalf("owned HTTP start did not finish admission: %+v", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("owned HTTP start did not return")
	}
	if got := h.waitTurnDone(thread); got.Status != store.TurnDone {
		t.Fatalf("admitted turn did not finish: %+v", got)
	}
}

func TestIdleExitWaitsForDurableTerminalAfterTheRuntimeReleases(t *testing.T) {
	h, thread := idleWorkHarness(t)
	entered, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	var blocked atomic.Bool
	if err := h.app.Store.DB().Callback().Create().Before("gorm:create").Register(t.Name(), func(tx *gorm.DB) {
		event, ok := tx.Statement.Dest.(*store.Event)
		if ok && event.ThreadID == thread && event.Kind == "done" && blocked.CompareAndSwap(false, true) {
			close(entered)
			<-release
		}
	}); err != nil {
		t.Fatal(err)
	}
	h.json(http.MethodPost, "/api/threads/"+thread+"/turns", map[string]any{"text": "Inspect the recorded work."}, http.StatusAccepted)
	awaitIdleWorkBoundary(t, entered)
	if running := h.app.Engine.Running(); len(running) != 0 {
		t.Fatalf("fixture must block after the runtime became available for another message: %v", running)
	}
	if work := h.app.Server.ActiveWork(); work == 0 {
		t.Error("the terminal write must still own the process")
	}
	if h.app.Server.TryIdleShutdown() {
		t.Error("idle exit committed before the turn's terminal records were durable")
	}
	unblock()
	if got := h.waitTurnDone(thread); got.Status != store.TurnDone {
		t.Fatalf("released turn did not commit its terminal records: %+v", got)
	}
}

func TestIdleWinnerRefusesNewHTTPWorkAndHandoff(t *testing.T) {
	for _, kind := range []string{"start", "restart"} {
		t.Run(kind, func(t *testing.T) {
			h, thread := idleWorkHarness(t)
			if !h.app.Server.TryIdleShutdown() {
				t.Fatal("the unheld process must be idle before this request")
			}
			url, body := "/api/engine/restart", any(nil)
			if kind == "start" {
				url, body = "/api/threads/"+thread+"/turns", map[string]any{"text": "Inspect the recorded work."}
			}
			resp := h.do(http.MethodPost, url, body)
			defer resp.Body.Close()
			var reply struct{ Code string }
			if err := json.NewDecoder(resp.Body).Decode(&reply); err != nil || resp.StatusCode != http.StatusServiceUnavailable || reply.Code != "engine_stopping" {
				t.Fatalf("work entered an engine that had committed idle exit: status=%d code=%q err=%v", resp.StatusCode, reply.Code, err)
			}
			if turns, err := h.app.Store.ListTurns(thread); err != nil || len(turns) != 0 || h.app.Engine.GetRestartStatus().Stage != "" {
				t.Fatalf("refused request changed work or restart ownership: turns=%+v err=%v restart=%+v", turns, err, h.app.Engine.GetRestartStatus())
			}
		})
	}
}

func idleWorkHarness(t *testing.T) (*harness, string) {
	t.Helper()
	h := newIdleWorkHarness(t)
	thread := h.json(http.MethodPost, "/api/threads", map[string]any{"title": "Idle admission"}, http.StatusCreated)
	return h, thread["thread"].(map[string]any)["id"].(string)
}

func newIdleWorkHarness(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t, func(cfg *config.Config) {
		cfg.Remote.Enabled = false
		cfg.Memory.Enabled = false
		cfg.Memory.AutoReview = false
		cfg.Swarm.AutoTitle = false
		cfg.Swarm.Graph = false
	})
	h.app.Engine.StopScheduler()
	return h
}

func awaitIdleWorkBoundary(t *testing.T, boundary <-chan struct{}) {
	t.Helper()
	select {
	case <-boundary:
	case <-time.After(10 * time.Second):
		t.Fatal("fixture did not reach the requested work boundary")
	}
}
