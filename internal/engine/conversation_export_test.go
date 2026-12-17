package engine

import (
	"errors"
	"fmt"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestConversationExportFollowsSteerEditsAndOutputIdentity(t *testing.T) {
	e := newTestEngine(t)
	if _, err := e.ConversationExport(t.Context(), "missing"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	th := store.Thread{Title: "full history"}
	if err := e.store.CreateThread(&th); err != nil {
		t.Fatal(err)
	}
	turn := store.Turn{ThreadID: th.ID, Status: store.TurnDone}
	if err := e.store.CreateTurn(&turn); err != nil {
		t.Fatal(err)
	}
	add := func(kind, text, id string) int64 {
		t.Helper()
		ev := store.Event{ThreadID: th.ID, TurnID: turn.ID, Kind: kind, Text: text, MessageID: id, AgentID: "manager"}
		if err := e.store.AppendEvent(&ev); err != nil {
			t.Fatal(err)
		}
		return ev.Seq
	}
	add(KindUser, "initial", "")
	original := add(KindSteer, "superseded", "")
	retracted := add(KindSteer, "removed", "")
	add(KindSteer, goalSessionWrapSteer(), "")
	add(KindSteerRevised, fmt.Sprintf(`{"seq":%d,"text":"corrected"}`, original), "")
	add(KindSteerRetracted, fmt.Sprintf("%d", retracted), "")
	add("agent_message", "partial", "one")
	add("agent_message", "answer", "one")
	add("agent_message", "answer", "two")
	add("agent_message", "  ", "")
	add("done", "answer", "")
	turn = store.Turn{ThreadID: th.ID, Status: store.TurnDone}
	if err := e.store.CreateTurn(&turn); err != nil {
		t.Fatal(err)
	}
	add("done", "legacy final", "")
	doc, err := e.ConversationExport(t.Context(), th.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Messages) != 5 || doc.Title != th.Title {
		t.Fatalf("unexpected projection: %+v", doc)
	}
	for i, want := range []string{"initial", "corrected", "answer", "answer", "legacy final"} {
		if m := doc.Messages[i]; m.Text != want || (m.Role == "user") != (i < 2) {
			t.Fatalf("message %d: %+v", i, m)
		}
	}
}
