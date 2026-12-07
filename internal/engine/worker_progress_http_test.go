package engine

import (
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

const ordinaryProgressText = "The first inspection is complete. The next inspection is underway."

func TestOrdinaryTurnPublishesProgressAfterCollectingAndResuming(t *testing.T) {
	for _, action := range []string{"collect successor", "stop successor", "steer successor", "restart and collect successor"} {
		t.Run(action, func(t *testing.T) {
			f := newGoalWaitFixture(t, "ordinary-progress")
			if err := f.e.SetThreadGoal(f.thread.ID, "Keep inspecting the assigned inputs."); err != nil {
				t.Fatal(err)
			}
			if err := f.e.BlockThreadGoal(f.thread.ID, "Requires an external change."); err != nil {
				t.Fatal(err)
			}
			var err error
			sub := f.e.Subscribe(f.thread.ID)
			defer sub.Close()
			f.turn, err = f.e.StartTurn(f.thread.ID, "Continue inspecting the assigned inputs and report progress.")
			if err != nil {
				t.Fatal(err)
			}
			ordinaryEventually(t, func() bool {
				for {
					select {
					case ev := <-sub.C:
						if ev.Kind == "agent_message" && ev.Text == ordinaryProgressText {
							return true
						}
						if ev.Kind == KindMaxIterations {
							t.Fatalf("an explicit successor reopened a collection card: %s", ev.Text)
						}
					default:
						return false
					}
				}
			}, "verified progress was withheld from the live subscriber")
			turn, err := f.e.store.GetTurn(f.turn.ID)
			pending := f.pending()
			if err != nil || turn.Status != store.TurnRunning || f.e.Status(f.thread.ID).AwaitingContinue ||
				len(pending) != 1 || pending[0].AgentID != f.workerID() || pending[0].Generation != 2 || !pending[0].Running {
				t.Fatalf("progress did not preserve the live successor: turn=%+v pending=%+v error=%v", turn, pending, err)
			}
			stop := action == "stop successor"
			if action == "restart and collect successor" {
				f.e = coldRestartReplayEngine(t, f.e)
				if restored, err := f.e.ResumeOrphanedTurns(); err != nil || restored != 1 {
					t.Fatalf("restore=%d %v", restored, err)
				}
				ordinaryAwait(t, f.resumed, "restart treated progress as a final answer")
				pending = f.pending()
				if len(pending) != 1 || pending[0].AgentID != f.workerID() || pending[0].Generation != 2 {
					t.Fatalf("restart lost the original successor: %+v", pending)
				}
			}
			if action == "steer successor" {
				if err := f.e.Steer(f.thread.ID, "Prioritize inspecting the newest entry."); err != nil {
					t.Fatal(err)
				}
				f.awaitManagers(t, 5)
			}
			if stop {
				if err := f.e.Interrupt(f.thread.ID); err != nil {
					t.Fatal(err)
				}
				ordinaryAwait(t, f.cancelled[1], "Stop did not cancel the running successor request")
			} else {
				f.releaseWorker(1)
			}
			turn = waitForTurn(t, f.e, f.turn.ID)
			if stop && turn.Status != store.TurnCancelled || !stop && (turn.Status != store.TurnDone || turn.Final != goalWaitCollected) {
				t.Fatalf("original turn reached the wrong terminal outcome: %+v", turn)
			}
			events, err := f.e.store.ListTurnEvents(f.turn.ID)
			if err != nil {
				t.Fatal(err)
			}
			progress := 0
			for _, ev := range events {
				if ev.Kind == "agent_message" && ev.Text == ordinaryProgressText {
					progress++
				}
				if ev.Kind == KindMaxIterations || ev.Kind == KindWorkersCollectionResumed {
					t.Fatalf("progress consumed a collection pause or its automatic wake: %+v", ev)
				}
			}
			if progress != 1 {
				t.Fatalf("history published the progress %d times", progress)
			}
		})
	}
}
