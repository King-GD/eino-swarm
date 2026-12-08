package store

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestGoalProgressReadsTheNewestNonblankManagerMessages(t *testing.T) {
	s := open(t)
	withThreads(t, s, "owner", "other")
	rows := []Event{
		{ThreadID: "owner", TurnID: "present", Kind: "agent_message", AgentID: "manager", Text: "outside limit"},
		{ThreadID: "owner", TurnID: "present", Kind: "agent_message", AgentID: "manager", Text: "one"},
		{ThreadID: "owner", TurnID: "present", Kind: "agent_message", Text: "legacy output"},
		{ThreadID: "owner", TurnID: "present", Kind: "agent_message", AgentID: "\t\u2002manager\u00a0", Text: "padded manager"},
		{ThreadID: "owner", TurnID: "past", Kind: "agent_message", AgentID: "manager", Text: "past turn"},
		{ThreadID: "owner", TurnID: "present", Kind: "agent_message", AgentID: "manager", Text: "four"},
		{ThreadID: "owner", TurnID: "present", Kind: "agent_message", AgentID: "manager", Text: "\n\u2003\u00a0"},
		{ThreadID: "owner", TurnID: "present", Kind: "agent_message", AgentID: "worker", Text: "worker output"},
		{ThreadID: "owner", TurnID: "present", Kind: "engine_restart_checkpoint", Text: strings.Repeat("private", 1024)},
		{ThreadID: "other", TurnID: "present", Kind: "agent_message", AgentID: "manager", Text: "other conversation"},
	}
	for i := range rows {
		if err := s.AppendEvent(&rows[i]); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.db.Model(&Event{}).Where("id = ?", rows[2].ID).Update("agent_id", nil).Error; err != nil {
		t.Fatal(err)
	}
	events, err := s.ListRecentManagerOutput(t.Context(), "owner", "present", "manager", 4)
	if err != nil {
		t.Fatal(err)
	}
	var text []string
	for _, ev := range events {
		text = append(text, ev.Text)
	}
	if want := []string{"one", "legacy output", "padded manager", "four"}; !slices.Equal(text, want) {
		t.Fatalf("goal progress sources = %v, want %v", text, want)
	}
}

func TestTurnToolCallReadStopsAfterTheMatchingCall(t *testing.T) {
	s := open(t)
	withThreads(t, s, "owner", "other")
	rows := []Event{
		{ThreadID: "owner", TurnID: "past", Kind: "tool_call", Text: "past call"},
		{ThreadID: "other", TurnID: "current", Kind: "tool_call", Text: "other conversation"},
		{ThreadID: "owner", TurnID: "current", Kind: "tool_call", Text: "first"},
		{ThreadID: "owner", TurnID: "current", Kind: "tool_result", Text: "not a call"},
		{ThreadID: "owner", TurnID: "current", Kind: "tool_call", Text: "matching"},
		{ThreadID: "owner", TurnID: "current", Kind: "tool_call", Text: "later"},
	}
	for i := range rows {
		if err := s.AppendEvent(&rows[i]); err != nil {
			t.Fatal(err)
		}
	}
	var visited []string
	match, err := s.HasTurnToolCall(t.Context(), "owner", "current", func(text string) bool {
		visited = append(visited, text)
		return text == "matching"
	})
	if err != nil || !match || !slices.Equal(visited, []string{"first", "matching"}) {
		t.Fatalf("visited=%v match=%t err=%v", visited, match, err)
	}
	if match, err = s.HasTurnToolCall(t.Context(), "owner", "current", func(string) bool { return false }); err != nil || match {
		t.Fatalf("exhausted calls: match=%t err=%v", match, err)
	}
	for _, wouldMatch := range []bool{false, true} {
		ctx, cancel := context.WithCancel(t.Context())
		visits := 0
		match, err = s.HasTurnToolCall(ctx, "owner", "current", func(string) bool {
			visits++
			cancel()
			return wouldMatch
		})
		cancel()
		if visits != 1 || match || !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled read with predicate %t: visits=%d match=%t err=%v", wouldMatch, visits, match, err)
		}
	}
}

func TestSteerLookupReturnsOnlyItsOwnConversationRetractions(t *testing.T) {
	s := open(t)
	withThreads(t, s, "owner", "other")
	rows := []Event{
		{ThreadID: "owner", TurnID: "active", Kind: "steer", Text: "inspect", Images: []ImageRef{{ID: "input", MIME: "image/png"}}},
		{ThreadID: "owner", TurnID: "active", Kind: "engine_restart_checkpoint", Text: strings.Repeat("private", 1024)},
		{ThreadID: "other", TurnID: "active", Kind: "steer_retracted", Text: `{"seq":1}`},
		{ThreadID: "owner", TurnID: "active", Kind: "steer_retracted", Text: "1"},
	}
	for i := range rows {
		if err := s.AppendEvent(&rows[i]); err != nil {
			t.Fatal(err)
		}
	}
	event, receipts, err := s.ReadSteerWithRetractions(t.Context(), "owner", "active", rows[0].Seq)
	if err != nil || event.Text != rows[0].Text || !slices.Equal(event.Images, rows[0].Images) {
		t.Fatalf("selected steer=%+v err=%v", event, err)
	}
	if len(receipts) != 1 || receipts[0].Seq != rows[3].Seq || receipts[0].Text != "1" {
		t.Fatalf("unexpected retractions: %+v", receipts)
	}
	if err := s.db.Exec("UPDATE events SET images = ? WHERE id = ?", "not-json", rows[0].ID).Error; err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.ReadSteerWithRetractions(t.Context(), "owner", "active", rows[0].Seq); err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("unreadable selected steer returned %v", err)
	}
}

func TestGoalAndSteerReadsReturnStoreErrors(t *testing.T) {
	s := open(t)
	if _, _, err := s.ReadSteerWithRetractions(t.Context(), "owner", "present", 1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing steer returned %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ListRecentManagerOutput(t.Context(), "owner", "present", "manager", 4); err == nil {
		t.Fatal("closed store was treated as empty goal progress")
	}
	if _, err := s.HasTurnToolCall(t.Context(), "owner", "present", func(string) bool { return true }); err == nil {
		t.Fatal("closed store was treated as missing tool calls")
	}
	if _, _, err := s.ReadSteerWithRetractions(t.Context(), "owner", "present", 1); err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("closed store was treated as missing steer: %v", err)
	}
}
