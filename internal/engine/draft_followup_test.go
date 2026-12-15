package engine

import (
	"errors"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// Delayed removal follows draft storage. It must not discard another
// window's newer text even though the queue ID still exists.
func TestEditingAQueuedRequestCannotDeleteANewerRevision(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("Pending", "", "")
	if err != nil {
		t.Fatal(err)
	}
	item, err := e.store.EnqueueFollowup(th.ID, "first")
	if err != nil {
		t.Fatal(err)
	}
	e.mu.Lock()
	e.restart.freezing = true
	e.mu.Unlock()
	refused := e.DeleteFollowupRevision(th.ID, item.ID, &item.Seq)
	e.mu.Lock()
	e.restart.freezing = false
	e.mu.Unlock()
	if !errors.Is(refused, ErrRestarting) {
		t.Fatalf("restart = %v", refused)
	}
	later, err := e.store.RequeueFollowup(th.ID, item.ID, "revised")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.DeleteFollowupRevision(th.ID, item.ID, &item.Seq); !errors.Is(err, store.ErrDraftFollowupChanged) {
		t.Fatalf("old revision = %v", err)
	}
	if err := e.DeleteFollowupRevision(th.ID, item.ID, &later.Seq); err != nil {
		t.Fatal(err)
	}
	if err := e.DeleteFollowupRevision(th.ID, item.ID, &later.Seq); !errors.Is(err, store.ErrDraftFollowupChanged) {
		t.Fatalf("missing revision = %v", err)
	}
	if err := e.DeleteFollowupRevision("missing", item.ID, &item.Seq); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing thread = %v", err)
	}
}
