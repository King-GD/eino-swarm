package remote

import "testing"

// Both phone entry points must return a retryable row, not an apparent
// success followed by removal from the Watch queue.
func TestPhoneCannotInsertPlanningFollowupAfterLeavingPlanning(t *testing.T) {
	t.Setenv("ZWAI_MOCK_WORKER_DELAY_MS", "3000")
	e := testEngine(t)
	th, err := e.CreateThread("Waiting phone input", "", "")
	if err != nil {
		t.Fatal(err)
	}
	plan := func(on bool) {
		t.Helper()
		if err := e.SetPlanMode(th.ID, on); err != nil {
			t.Fatal(err)
		}
	}
	plan(true)
	r := newFollowupRelay(t, e)
	send := func(id string) string {
		t.Helper()
		started := r.rpc(t, Request{ID: id, Op: OpDeliver, ThreadID: th.ID, DeliveryMode: "queue", Text: "Inspect pending work."})
		if !started.OK || started.Delivery == nil || started.Delivery.TurnID == "" {
			t.Fatalf("start: %+v", started)
		}
		return started.Delivery.TurnID
	}
	stop := func(turn string) {
		t.Helper()
		if reply := r.rpc(t, Request{ID: "stop-" + turn, Op: OpStop, ThreadID: th.ID}); !reply.OK {
			t.Fatalf("stop: %+v", reply)
		}
		waitFollowupRelayIdle(t, e, th.ID, turn)
	}
	first := send("primary")
	if queued := r.rpc(t, Request{ID: "waiting", Op: OpDeliver, ThreadID: th.ID, DeliveryMode: "queue", Text: "Check the second source."}); !queued.OK {
		t.Fatalf("queue: %+v", queued)
	}
	stop(first)
	pending, err := e.ListFollowups(th.ID)
	if err != nil || len(pending) != 1 {
		t.Fatalf("missing waiting message: %+v %v", pending, err)
	}
	fid := pending[0].ID
	plan(false)
	refuse := func(req Request) {
		t.Helper()
		if reply := r.rpc(t, req); reply.OK || reply.Code != "followup_planning_required" {
			t.Fatalf("unexpected reply: %+v", reply)
		}
		if got, err := e.ListFollowups(th.ID); err != nil || len(got) != 1 || got[0].ID != fid {
			t.Fatalf("lost row: %+v %v", got, err)
		}
	}
	idle := Request{ID: "idle", Op: OpFollowupSteer, ThreadID: th.ID, FollowupID: fid}
	refuse(idle)
	next := send("ordinary")
	for _, mode := range []string{"steer", "interrupt"} {
		refuse(Request{ID: mode, Op: OpDeliver, ThreadID: th.ID, DeliveryMode: mode, ExpectedTurn: next, FollowupID: fid})
	}
	stop(next)
	plan(true)
	idle.ID = "resume"
	if reply := r.rpc(t, idle); !reply.OK {
		t.Fatalf("planning retry: %+v", reply)
	}
	resumed, err := e.Store().LatestTurn(th.ID)
	if err != nil || resumed.UserText != pending[0].Text || resumed.PlanModeAtStart == nil || !*resumed.PlanModeAtStart {
		t.Fatalf("retry: %+v %v", resumed, err)
	}
	stop(resumed.ID)
}
