package remote

import (
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestPhoneWatchReplayDoesNotResurrectBufferedOutputOfReplacedTurn(t *testing.T) {
	e := testEngine(t)
	thread, err := e.CreateThread("Edit while opening phone watch", "", "")
	if err != nil {
		t.Fatal(err)
	}
	// Resume at a nonzero cursor so the ready frame itself carries the rewind.
	retained := store.Event{ThreadID: thread.ID, Kind: "title", Text: thread.Title}
	if err := e.Store().AppendEvent(&retained); err != nil {
		t.Fatal(err)
	}
	entered, read := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(read) }) }
	original := readWatchHistory
	t.Cleanup(func() { readWatchHistory = original })
	readWatchHistory = func(p *LinkPump, id string, since int64) ([]store.Event, bool, error) {
		close(entered)
		<-read
		return original(p, id, since)
	}
	link := newFollowupRelay(t, e)
	defer release()
	raw, err := json.Marshal(Request{V: ProtocolV, ID: "resume", Op: OpWatch, ThreadID: thread.ID, Since: retained.Seq})
	if err != nil {
		t.Fatal(err)
	}
	if err := link.link.Send(raw); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(10 * time.Second)
	select {
	case <-entered:
	case <-deadline:
		t.Fatal("real phone watch did not subscribe before replay")
	}
	sub := e.Subscribe(thread.ID)
	defer sub.Close()
	old, err := e.StartTurn(thread.ID, "Original request")
	if err != nil {
		t.Fatal(err)
	}
	var from int64
	buffered := false
	for !buffered {
		select {
		case ev := <-sub.C:
			if ev.TurnID == old.ID && ev.Kind == engine.KindUser {
				from = ev.Seq
			}
			buffered = from > 0 && ev.TurnID == old.ID && ev.Seq == 0 && (ev.Kind == "reasoning_delta" || ev.Kind == "delta")
		case <-deadline:
			t.Fatal("the original model did not produce a volatile frame for the waiting subscriber")
		}
	}
	next, err := e.StartTurnInput(thread.ID, engine.UserInput{Text: "Revised request", FromEventSeq: from})
	if err != nil {
		t.Fatal(err)
	}
	release()
	markerSeen, currentFragment := false, false
	for !markerSeen || !currentFragment {
		resp := link.receive(t, deadline)
		if resp.ID == "resume" {
			for _, event := range resp.Events {
				if event.Kind == engine.KindRewound {
					markerSeen = true
				}
				if event.TurnID == old.ID {
					t.Fatalf("ready replay carried the deleted turn: %+v", event)
				}
			}
		}
		if event := resp.Event; event != nil {
			if event.TurnID == old.ID {
				t.Fatalf("phone push resurrected the deleted turn: seq %d kind %s (ready seen %v)", event.Seq, event.Kind, markerSeen)
			}
			if event.TurnID == next.ID && event.Seq == 0 && (event.Kind == "reasoning_delta" || event.Kind == "delta") {
				currentFragment = true
			}
		}
	}
}
