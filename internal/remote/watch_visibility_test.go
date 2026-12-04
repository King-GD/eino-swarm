package remote

import (
	"testing"
	"time"
)

func TestRenewedPhoneViewBelongsToItsLiveWatch(t *testing.T) {
	e := testEngine(t)
	thread, err := e.CreateThread("watched transcript", "", "")
	if err != nil {
		t.Fatal(err)
	}
	phone := newFollowupRelay(t, e)
	ready := phone.rpc(t, Request{ID: "watch", Op: OpWatch, ThreadID: thread.ID})
	if !ready.OK || ready.WatchID == "" {
		t.Fatalf("opening watch: %+v", ready)
	}
	pump := (<-phone.handlerReady).pump
	pump.mu.Lock()
	pump.watchViewTTL = time.Second
	pump.mu.Unlock()
	viewing := true
	visible := Request{ID: "visible", Op: OpWatchVisibility, ThreadID: thread.ID, WatchID: ready.WatchID, Viewing: &viewing}
	if reply := phone.rpc(t, visible); !reply.OK {
		t.Fatalf("start viewing: %+v", reply)
	}
	pump.mu.Lock()
	first := pump.watchView
	pump.watchViewTTL = phoneWatchViewTTL
	pump.mu.Unlock()
	visible.ID = "renewed"
	if reply := phone.rpc(t, visible); !reply.OK {
		t.Fatalf("renew viewing: %+v", reply)
	}
	// Let the original timer reach its scheduled deadline. Its callback sees
	// the renewed lease, and the same observer remains registered.
	time.Sleep(time.Second)
	pump.mu.Lock()
	renewed := pump.watchView
	pump.mu.Unlock()
	if renewed == nil || renewed != first {
		t.Fatal("the original timer cleared or replaced a renewed phone view")
	}

	// Deleting the conversation closes its subscriber, while the sealed phone
	// link stays open and can still send a delayed renewal.
	if err := e.DeleteThread(thread.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		pump.mu.Lock()
		defer pump.mu.Unlock()
		return pump.watchID == "" && pump.watchView == nil
	}, "the ended watch's observer to be released")
	visible.ID = "late-renewal"
	if reply := phone.rpc(t, visible); reply.OK {
		t.Fatal("a late renewal reactivated a closed subscription")
	}
}
