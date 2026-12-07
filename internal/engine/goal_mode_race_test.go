package engine

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

// A semantic edit can read the original goal and then write after another
// human enables verification. The persisted text and mode must agree.
func TestConcurrentGoalModeChangeKeepsPlainGoalCompletable(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("Concurrent goal edits", "", "")
	if err != nil {
		t.Fatal(err)
	}
	const initial = "Discuss the current output."
	const semantic = "Summarize the revised output."
	if err := e.SetThreadGoal(th.ID, initial); err != nil {
		t.Fatal(err)
	}

	resume := holdGoalEditAfterRead(t, e, th.ID, initial, semantic)
	if err := e.SetThreadGoal(th.ID, `--verify "test -f output" Deliver the verified output.`); err != nil {
		t.Fatal(err)
	}
	resume()
	saved, err := e.Store().GetThread(th.ID)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Goal != semantic || saved.GoalVerificationSeq != 0 {
		t.Fatalf("plain goal retained another edit's verification identity: text=%q seq=%d", saved.Goal, saved.GoalVerificationSeq)
	}
	checkLastRecordedGoal(t, e, th.ID, KindGoalEdited, semantic)
	if err := e.CompleteThreadGoal(th.ID, "The revised output was summarized."); err != nil {
		t.Fatalf("the normal goal's completion was blocked: %v", err)
	}
}

func TestGoalEditReopensObjectiveThatCompletedAfterItsRead(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("Goal edit after completion", "", "")
	if err != nil {
		t.Fatal(err)
	}
	const initial = "Review the initial output."
	const replacement = "Review the revised output."
	if err := e.SetThreadGoal(th.ID, initial); err != nil {
		t.Fatal(err)
	}
	resume := holdGoalEditAfterRead(t, e, th.ID, initial, replacement)
	if err := e.CompleteThreadGoal(th.ID, "The initial output was reviewed."); err != nil {
		t.Fatal(err)
	}
	resume()
	saved, err := e.Store().GetThread(th.ID)
	if err != nil || saved.Goal != replacement || saved.GoalComplete || saved.GoalAutoTurns != 0 {
		t.Fatalf("a new goal inherited the closed goal's state: saved=%+v err=%v", saved, err)
	}
	checkLastRecordedGoal(t, e, th.ID, KindGoal, replacement)
}

func holdGoalEditAfterRead(t *testing.T, e *Engine, threadID, original, replacement string) func() {
	t.Helper()
	var armed atomic.Bool
	var resume sync.Once
	var actor sync.WaitGroup
	read := make(chan struct{})
	release := make(chan struct{})
	unblock := func() { resume.Do(func() { close(release) }) }
	t.Cleanup(func() {
		unblock()
		actor.Wait()
	})
	if err := e.Store().DB().Callback().Query().After("gorm:query").Register("pause-first-goal-read", func(tx *gorm.DB) {
		thread, ok := tx.Statement.Dest.(*store.Thread)
		if ok && thread.ID == threadID && thread.Goal == original && armed.CompareAndSwap(false, true) {
			close(read)
			<-release
		}
	}); err != nil {
		t.Fatal(err)
	}
	edited := make(chan error, 1)
	actor.Add(1)
	go func() {
		defer actor.Done()
		edited <- e.EditThreadGoal(threadID, replacement)
	}()
	select {
	case <-read:
	case <-time.After(5 * time.Second):
		t.Fatal("the goal edit did not read its original snapshot")
	}
	return func() {
		t.Helper()
		unblock()
		select {
		case err := <-edited:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the goal edit did not complete")
		}
	}
}

func checkLastRecordedGoal(t *testing.T, e *Engine, threadID, kind, text string) {
	t.Helper()
	events, err := e.Store().ListEvents(threadID, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) == 0 {
		t.Fatal("the goal timeline is empty")
	}
	last := events[len(events)-1]
	if last.Kind != kind || last.Text != text {
		t.Fatalf("the timeline disagrees with the current goal: %+v", last)
	}
}
