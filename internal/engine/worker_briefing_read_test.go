package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/schema"
	"gorm.io/gorm"
)

func TestWorkerBriefingReadsOnlyEffectiveCheckpointAndRelevantReceipts(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	large := strings.Repeat("archived worker prompt ", 1<<17)
	encode := func(worker swarm.WorkerCheckpoint) string {
		body, marshalErr := json.Marshal(restartCheckpoint{Version: 1, Workers: []swarm.WorkerCheckpoint{worker}})
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		return string(body)
	}
	events := []store.Event{
		{TurnID: "old", Kind: KindRestartCheckpoint, Text: encode(swarm.WorkerCheckpoint{ID: "superseded", History: []*schema.Message{schema.UserMessage(large)}})},
		{TurnID: "old", Kind: "spawned", AgentID: "reader", Text: large},
		{TurnID: "current", Kind: "tool_call", ToolCallID: "wait", Text: `wait_agents({"agent_ids":["reader"]})`},
		{TurnID: "current", Kind: KindRestartCheckpoint, Text: encode(swarm.WorkerCheckpoint{ID: "reader", Generation: 7, Finished: true})},
		// The reduced briefing fields are valid, but the full snapshot is corrupt.
		{TurnID: "current", Kind: KindRestartCheckpoint, Text: `{"version":1,"workers":[{"id":"invalid","history":42}]}`},
		{TurnID: "current", Kind: "tool_result", ToolCallID: "wait", Text: `{"agents":[{"agent_id":"reader","generation":7,"status":"done"}]}`},
		{TurnID: "current", Kind: "spawned", AgentID: "reader", WorkerGeneration: 8},
		{TurnID: "current", Kind: "tool_call", ToolCallID: "reused", Text: `close_agent({"agent_id":"reader"})`},
		{TurnID: "current", Kind: "tool_call", ToolCallID: "reused", Text: `unrelated({})`},
		{TurnID: "current", Kind: "tool_result", ToolCallID: "reused", Text: `{"agent_id":"reader","generation":8,"cancelled":true}`},
		{TurnID: "current", Kind: "tool_call", AgentID: "\u2003manager\t", ToolCallID: "reject", Text: ` resume_agent  ({}) `},
		{TurnID: "current", Kind: "tool_result", AgentID: "manager", ToolCallID: "reject", Text: `{"error":"refused","rejected_calls":2}`},
		{TurnID: "current", Kind: "tool_result", ToolCallID: "irrelevant", Text: large},
		{TurnID: "unselected", Kind: "reasoning", Text: large},
		{TurnID: "later", Kind: KindRestartCheckpoint, Text: encode(swarm.WorkerCheckpoint{ID: "later", Finished: true})},
	}
	for i := range events {
		events[i].ThreadID = th.ID
		if err := e.store.AppendEvent(&events[i]); err != nil {
			t.Fatal(err)
		}
	}
	turns := []string{"discarded", "unselected", "absent", "old", "current"}
	for _, cut := range []int{4, 6, 14, 15} {
		through := events[cut-1].Seq
		got, err := e.workerLifecycleFactsAt(t.Context(), e.store, th.ID, through, turns)
		if err != nil {
			t.Fatal(err)
		}
		if want := workerLifecycleFacts(events[:cut], turns); got != want {
			t.Fatalf("at seq %d\nprojected: %s\nfull: %s", through, got, want)
		}
	}
	rows, err := e.store.ListWorkerBriefingEvents(t.Context(), th.ID, swarm.DefaultManagerID, events[len(events)-1].Seq)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.Kind == KindRestartCheckpoint || row.ToolCallID == "irrelevant" || strings.Contains(row.Text, "archived worker prompt") {
			t.Fatalf("worker projection acquired an unrelated body at seq %d (%s)", row.Seq, row.Kind)
		}
	}
}

