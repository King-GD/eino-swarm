package store

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestConversationExportSelectsOnlyLocalVisibleProse(t *testing.T) {
	s := open(t)
	th := mustThread(t, s)
	other := mustThread(t, s)
	turn := Turn{ThreadID: th.ID, Status: TurnDone}
	quiet := Turn{ThreadID: th.ID, Status: TurnDone, Quiet: true}
	for _, row := range []*Turn{&turn, &quiet} {
		if err := s.CreateTurn(row); err != nil {
			t.Fatal(err)
		}
	}
	events := []Event{
		{Kind: "user_message", Text: "first", Images: []ImageRef{{Name: "private.png"}}},
		{Kind: "reasoning", Text: "thought"}, {Kind: "agent_message", AgentID: "worker"},
		{Kind: "tool_result", Text: strings.Repeat("data", 50000)},
		{Kind: "agent_message", SourceThreadID: other.ID},
		{Kind: "user_message", Role: "runtime"},
		{Kind: "agent_message", Role: "worker"},
		{Kind: "agent_message", WorkRecordPayload: true},
		{Kind: "agent_message", ToolCallID: "not prose"},
		{Kind: "agent_message", Err: "diagnostic"},
		{Kind: "agent_message", TurnID: quiet.ID},
		{Kind: "agent_message", ThreadID: other.ID},
		{Kind: "steer", Role: "human", Text: "follow up"},
		{Kind: "agent_message", AgentID: "manager", Role: "manager", Text: "last"},
	}
	for i := range events {
		e := &events[i]
		if e.ThreadID == "" {
			e.ThreadID = th.ID
		}
		if e.TurnID == "" {
			e.TurnID = turn.ID
		}
		if e.Text == "" {
			e.Text = "hidden"
		}
		if err := s.AppendEvent(e); err != nil {
			t.Fatal(err)
		}
	}
	title, rows, err := s.ReadConversationExport(t.Context(), th.ID)
	if err != nil || title != th.Title || len(rows) != 3 || rows[0].Text != "first" || len(rows[0].Images) != 0 || rows[1].Text != "follow up" || rows[2].Text != "last" {
		t.Fatalf("projection err=%v title=%s rows=%d", err, title, len(rows))
	}
	if _, _, err := s.ReadConversationExport(t.Context(), "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing=%v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := s.ReadConversationExport(ctx, th.ID); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := s.db.Exec("UPDATE events SET text=zeroblob(?) WHERE seq = ? AND thread_id = ?", maxExportSourceBytes, rows[0].Seq, th.ID).Error; err != nil {
		t.Fatal(err)
	}
	if _, partial, err := s.ReadConversationExport(t.Context(), th.ID); !errors.Is(err, ErrExportTooLarge) || partial != nil {
		t.Fatal("oversized source must not produce a partial document", err)
	}
	if err := s.db.Exec("DROP TABLE events").Error; err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.ReadConversationExport(t.Context(), th.ID); err == nil {
		t.Fatal("missing history accepted")
	}
}
