package engine

import (
	"errors"
	"testing"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/components/model"
	"gorm.io/gorm"
)

func parkedRewindSource(t *testing.T, e *Engine) (*store.Thread, *runtime, *swarm.Registry, *store.Event) {
	t.Helper()
	thread, err := e.CreateThread("Editable conversation with a wake", "", "")
	if err != nil {
		t.Fatal(err)
	}
	mustCreateWake(t, e, thread.ID)
	turn, err := e.StartTurn(thread.ID, "Original request")
	if err != nil {
		t.Fatal(err)
	}
	if done := waitForTurn(t, e, turn.ID); done.Status != store.TurnDone {
		t.Fatalf("original turn failed to reach its parked ownership: %+v", done)
	}
	waitSettled(t, e, thread.ID)
	rt := e.runtimeFor(thread.ID)
	rt.mu.Lock()
	parked, owner := rt.parked, rt.turnID
	rt.mu.Unlock()
	if parked == nil || owner != turn.ID {
		t.Fatalf("the existing wake must own the original runtime (parked=%v owner=%q)", parked != nil, owner)
	}
	events, err := e.Store().ListTurnEvents(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.Kind == KindUser {
			return thread, rt, parked, &event
		}
	}
	t.Fatal("the original user input is absent")
	return nil, nil, nil, nil
}

func TestRevisingAParkedOwnersInputStartsWithAnOwnedRegistry(t *testing.T) {
	e := newTestEngine(t)
	thread, rt, oldRegistry, original := parkedRewindSource(t, e)
	entered := make(chan struct{})
	workers := oldRegistry.WorkerConfiguration()
	workers.ModelBuilder = func(_, _ string) model.BaseChatModel { return &holdModel{entered: entered} }
	oldRegistry.ConfigureWorkers(workers)
	worker, err := oldRegistry.Spawn(t.Context(), "verifier", "Continue the parked work", workers.ModelBuilder)
	if err != nil {
		t.Fatal(err)
	}
	defer worker.Cancel()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the original parked worker never began its model request")
	}
	next, err := e.StartTurnInput(thread.ID, UserInput{Text: "Revised request", FromEventSeq: original.Seq})
	if err != nil {
		t.Fatalf("revising a parked owner's input left no executable successor: %v", err)
	}
	if got := waitForTurn(t, e, next.ID); got.Status != store.TurnDone {
		t.Fatalf("replacement did not reach the model: %+v", got)
	}
	waitSettled(t, e, thread.ID)
	rt.mu.Lock()
	parked, owner := rt.parked, rt.turnID
	rt.mu.Unlock()
	if parked == nil || parked == oldRegistry || owner != next.ID {
		t.Fatalf("retired owner remained eligible for the next wake (owner=%q)", owner)
	}
	if _, err := e.Store().GetTurn(original.TurnID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("the removed work still has its old durable owner: %v", err)
	}
	select {
	case <-worker.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the removed worker continued running after its new turn was admitted")
	}
}

func TestFailedRewindKeepsTheParkedOwnerAvailableForTheNextWake(t *testing.T) {
	e := newTestEngine(t)
	thread, rt, oldRegistry, original := parkedRewindSource(t, e)
	fault := errors.New("injected edit marker write failure")
	if err := e.Store().DB().Callback().Create().Before("gorm:create").Register("test-parked-rewind-failure", func(tx *gorm.DB) {
		if row, ok := tx.Statement.Dest.(*store.Event); ok && row.Kind == KindRewound {
			_ = tx.AddError(fault)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.StartTurnInput(thread.ID, UserInput{Text: "Revised request", FromEventSeq: original.Seq}); !errors.Is(err, fault) {
		t.Fatalf("the replacement should fail at its marker transaction: %v", err)
	}
	rt.mu.Lock()
	parked, owner := rt.parked, rt.turnID
	rt.mu.Unlock()
	if parked != oldRegistry || owner != original.TurnID {
		t.Fatal("failed storage retired the only available parked Registry")
	}
	if _, err := e.Store().GetEvent(thread.ID, original.Seq); err != nil {
		t.Fatalf("the original owner must remain durably available after rollback: %v", err)
	}
}

func TestRevisingALaterInputKeepsAnEarlierParkedOwner(t *testing.T) {
	e := newTestEngine(t)
	thread, rt, oldRegistry, original := parkedRewindSource(t, e)
	// A later send can fail admission before it obtains the parked Registry.
	// Its durable user row remains editable while the prior wake owns work.
	failed := store.Turn{ThreadID: thread.ID, Status: store.TurnError, UserText: "Later request"}
	if err := e.Store().CreateTurn(&failed); err != nil {
		t.Fatal(err)
	}
	input := store.Event{ThreadID: thread.ID, TurnID: failed.ID, Kind: KindUser, Text: failed.UserText}
	if err := e.Store().AppendEvent(&input); err != nil {
		t.Fatal(err)
	}
	next, err := e.StartTurnInput(thread.ID, UserInput{Text: "Revised later request", FromEventSeq: input.Seq})
	if err != nil {
		t.Fatal(err)
	}
	if got := waitForTurn(t, e, next.ID); got.Status != store.TurnDone {
		t.Fatalf("replacement did not complete: %+v", got)
	}
	waitSettled(t, e, thread.ID)
	rt.mu.Lock()
	parked := rt.parked
	rt.mu.Unlock()
	if parked != oldRegistry {
		t.Fatal("removing a later turn retired an earlier Registry that still had a durable owner")
	}
	if _, err := e.Store().GetTurn(original.TurnID); err != nil {
		t.Fatalf("editing a later failed input removed the durable original owner: %v", err)
	}
}
