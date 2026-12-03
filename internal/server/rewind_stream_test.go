package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// The first Flush occurs after subscribing and before the first SQLite replay.
// Hold it while the original turn emits a real delta and is replaced.
type rewindStreamWriter struct {
	*httptest.ResponseRecorder
	start, release chan struct{}
	first          sync.Once
	events         chan store.Event
	ctx            context.Context
}

func (w *rewindStreamWriter) Flush() {
	w.first.Do(func() {
		close(w.start)
		select {
		case <-w.release:
		case <-w.ctx.Done():
		}
	})
	w.ResponseRecorder.Flush()
}

func (w *rewindStreamWriter) WriteString(v string) (int, error) { return w.Write([]byte(v)) }

func (w *rewindStreamWriter) Write(v []byte) (int, error) {
	if body, ok := bytes.CutPrefix(v, []byte("data: ")); ok {
		var ev store.Event
		if err := json.Unmarshal(body, &ev); err == nil && ev.Kind != "" {
			select {
			case w.events <- ev:
			case <-w.ctx.Done():
			}
		}
	}
	return w.ResponseRecorder.Write(v)
}

func TestSSEReplayDoesNotResurrectBufferedOutputOfReplacedTurn(t *testing.T) {
	h := newStreamingHarness(t)
	e := h.app.Engine
	thread, err := e.CreateThread("Edit while opening SSE", "", "")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	w := &rewindStreamWriter{
		ResponseRecorder: httptest.NewRecorder(), start: make(chan struct{}), release: make(chan struct{}),
		events: make(chan store.Event, 64), ctx: ctx,
	}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		h.app.Server.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/threads/"+thread.ID+"/events", nil).WithContext(ctx))
	}()
	t.Cleanup(func() { cancel(); <-stopped })
	select {
	case <-w.start:
	case <-ctx.Done():
		t.Fatal("SSE did not subscribe before replay")
	}
	sub := e.Subscribe(thread.ID)
	defer sub.Close()
	old, err := e.StartTurn(thread.ID, "Original request")
	if err != nil {
		t.Fatal(err)
	}
	var from int64
	ready := false
	for !ready {
		select {
		case ev := <-sub.C:
			if ev.TurnID == old.ID && ev.Kind == engine.KindUser {
				from = ev.Seq
			}
			ready = from > 0 && ev.TurnID == old.ID && ev.Seq == 0 && (ev.Kind == "reasoning_delta" || ev.Kind == "delta")
		case <-ctx.Done():
			t.Fatal("the original model did not emit an observable volatile fragment")
		}
	}
	next, err := e.StartTurnInput(thread.ID, engine.UserInput{Text: "Revised request", FromEventSeq: from})
	if err != nil {
		t.Fatal(err)
	}
	close(w.release)
	markerSeen := false
	for {
		select {
		case ev := <-w.events:
			markerSeen = markerSeen || ev.Kind == engine.KindRewound
			if ev.TurnID == old.ID {
				t.Fatalf("removed turn escaped replay with seq %d kind %s after marker %v", ev.Seq, ev.Kind, markerSeen)
			}
			if ev.TurnID == next.ID && ev.Seq == 0 && (ev.Kind == "reasoning_delta" || ev.Kind == "delta") {
				if !markerSeen {
					t.Fatal("replacement fragment arrived before the durable cut")
				}
				return
			}
		case <-ctx.Done():
			t.Fatal("replacement stream did not deliver a fresh volatile fragment")
		}
	}
}
