package remote

import (
	"encoding/base64"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

func stagePhoneText(t *testing.T, r *followupRelay) string {
	t.Helper()
	req := Request{ID: "stage", Op: OpPut, PutID: "text-1", Part: 1, Parts: 1, Name: "evidence.txt", MIME: "text/plain", Data: base64.StdEncoding.EncodeToString([]byte("one sample"))}
	if got := r.rpc(t, req); !got.OK || got.Put == nil {
		t.Fatalf("stage: %+v", got)
	}
	return req.PutID
}

// Older phones cannot describe their composer state. Once the PC has
// seen planning, a later read during attachment delivery cannot broaden it.
func TestPhoneUploadKeepsTheFirstPlanningRead(t *testing.T) {
	for _, op := range []string{OpSend, OpSteer, OpDeliver} {
		t.Run(op, func(t *testing.T) {
			e := testEngine(t)
			th, err := e.CreateThread("Read-only handoff", "", "")
			if err != nil {
				t.Fatal(err)
			}
			if err := e.SetPlanMode(th.ID, true); err != nil {
				t.Fatal(err)
			}
			r := newFollowupRelay(t, e)
			put := stagePhoneText(t, r)
			var switched atomic.Bool
			if err := e.Store().DB().Callback().Query().After("gorm:query").Register("test:phone_leaves_planning", func(tx *gorm.DB) {
				current, ok := tx.Statement.Dest.(*store.Thread)
				if !ok || (current.ID != "" && current.ID != th.ID) || !current.PlanMode || !switched.CompareAndSwap(false, true) {
					return
				}
				if err := e.SetPlanMode(th.ID, false); err != nil {
					_ = tx.AddError(err)
				}
			}); err != nil {
				t.Fatal(err)
			}
			req := Request{ID: "send", Op: op, ThreadID: th.ID, Text: "Review this file.", Puts: []string{put}}
			if op == OpDeliver {
				req.DeliveryMode = "queue"
			}
			reply := r.rpc(t, req)
			turns, err := e.Store().ListTurns(th.ID)
			if !switched.Load() || reply.OK || reply.Code != "plan_changed" || err != nil || len(turns) != 0 {
				enteredExecution := len(turns) == 1 && turns[0].PlanModeAtStart != nil && !*turns[0].PlanModeAtStart
				t.Fatalf("switch=%v ok=%v code=%q turns=%d execution=%t err=%v", switched.Load(), reply.OK, reply.Code, len(turns), enteredExecution, err)
			}
		})
	}
}

// A watch snapshot can be older than the frame. The PC must reject the
// submission before consuming the attachment or changing model preferences.
func TestPhonePlanningSubmissionsPreserveStagedInputAcrossAStaleView(t *testing.T) {
	t.Setenv("ZWAI_MOCK_WORKER_DELAY_MS", "3000")
	e := testEngine(t)
	th, err := e.CreateThread("Phone preflight", "", "")
	if err != nil {
		t.Fatal(err)
	}
	r := newFollowupRelay(t, e)
	plan := func(value bool) {
		t.Helper()
		if err := e.SetPlanMode(th.ID, value); err != nil {
			t.Fatal(err)
		}
	}
	plan(true)
	opened := r.rpc(t, Request{ID: "view", Op: OpOpen, ThreadID: th.ID})
	if !opened.OK || opened.Detail == nil || !opened.Detail.PlanOn {
		t.Fatalf("missing planning snapshot: %+v", opened)
	}
	put := stagePhoneText(t, r)
	plan(false)
	replacement := "Review the attachment again."
	for _, op := range []string{OpSend, OpSteer, OpDeliver, OpEditInput, OpFollowupSteer, OpAnswer} {
		req := Request{ID: "stale-" + op, ThreadID: th.ID, Op: OpPlanningInput, PlanningAction: op, Text: replacement}
		switch op {
		case OpEditInput:
			req.FromEventSeq = 1
			req.Replacement = &replacement
		case OpAnswer:
			req.CallID = "waiting"
		case OpFollowupSteer:
			req.FollowupID = "pending"
		default:
			req.DeliveryMode = "queue"
			req.Puts = []string{put}
			req.Model = "not-available"
		}
		if got := r.rpc(t, req); got.OK || got.Code != "plan_changed" || got.Delivery != nil {
			t.Fatalf("stale %s: %+v", op, got)
		}
	}
	if got, err := e.Store().GetThread(th.ID); err != nil || got.Model != th.Model || got.PlanMode {
		t.Fatal("changed conversation", got, err)
	}
	if turns, err := e.Store().ListTurns(th.ID); err != nil || len(turns) != 0 {
		t.Fatal("started a turn", err)
	}
	plan(true)
	submit := Request{ID: "again", Op: OpPlanningInput, PlanningAction: OpDeliver, DeliveryMode: "queue", ThreadID: th.ID, Text: replacement, Puts: []string{put}}
	ok := r.rpc(t, submit)
	if !ok.OK || ok.Delivery == nil || ok.Delivery.TurnID == "" {
		t.Fatalf("the original staged file should still be available: %+v", ok)
	}
	turn, err := e.Store().GetTurn(ok.Delivery.TurnID)
	if err != nil || turn.PlanModeAtStart == nil || !*turn.PlanModeAtStart {
		t.Fatal("resend escaped planning", turn, err)
	}
	queued := r.rpc(t, Request{ID: "queue", Op: OpPlanningInput, PlanningAction: OpSend, ThreadID: th.ID, Text: "Check the other sample."})
	if !queued.OK || queued.Followups == nil || len(*queued.Followups) != 1 {
		t.Fatalf("missing queued row: %+v", queued)
	}
	if stopped := r.rpc(t, Request{ID: "stop", Op: OpStop, ThreadID: th.ID}); !stopped.OK {
		t.Fatal(stopped.Code)
	}
	waitFollowupRelayIdle(t, e, th.ID, turn.ID)
	plan(false)
	if got := r.rpc(t, Request{ID: "row", Op: OpFollowupSteer, ThreadID: th.ID, FollowupID: (*queued.Followups)[0].ID}); got.OK || got.Code != "followup_planning_required" {
		t.Fatalf("legacy send lost planning state: %+v", got)
	}
}

// Restrict this operation to submitting input. No routing to unrelated
// actions, reads, nested wrappers or work refused by the current PC.
func TestPhonePlanningWrapperCannotBypassAdmission(t *testing.T) {
	e := testEngine(t)
	p, replies := catalogPump(t, e)
	req := Request{ID: "guard", Op: OpPlanningInput, ThreadID: "unknown", PlanningAction: OpSend}
	check := func(code string) {
		t.Helper()
		dispatchCatalog(p, req)
		if got := takeCatalogReply(t, replies); got.OK || got.Code != code {
			t.Fatalf("%s got %+v", req.PlanningAction, got)
		}
	}
	p.allow = func() (bool, bool) { return false, true }
	check("login_required")
	p.allow = func() (bool, bool) { return true, false }
	check("not_found")
	for _, op := range []string{"", OpMeta, OpStart, OpStop, OpSetProductMode, OpPlanningInput, OpEditInput, OpFollowupDrop, " " + OpSend} {
		req.PlanningAction = op
		check("bad_request")
	}
	req.PlanningAction = OpSend
	req.ThreadID = " "
	check("bad_request")
	if !lanReceiptOp(OpPlanningInput) {
		t.Fatal("an interrupted LAN response must be recoverable without resending")
	}
}

// A running hint can outlive the original manager. A refusal must not
// be treated like idle and start an execution turn.
func TestPhonePlanningRefusalIsNotAnIdleFallback(t *testing.T) {
	e := testEngine(t)
	th, err := e.CreateThread("Finished planning", "", "")
	if err != nil {
		t.Fatal(err)
	}
	in := engine.UserInput{Text: "Review this stage.", RequirePlanning: true}
	if err := deliverUser(e, th.ID, in, true); !errors.Is(err, store.ErrPlanChanged) {
		t.Fatalf("planning refusal became a new turn: %v", err)
	}
	if got, err := e.Store().ListTurns(th.ID); err != nil || len(got) != 0 {
		t.Fatal("unexpected turn", err)
	}
}
