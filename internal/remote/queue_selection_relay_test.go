package remote

import "testing"

// Watch's copy may be older than the PC by the time the selected request
// arrives over the relay. The displayed row is the user's authorization.
func TestPhoneQueueSelectionCannotConsumeAnUnseenEdit(t *testing.T) {
	for _, route := range []string{"idle", "steer", "interrupt", "drop"} {
		t.Run(route, func(t *testing.T) {
			t.Setenv("ZWAI_MOCK_WORKER_DELAY_MS", "3000")
			e := testEngine(t)
			th, err := e.CreateThread("Review", "", "")
			if err != nil {
				t.Fatal(err)
			}
			r := newFollowupRelay(t, e)
			req := Request{ID: "selection", ThreadID: th.ID, Op: OpFollowupSteer}
			if route == "drop" {
				req.Op = OpFollowupDrop
			}
			if route == "steer" || route == "interrupt" {
				start := r.rpc(t, Request{ID: "start", ThreadID: th.ID, Op: OpDeliver, DeliveryMode: "queue", Text: "Check the inventory."})
				if !start.OK || start.Delivery == nil || start.Delivery.TurnID == "" {
					t.Fatalf("no active turn: %+v", start)
				}
				req.Op, req.DeliveryMode, req.ExpectedTurn = OpDeliver, route, start.Delivery.TurnID
			}
			before, err := e.Store().EnqueueFollowup(th.ID, "Check the saved draft")
			if err != nil {
				t.Fatal(err)
			}
			seen := r.rpc(t, Request{ID: "view", ThreadID: th.ID, Op: OpWatch})
			if !seen.OK || seen.Status == nil || seen.Status.Followups == nil || len(*seen.Status.Followups) != 1 {
				t.Fatalf("missing snapshot: %s %s", seen.Op, seen.Code)
			}
			selected := (*seen.Status.Followups)[0]
			req.FollowupID = selected.ID
			req.Selection = &QueueSelection{Action: req.Op, Seq: &selected.Seq}
			req.Op = OpFollowupSelection
			next, err := e.RequeueFollowup(th.ID, before.ID, "Replace the draft")
			if err != nil || next.Seq == selected.Seq {
				t.Fatalf("could not edit: %+v %v", next, err)
			}
			reply := r.rpc(t, req)
			rows, err := e.ListFollowups(th.ID)
			if reply.OK || reply.Code != "followup_changed" || err != nil || len(rows) != 1 || rows[0].Text != next.Text {
				t.Fatalf("selected=%d replacement=%d ok=%t code=%s rows=%d error=%v", selected.Seq, next.Seq, reply.OK, reply.Code, len(rows), err)
			}
			if reply.Followups == nil || reply.FollowupSnapshot == nil || len(*reply.Followups) != 1 || (*reply.Followups)[0].Seq != next.Seq {
				t.Fatal("phone could not refresh its stale selection")
			}
			req.ID = "confirmed"
			req.Selection.Seq = &next.Seq
			ok := r.rpc(t, req)
			if !ok.OK || ok.Followups == nil || len(*ok.Followups) != 0 {
				t.Fatalf("cannot accept the new selection: ok=%t code=%s", ok.OK, ok.Code)
			}
		})
	}
}

// Even a matching revision cannot relax planning when the PC changes mode.
func TestPhoneQueueSelectionPreservesTheDisplayedPlanningMode(t *testing.T) {
	e := testEngine(t)
	th, err := e.CreateThread("Review", "", "")
	if err != nil {
		t.Fatal(err)
	}
	r := newFollowupRelay(t, e)
	item, err := e.Store().EnqueueFollowup(th.ID, "Review the current draft")
	if err != nil {
		t.Fatal(err)
	}
	req := Request{ID: "stale-plan", ThreadID: th.ID, Op: OpFollowupSelection, FollowupID: item.ID, Selection: &QueueSelection{Action: OpFollowupSteer, Seq: &item.Seq, PlanningOnly: true}}
	if err := e.SetPlanMode(th.ID, true); err != nil {
		t.Fatal(err)
	}
	watch := r.rpc(t, Request{ID: "open", ThreadID: th.ID, Op: OpOpen})
	if !watch.OK || watch.Detail == nil || !watch.Detail.PlanOn {
		t.Fatal("missing plan state")
	}
	if err := e.SetPlanMode(th.ID, false); err != nil {
		t.Fatal(err)
	}
	rejected := r.rpc(t, req)
	rows, err := e.ListFollowups(th.ID)
	if rejected.OK || rejected.Code != "plan_changed" || err != nil || len(rows) != 1 {
		t.Fatalf("crossed planning: %s %v", rejected.Code, err)
	}
	if err := e.SetPlanMode(th.ID, true); err != nil {
		t.Fatal(err)
	}
	req.ID = "review"
	reply := r.rpc(t, req)
	turns, err := e.Store().ListTurns(th.ID)
	if !reply.OK || err != nil || len(turns) != 1 || turns[0].PlanModeAtStart == nil || !*turns[0].PlanModeAtStart {
		t.Fatalf("expected a planning turn: %s %v", reply.Code, err)
	}
}

func TestPhoneQueueSelectionDoesNotDowngradeToAnUnversionedAction(t *testing.T) {
	e := testEngine(t)
	p, replies := catalogPump(t, e)
	var zero int64
	fresh := func() Request {
		return Request{ID: "guard", Op: OpFollowupSelection, ThreadID: "unknown", FollowupID: "item", Selection: &QueueSelection{Action: OpFollowupSteer, Seq: &zero}}
	}
	check := func(req Request, code string) {
		t.Helper()
		dispatchCatalog(p, req)
		if got := takeCatalogReply(t, replies); got.OK || got.Code != code {
			t.Fatalf("op=%q selection=%+v want %s got %s", req.Op, req.Selection, code, got.Code)
		}
	}
	p.allow = func() (bool, bool) { return false, true }
	check(fresh(), "login_required")
	p.allow = func() (bool, bool) { return true, false }
	check(fresh(), "not_found")
	for _, mutate := range []func(*Request){
		func(q *Request) { q.Selection = nil },
		func(q *Request) { q.Selection.Seq = nil },
		func(q *Request) { q.Selection.Action = OpSend },
		func(q *Request) { q.Selection.Action = OpFollowupSelection },
		func(q *Request) { q.PlanningAction = OpFollowupSteer },
		func(q *Request) { q.Op = OpFollowupSteer },
		func(q *Request) { q.ThreadID = " " },
		func(q *Request) { q.FollowupID = "" },
		func(q *Request) { q.Text = "other" },
		func(q *Request) { q.Puts = []string{"file"} },
		func(q *Request) { q.ExpectedTurn = "old" },
		func(q *Request) { q.Selection.Action = OpFollowupDrop; q.Selection.PlanningOnly = true },
		func(q *Request) { q.Selection.Action = OpDeliver; q.DeliveryMode = "queue" },
		func(q *Request) { q.Selection.Action = OpDeliver; q.DeliveryMode = "interrupt" },
	} {
		req := fresh()
		mutate(&req)
		check(req, "bad_request")
	}
	if !lanReceiptOp(OpFollowupSelection) {
		t.Fatal("queue change needs a recoverable receipt")
	}
}
