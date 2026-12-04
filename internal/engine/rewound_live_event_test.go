package engine

import (
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestRewoundLiveEventOnlyRejectsVolatileFramesOfRemovedTurns(t *testing.T) {
	e := newTestEngine(t)
	threadID, cut, _ := rewindableThread(t, e)
	removed, err := e.Store().GetEvent(threadID, cut)
	if err != nil {
		t.Fatal(err)
	}
	retained, err := e.Store().GetEvent(threadID, 1)
	if err != nil {
		t.Fatal(err)
	}
	volatile := store.Event{ThreadID: threadID, TurnID: removed.TurnID, Kind: "delta"}
	if e.RewoundLiveEvent(volatile) {
		t.Fatal("ordinary live output stopped before the rewind")
	}
	if err := e.applyRewind(threadID, cut); err != nil {
		t.Fatal(err)
	}
	if !e.RewoundLiveEvent(volatile) {
		t.Fatal("a deleted turn's volatile frame may not leave the subscription buffer")
	}
	for _, ev := range []store.Event{*removed, {ThreadID: threadID, TurnID: retained.TurnID}, {ThreadID: threadID}} {
		if e.RewoundLiveEvent(ev) {
			t.Fatalf("unordered or unowned event suppressed by the removed turn: %+v", ev)
		}
	}
}
