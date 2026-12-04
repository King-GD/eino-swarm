package engine

import (
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

func TestMovingTheProjectWaitsForAnEditedTurnsRegistryClaim(t *testing.T) {
	e := newTestEngine(t)
	thread, _, _, original := parkedRewindSource(t, e)
	project, err := e.CreateProject("Move target", "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	reading, releaseRead := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseRead) }) }
	var observed atomic.Bool
	if err := e.Store().DB().Callback().Query().Before("gorm:query").Register("test-rewind-project-move", func(tx *gorm.DB) {
		// The replacement is already durable when its replay reads these
		// conversational columns, before it claims its manager Registry.
		if slices.Contains(tx.Statement.Selects, "event_seq") && observed.CompareAndSwap(false, true) {
			close(reading)
			<-releaseRead
		}
	}); err != nil {
		t.Fatal(err)
	}
	type editResult struct {
		turn *store.Turn
		err  error
	}
	edited := make(chan editResult, 1)
	var calls sync.WaitGroup
	t.Cleanup(func() { release(); calls.Wait() })
	calls.Go(func() {
		turn, err := e.StartTurnInput(thread.ID, UserInput{Text: "Edited request", FromEventSeq: original.Seq})
		edited <- editResult{turn: turn, err: err}
	})
	select {
	case <-reading:
	case <-time.After(5 * time.Second):
		t.Fatal("edit did not reach the post-commit replay read")
	}
	requesting := make(chan struct{})
	moved := make(chan error, 1)
	calls.Go(func() {
		close(requesting)
		moved <- e.MoveThread(thread.ID, project.ID)
	})
	<-requesting
	select {
	case err := <-moved:
		t.Fatalf("project move overtook the edited turn's registry claim: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	release()
	select {
	case result := <-edited:
		if result.err != nil || result.turn == nil || result.turn.ProjectID != thread.ProjectID || result.turn.Status != store.TurnRunning {
			t.Fatalf("edit did not acquire its original project owner: %+v (%v)", result.turn, result.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("edit remained blocked after its storage read resumed")
	}
	select {
	case err := <-moved:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("project move never resumed after the edited turn occupied its runtime")
	}
}
