package store

import (
	"context"
	"strings"
	"testing"
)

func TestReviewHistoryScopesTurnStatusAndSourceBodies(t *testing.T) {
	s := open(t)
	withThreads(t, s, "here", "elsewhere")
	for _, turn := range []Turn{
		{ID: "first", ThreadID: "here", Status: TurnDone},
		{ID: "reviewed", ThreadID: "here", Status: TurnDone, Final: "report"},
		{ID: "active", ThreadID: "here", Status: TurnRunning},
		{ID: "unrelated", ThreadID: "elsewhere", Status: TurnDone},
	} {
		if err := s.CreateTurn(&turn); err != nil {
			t.Fatal(err)
		}
	}
	for _, event := range []Event{
		{ThreadID: "here", TurnID: "reviewed", Kind: "spawned", Text: "unneeded prompt"},
		{ThreadID: "here", TurnID: "reviewed", Kind: "tool_result", ToolCallID: "call", ToolReceiptScope: "scope", Text: "observed", WorkerGeneration: 4},
		{ThreadID: "here", TurnID: "first", Kind: "tool_result", Text: "another turn"},
		{ThreadID: "here", TurnID: "reviewed", Kind: "engine_restart_checkpoint", Text: "opaque body"},
		{ThreadID: "here", TurnID: "reviewed", Kind: "tool_result", Text: "beyond the snapshot"},
	} {
		if err := s.AppendEvent(&event); err != nil {
			t.Fatal(err)
		}
	}
	turn, err := s.LatestReviewTurn(t.Context(), "here")
	if err != nil || turn.ID != "reviewed" || turn.Final != "report" {
		t.Fatalf("latest review turn=%+v err=%v", turn, err)
	}
	rows, err := s.ListReviewSourceEvents(t.Context(), "here", turn.ID, 4, []string{"spawned", "tool_result"})
	if err != nil || len(rows) != 2 || rows[0].Text != "" || rows[1].Text != "observed" || rows[1].ToolReceiptScope != "scope" || rows[1].WorkerGeneration != 4 {
		t.Fatalf("review rows=%+v err=%v", rows, err)
	}
	if ok, err := s.ReviewTurnWithinDreamLimit(t.Context(), "here", turn.ID, 4); err != nil || !ok {
		t.Fatalf("a short source turn exceeded its verification limit: %t %v", ok, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.LatestReviewTurn(ctx, "here"); err == nil {
		t.Fatal("cancelled latest-turn read succeeded")
	}
	if _, err := s.ListReviewSourceEvents(ctx, "here", turn.ID, 4, []string{"spawned"}); err == nil {
		t.Fatal("cancelled source read succeeded")
	}
	if _, err := s.ReviewTurnWithinDreamLimit(ctx, "here", turn.ID, 4); err == nil {
		t.Fatal("cancelled verification count succeeded")
	}
}

func TestWorkerBriefingReadsNullableLegacyCallAndItsReceipt(t *testing.T) {
	s := open(t)
	withThreads(t, s, "here")
	for _, event := range []Event{
		{ThreadID: "here", Kind: "tool_call", ToolCallID: "pending", Text: `wait_agents({"agent_ids":["reader"]})`},
		{ThreadID: "here", Kind: "tool_result", ToolCallID: "unrelated", Text: strings.Repeat("unneeded", 10000)},
		{ThreadID: "here", Kind: "tool_result", ToolCallID: "pending", Text: `{"agents":[{"agent_id":"reader","status":"done"}]}`},
		{ThreadID: "here", TurnID: "selected", Kind: "reasoning"},
		{ThreadID: "here", TurnID: "selected", Kind: "done"},
	} {
		if err := s.AppendEvent(&event); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.db.Exec("UPDATE events SET turn_id=NULL WHERE thread_id=? AND seq=1", "here").Error; err != nil {
		t.Fatal(err)
	}
	rows, err := s.ListWorkerBriefingEvents(t.Context(), "here", "manager", 4)
	if err != nil || len(rows) != 2 || rows[0].Seq != 1 || rows[1].Seq != 3 {
		t.Fatalf("legacy receipt and call were not paired: %+v err=%v", rows, err)
	}
	ends, err := s.WorkerBriefingTurnEnds(t.Context(), "here", 4, []string{"selected", "missing"})
	if err != nil || len(ends) != 1 || ends["selected"] != 4 {
		t.Fatalf("through included an unrelated boundary: %v err=%v", ends, err)
	}
	ends, err = s.WorkerBriefingTurnEnds(t.Context(), "here", 1, []string{""})
	if err != nil || len(ends) != 1 || ends[""] != 1 {
		t.Fatalf("legacy null turn lost its watermark: %v err=%v", ends, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.ListWorkerBriefingEvents(ctx, "here", "manager", 4); err == nil {
		t.Fatal("cancelled worker evidence read succeeded")
	}
	if _, err := s.WorkerBriefingTurnEnds(ctx, "here", 4, []string{"selected"}); err == nil {
		t.Fatal("cancelled turn ends read succeeded")
	}
}

func TestReviewTargetMustStillOwnTheConversationAndTurn(t *testing.T) {
	s := openTestStore(t)
	p := Project{Name: "P", MemoryEnabled: true}
	if err := s.CreateProject(&p); err != nil {
		t.Fatal(err)
	}
	th := Thread{ProjectID: p.ID}
	if err := s.CreateThread(&th); err != nil {
		t.Fatal(err)
	}
	turn := Turn{ThreadID: th.ID, Status: TurnDone}
	if err := s.CreateTurn(&turn); err != nil {
		t.Fatal(err)
	}
	check := func(threadID, turnID, projectID string, want bool) {
		t.Helper()
		got, err := s.TurnMemoryAccess(t.Context(), threadID, turnID, projectID)
		if err != nil || got.Write != want || (want && !got.Read) {
			t.Fatalf("target active=%v, want %v, err=%v", got, want, err)
		}
	}
	check(th.ID, turn.ID, p.ID, true)
	other := Project{Name: "Next", MemoryEnabled: true}
	if err := s.CreateProject(&other); err != nil {
		t.Fatal(err)
	}
	if err := s.SetThreadProject(th.ID, other.ID); err != nil {
		t.Fatal(err)
	}
	original := func(read bool) {
		t.Helper()
		if got, err := s.TurnMemoryAccess(t.Context(), th.ID, turn.ID, p.ID); err != nil || got != (MemoryAccess{Read: read}) {
			t.Fatalf("moved catalog access=%+v, want read=%v, err=%v", got, read, err)
		}
	}
	original(true)
	if err := s.UpdateProject(other.ID, map[string]any{"memory_enabled": false}); err != nil {
		t.Fatal(err)
	}
	original(false)
	if err := s.SetThreadProject(th.ID, p.ID); err != nil {
		t.Fatal(err)
	}
	check("other", turn.ID, p.ID, false)
	check(th.ID, "other", p.ID, false)
	check(th.ID, turn.ID, "", false)
	if err := s.UpdateProject(p.ID, map[string]any{"memory_enabled": false}); err != nil {
		t.Fatal(err)
	}
	check(th.ID, turn.ID, p.ID, false)
	original(false)
	if err := s.SetThreadProject(th.ID, ""); err != nil {
		t.Fatal(err)
	}
	check(th.ID, turn.ID, p.ID, false)
	check(th.ID, turn.ID, "", true)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if ok, err := s.TurnMemoryAccess(ctx, th.ID, turn.ID, ""); ok != (MemoryAccess{}) || err == nil {
		t.Fatalf("cancelled lookup authorized a review: %v %v", ok, err)
	}
	if err := s.DeleteThread(th.ID); err != nil {
		t.Fatal(err)
	}
	check(th.ID, turn.ID, "", false)
}
