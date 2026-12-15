package engine

import (
	"errors"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

// The admission path used to replace the mode it observed before slash
// dispatch with the latest thread row. Reproduce a second client's exit at
// that exact boundary. An explicit goal cannot mutate the conversation first.
func TestPlanningInputKeepsFirstModeThroughCommandDispatch(t *testing.T) {
	for _, text := range []string{"Evaluate the routes.", "/goal evaluate the routes"} {
		t.Run(text, func(t *testing.T) {
			e := newTestEngine(t)
			th, err := e.CreateThread("Planning request", "", "")
			if err != nil {
				t.Fatal(err)
			}
			if err := e.SetPlanMode(th.ID, true); err != nil {
				t.Fatal(err)
			}
			var switched atomic.Bool
			if err := e.Store().DB().Callback().Query().After("gorm:query").Register("test:switch_on_first_planning_read", func(tx *gorm.DB) {
				current, ok := tx.Statement.Dest.(*store.Thread)
				if !ok || current.ID != th.ID || !current.PlanMode || !switched.CompareAndSwap(false, true) {
					return
				}
				if err := e.SetPlanMode(th.ID, false); err != nil {
					_ = tx.AddError(err)
				}
			}); err != nil {
				t.Fatal(err)
			}
			if turn, err := e.StartTurn(th.ID, text); !switched.Load() || turn != nil || !errors.Is(err, store.ErrPlanChanged) {
				t.Fatalf("started=%t switched=%t err=%v", turn != nil, switched.Load(), err)
			}
			if row, err := e.Store().GetThread(th.ID); err != nil || row.PlanMode || row.Goal != "" {
				t.Fatal("stale send modified the conversation", err)
			}
			if turns, err := e.Store().ListTurns(th.ID); err != nil || len(turns) != 0 {
				t.Fatal("stale send created a turn", err)
			}
		})
	}
}

func TestPlanningRestrictionsProtectCommandsAndQueueEvenWithoutATurn(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("Planning request", "", "")
	if err != nil {
		t.Fatal(err)
	}
	id := th.ID
	if err := e.runtimeFor("missing").requirePlanning(); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := e.StartTurnInput(id, UserInput{Text: "/image A blue sail.", RequirePlanning: true}); !errors.Is(err, ErrImageReadOnly) {
		t.Fatalf("generated in stale mode: %v", err)
	}
	if _, err := e.StartTurnInput(id, UserInput{Text: "/goal Make a chart.", RequirePlanning: true}); !errors.Is(err, store.ErrPlanChanged) {
		t.Fatal(err)
	}
	if _, err := e.EnqueueFollowupWithScope(id, "Review changes.", true); !errors.Is(err, store.ErrPlanChanged) {
		t.Fatal(err)
	}
	if _, err := e.DeliverComposerInput(id, DeliveryQueue, "", "", UserInput{Text: "Review changes.", RequirePlanning: true}); !errors.Is(err, store.ErrPlanChanged) {
		t.Fatal(err)
	}
	row, err := e.Store().EnqueueFollowup(id, "First task")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.RequeueFollowupWithScope(id, row.ID, "Second task", true); !errors.Is(err, store.ErrPlanChanged) {
		t.Fatal(err)
	}
	if _, err := e.SteerFollowupWithScope(id, row.ID, true); !errors.Is(err, store.ErrPlanChanged) {
		t.Fatal(err)
	}
	if got, err := e.Store().GetFollowup(id, row.ID); err != nil || got.Text != row.Text || !got.ExecutionAllowed {
		t.Fatalf("stale queue mutation %+v %v", got, err)
	}
	if err := e.SetPlanMode(id, true); err != nil {
		t.Fatal(err)
	}
	revised, err := e.RequeueFollowupWithScope(id, row.ID, "Revised", true)
	if err != nil || revised.ExecutionAllowed {
		t.Fatalf("unrestricted edit: %+v %v", revised, err)
	}
	turn, err := e.SteerFollowupWithScope(id, row.ID, true)
	if err != nil || turn.PlanModeAtStart == nil || !*turn.PlanModeAtStart {
		t.Fatal("planning retry", err)
	}
	waitForTurn(t, e, turn.ID)
	if err := e.SetPlanMode(id, false); err != nil {
		t.Fatal(err)
	}
}

// The no-call-ID composer shortcut must keep a malformed answer pending.
func TestPlanningComposerRetainsQuestionOnAnEmptyAnswer(t *testing.T) {
	provider.SetMockAskUser(true)
	t.Cleanup(func() { provider.SetMockAskUser(false) })
	e := newTestEngine(t)
	th, err := e.CreateThread("Question", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := e.StartTurn(th.ID, "Choose an approach")
	if err != nil {
		t.Fatal(err)
	}
	waitAskArmed(t, e, th.ID)
	if got, err := e.StartTurn(th.ID, " "); err == nil || got != nil || !e.Status(th.ID).AwaitingAnswer {
		t.Fatalf("unexpected empty answer, turn=%+v error=%v", got, err)
	}
	if _, err := e.StartTurnInput(th.ID, UserInput{Text: "Alternative", RequirePlanning: true}); !errors.Is(err, store.ErrPlanChanged) {
		t.Fatal(err)
	}
	if err := e.AnswerTurnInput(th.ID, AskInput{ExpectedTurnID: turn.ID, Text: "Alternative", RequirePlanning: true}); !errors.Is(err, store.ErrPlanChanged) {
		t.Fatal(err)
	}
	if err := e.AnswerTurnText(th.ID, "Proceed with the first route."); err != nil {
		t.Fatal(err)
	}
	waitForTurn(t, e, turn.ID)
}

// An explicit selection of revision zero is different from no revision.
func TestManualQueueSelectionStaysBoundToTheDisplayedRevision(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("Review", "", "")
	if err != nil {
		t.Fatal(err)
	}
	id := th.ID
	original, err := e.store.EnqueueFollowup(id, "Inspect")
	if err != nil {
		t.Fatal(err)
	}
	next, err := e.store.RequeueFollowup(id, original.ID, "Revise")
	if err != nil {
		t.Fatal(err)
	}
	for _, seq := range []int64{0, original.Seq} {
		if turn, err := e.SteerFollowupRevision(id, original.ID, false, &seq); turn != nil || !errors.Is(err, store.ErrDraftFollowupChanged) {
			t.Fatalf("version %d selected a replacement: %v %v", seq, turn, err)
		}
	}
	if _, err := e.DeliverComposerInput(id, DeliveryQueue, "", "", UserInput{Text: "Other", ExpectedFollowupSeq: &next.Seq}); !errors.Is(err, ErrInvalidDelivery) {
		t.Fatal(err)
	}
	got, err := e.selectedFollowup(id, original.ID, &next.Seq)
	if err != nil || got.Text != next.Text {
		t.Fatalf("fresh row: %v %v", got, err)
	}
	if _, err := e.selectedFollowup("missing", original.ID, &next.Seq); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
}