func TestWorkerBriefingNeverRendersPartialLifecycleAfterAStorageFailure(t *testing.T) {
	for _, stage := range []string{"receipts", "checkpoint"} {
		t.Run(stage, func(t *testing.T) {
			e := newTestEngine(t)
			th, err := e.CreateThread("", "", "")
			if err != nil {
				t.Fatal(err)
			}
			if err := e.store.AppendEvent(&store.Event{ThreadID: th.ID, TurnID: "turn", Kind: KindRestartCheckpoint, Text: `{"version":1}`}); err != nil {
				t.Fatal(err)
			}
			failure := errors.New("worker history query failed")
			if err := e.store.DB().Callback().Row().Before("gorm:row").Register("test:worker-briefing-read", func(tx *gorm.DB) {
				if stage == "receipts" && strings.Contains(tx.Statement.SQL.String(), "WITH relevant_calls AS MATERIALIZED") ||
					stage == "checkpoint" && strings.Contains(fmt.Sprint(tx.Statement.Clauses["WHERE"].Expression), "kind = ? AND seq <= ?") {
					_ = tx.AddError(failure)
				}
			}); err != nil {
				t.Fatal(err)
			}
			facts, err := e.workerLifecycleFactsAt(t.Context(), e.store, th.ID, 1, []string{"turn"})
			if !errors.Is(err, failure) || facts != "" {
				t.Fatalf("%s failure produced evidence %q or lost its error: %v", stage, facts, err)
			}
		})
	}
}

func TestReviewReadKeepsEvidenceAndCountsOmittedEventsForMemoryVerification(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	old := &store.Turn{ThreadID: th.ID, Status: store.TurnDone}
	turn := &store.Turn{ThreadID: th.ID, Status: store.TurnDone}
	for _, row := range []*store.Turn{old, turn} {
		if err := e.store.CreateTurn(row); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.store.AppendEvent(&store.Event{ThreadID: th.ID, TurnID: old.ID, Kind: KindUser, Text: "Another turn's private evidence"}); err != nil {
		t.Fatal(err)
	}
	const quote = "Keep the criterion in the report."
	user := store.Event{ThreadID: th.ID, TurnID: turn.ID, Kind: KindUser, Text: quote}
	if err := e.store.AppendEvent(&user); err != nil {
		t.Fatal(err)
	}
	for i := range store.DreamToolEventLimit {
		if err := e.store.AppendEvent(&store.Event{ThreadID: th.ID, TurnID: turn.ID, Kind: "reasoning", Text: "unreviewable trace"}); err != nil {
			t.Fatalf("trace row %d: %v", i, err)
		}
	}
	history, err := e.readReviewHistory(th.ID, turn, "", true)
	if err != nil {
		t.Fatal(err)
	}
	if history.withinDreamLimit || len(history.events) != 1 || history.events[0].Seq != user.Seq {
		t.Fatalf("review lost source identity or let an over-limit turn into verification: %+v", history)
	}
	if visible := reviewEvidenceSources(history.events, history.input.Events)[user.Seq]; visible.Text != quote {
		t.Fatalf("human source is not citable: %+v", visible)
	}
	if strings.Contains(history.input.Transcript, "unreviewable trace") || strings.Contains(history.input.Transcript, "Another turn's private evidence") {
		t.Fatal("unreviewed bodies leaked into model input")
	}
}

func TestClipHandlesMultibyteAndInvalidInputAtTheLimit(t *testing.T) {
	for _, tc := range []struct {
		text string
		max  int
		want string
	}{
		{"你好🙂", 3, "你好🙂"},
		{"你好🙂", 2, "你好 …"},
		{"a \xff末", 3, "a � …"},
		{"x\xff", 2, "x\xff"},
		{" x", 1, " …"},
		{"x", 0, " …"},
	} {
		if got := clip(tc.text, tc.max); got != tc.want {
			t.Errorf("clip(%q, %d) = %q, want %q", tc.text, tc.max, got, tc.want)
		}
	}
}
