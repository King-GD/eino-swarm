package engine

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/schema"
	"gorm.io/gorm"
)

func TestAskAnswerAdmissionRequiresAValidPublishedQuestion(t *testing.T) {
	for _, scenario := range []string{"unpublished", "wrong call", "invalid arguments", "parallel sibling", "unreadable call"} {
		t.Run(scenario, func(t *testing.T) {
			e := newTestEngineAt(t, t.TempDir())
			rt, turn, _ := holdAskAnswerTurn(t, e)
			args := restartReplayAskArguments(t, "decision")
			const callID = "selected-call"
			if scenario != "unpublished" {
				published := args
				if scenario == "invalid arguments" {
					published = `{"questions":[]}`
				}
				recordRestartReplayAsk(e, turn, callID, published)
			}
			if scenario == "parallel sibling" {
				// This call reached the event view before the first valid call
				// in the actual manager batch. Its view cannot authorize it.
				first := restartReplayAskMessage("first-in-batch", args)
				later := restartReplayAskMessage(callID, args)
				rt.reg.SetHistory([]*schema.Message{schema.AssistantMessage("", append(first.ToolCalls, later.ToolCalls...))})
			}
			if scenario == "unreadable call" {
				var failOnce sync.Once
				if err := e.Store().DB().Callback().Query().Before("gorm:query").Register("reject_ask_call_read", func(tx *gorm.DB) {
					if tx.Statement.Table == "events" {
						failOnce.Do(func() { tx.AddError(errors.New("published call unavailable")) })
					}
				}); err != nil {
					t.Fatal(err)
				}
			}
			expected := callID
			if scenario == "wrong call" {
				expected = "other-call"
			}
			if err := e.AnswerTurnInput(turn.ThreadID, AskInput{
				ExpectedTurnID: turn.ID, CallID: expected, Text: "select the first option",
			}); !errors.Is(err, ErrAskMismatch) {
				t.Fatalf("an invalid early answer was admitted: %v", err)
			}
			rt.mu.Lock()
			stash, accepted := rt.askStash, rt.acceptedAsk
			rt.mu.Unlock()
			if stash != nil || accepted != nil {
				t.Fatal("refusal left an answer in the runtime or checkpoint")
			}
		})
	}
}

func TestAskAnswerAdmissionRechecksTheTurnAndWaiterBeforeDelivery(t *testing.T) {
	const oldCall = "first-question"
	for _, scenario := range []string{"new turn reuses provider call ID", "new waiter in same turn", "human stopped"} {
		t.Run(scenario, func(t *testing.T) {
			e := newTestEngine(t)
			rt, original, release := holdAskAnswerTurn(t, e)
			args := restartReplayAskArguments(t, "decision")
			recordRestartReplayAsk(e, original, oldCall, args)
			turnID, callID, questions, err := rt.askForAnswer(original.ID, oldCall)
			if err != nil || callID != oldCall || turnID != original.ID || len(questions) != 1 {
				t.Fatalf("did not validate the original call: turn=%s call=%s questions=%v error=%v", turnID, callID, questions, err)
			}
			if scenario == "human stopped" {
				if err := e.Interrupt(original.ThreadID); err != nil {
					t.Fatal(err)
				}
				if err := rt.acceptAsk(turnID, callID, FreeTextAnswers(questions, "old reply")); !errors.Is(err, ErrIdle) {
					t.Fatalf("a validated answer survived Stop: %v", err)
				}
				return
			}
			active, activeCall := original.ID, "next-question"
			if scenario == "new turn reuses provider call ID" {
				if err := e.Store().FinishTurn(original.ID, store.TurnDone, "continued", ""); err != nil {
					t.Fatal(err)
				}
				release()
				t.Cleanup(holdTurn(t, e, original.ThreadID))
				active, activeCall = rt.currentTurnID(), oldCall
			}
			waitCtx, cancel := context.WithCancel(t.Context())
			delivered := make(chan askReply, 1)
			go func() {
				answers, err := rt.waitAskCall(waitCtx, questions, activeCall, KindAskReady)
				delivered <- askReply{answers: answers, err: err}
			}()
			defer func() {
				cancel()
				if delivered != nil {
					select {
					case <-delivered:
					case <-time.After(2 * time.Second):
						t.Error("ask waiter did not exit after cancellation")
					}
				}
			}()
			waitAskArmed(t, e, original.ThreadID)
			if err := e.AnswerTurnInput(original.ThreadID, AskInput{
				ExpectedTurnID: original.ID, CallID: oldCall, Text: "old reply",
			}); !errors.Is(err, ErrAskMismatch) {
				t.Fatalf("an obsolete answer reached the replacement question: %v", err)
			}
			if err := rt.acceptAsk(turnID, callID, FreeTextAnswers(questions, "validated old reply")); !errors.Is(err, ErrAskMismatch) {
				t.Fatalf("a change after validation sent the old answer to the new question: %v", err)
			}
			if err := e.AnswerTurn(original.ThreadID, activeCall, nil); err == nil || !strings.Contains(err.Error(), "missing an answer") {
				t.Fatalf("a blank structured answer settled the replacement question: %v", err)
			}
			if err := e.AnswerTurnInput(original.ThreadID, AskInput{
				ExpectedTurnID: active, CallID: activeCall, Text: "the new reply",
			}); err != nil {
				t.Fatal(err)
			}
			select {
			case got := <-delivered:
				delivered = nil
				if answer := got.answers["decision"].Answers; got.err != nil || len(answer) != 1 || answer[0] != "the new reply" {
					t.Fatalf("the replacement waiter received the wrong answer: %+v", got)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("the replacement waiter did not receive its accepted answer")
			}
		})
	}
}

func TestAskAnswerAdmissionPreservesRepliesAlreadyInTransit(t *testing.T) {
	const turnID, callID = "current-turn", "original-call"
	answers := AskAnswers{"decision": {Answers: []string{"first reply"}}}
	rt := &runtime{running: true, turnID: turnID}
	if err := rt.acceptAsk(turnID, callID, answers); err != nil {
		t.Fatal(err)
	}
	if err := rt.acceptAsk(turnID, "another-call", AskAnswers{}); !errors.Is(err, ErrAskMismatch) {
		t.Fatalf("another early reply replaced the stashed answer: %v", err)
	}
	if rt.askStashCallID != callID || rt.acceptedAsk == nil || rt.acceptedAsk.CallID != callID {
		t.Fatal("the accepted early reply lost its identity")
	}

	waiter := &pendingAsk{callID: callID, ch: make(chan askReply, 1)}
	rt = &runtime{running: true, turnID: turnID, ask: waiter}
	// Shutdown can signal the channel before its waiter receives the cancel.
	if !rt.interruptTurn("") {
		t.Fatal("the owning runtime could not cancel its waiter")
	}
	if err := rt.acceptAsk(turnID, callID, answers); !errors.Is(err, ErrAskMismatch) {
		t.Fatalf("an answer replaced a buffered cancellation: %v", err)
	}
	if reply := <-waiter.ch; !errors.Is(reply.err, context.Canceled) || rt.acceptedAsk != nil {
		t.Fatalf("cancellation was reported as an accepted answer: %+v", reply)
	}
}

func holdAskAnswerTurn(t *testing.T, e *Engine) (*runtime, *store.Turn, func()) {
	t.Helper()
	thread, err := e.CreateThread("question admission", "", "")
	if err != nil {
		t.Fatal(err)
	}
	release := sync.OnceFunc(holdTurn(t, e, thread.ID))
	t.Cleanup(release)
	rt := e.runtimeFor(thread.ID)
	turn, err := e.Store().GetTurn(rt.currentTurnID())
	if err != nil {
		t.Fatal(err)
	}
	return rt, turn, release
}
