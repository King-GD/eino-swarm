package engine

import (
	"context"
	"strings"
	"testing"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

func TestReviewEventLineProjectsCitableBuiltinTools(t *testing.T) {
	const stats = "crates=3812 lots=928"
	cases := []struct {
		name string
		ev   store.Event
		ok   bool
		sub  string
	}{
		{
			name: "completed result",
			ev:   store.Event{Kind: KindBuiltinTool, Seq: 1, TurnID: "t", Text: `{"type":"aigateway.tool","request_id":"req","id":"lookup","tool_name":"inventory_lookup","status":"completed","result":"crates=3812 lots=928"}`},
			ok:   true,
			sub:  stats,
		},
		{
			name: "status-only",
			ev:   store.Event{Kind: KindBuiltinTool, Seq: 2, TurnID: "t", Text: `{"type":"aigateway.tool","request_id":"req","id":"status","tool_name":"inventory_lookup","status":"completed"}`},
			ok:   false,
		},
		{
			name: "agent output",
			ev:   store.Event{Kind: KindBuiltinTool, Seq: 3, TurnID: "t", Text: `{"type":"aigateway.tool","request_id":"req","id":"agent","agent":true,"tool_name":"Review","status":"running","schema":"agent_output.v2","event_index":2,"text":"crates=3812 lots=928"}`},
			ok:   true,
			sub:  stats,
		},
		{
			name: "agent reasoning",
			ev:   store.Event{Kind: KindBuiltinTool, Seq: 4, TurnID: "t", Text: `{"type":"aigateway.tool","request_id":"req","id":"agent","agent":true,"tool_name":"Review","status":"running","schema":"agent_reasoning.v2","event_index":1,"text":"planning the query"}`},
			ok:   false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			role, text, ok := reviewEventLine(tc.ev)
			if ok != tc.ok {
				t.Fatalf("ok=%v want %v text=%q", ok, tc.ok, text)
			}
			if !tc.ok {
				return
			}
			if role != "tool" || !strings.Contains(text, tc.sub) {
				t.Fatalf("role=%q text=%q", role, text)
			}
		})
	}
}

func TestSessionMemoryInputAssemblesAgentOutputFragments(t *testing.T) {
	// The provider emits a start and completion around the public stream.
	// Before completion, a final digit could still be in flight.
	events := []store.Event{
		hostedReceipt("agent", "started", "", 0),
		hostedReceipt("agent", "running", "crates=", 1),
		hostedReceipt("agent", "running", "3812 lots=", 2),
		hostedReceipt("agent", "running", "928", 3),
		{Kind: KindBuiltinTool, TurnID: "turn", Text: `{"type":"aigateway.tool","request_id":"req","id":"status","tool_name":"inventory_lookup","status":"completed"}`},
		hostedReceipt("agent", "completed", "", 0),
	}
	for i := range events {
		events[i].Seq = int64(i + 1)
	}
	if before := sessionMemoryInput("", events[:len(events)-1]); strings.Contains(before, "crates=") {
		t.Fatalf("published an unfinished number: %q", before)
	}
	body := sessionMemoryInput("", events)
	if !strings.Contains(body, "crates=3812 lots=928") {
		t.Fatalf("briefing input must assemble incremental agent_output fragments:\n%s", body)
	}
	if strings.Count(body, "crates=") != 1 {
		t.Fatalf("assembled agent output must appear once:\n%s", body)
	}
	if strings.Contains(body, `"status":"completed"`) {
		t.Fatalf("status-only completion must stay out of the briefing:\n%s", body)
	}
}

func TestSessionMemoryInputRejectsUnsettledAssembledAgentOutput(t *testing.T) {
	body := sessionMemoryInput("", []store.Event{
		hostedReceipt("agent", "started", "", 0),
		hostedReceipt("agent", "running", `{"status":"incomplete"}`, 1),
		hostedReceipt("agent", "completed", "", 0),
	})
	if strings.Contains(body, "incomplete") {
		t.Fatalf("an unsettled assembled agent answer must stay out:\n%s", body)
	}
}

func TestSyncSessionMemoryRetainsGatewayBuiltinBodies(t *testing.T) {
	previous := compactGenerate
	t.Cleanup(func() { compactGenerate = previous })
	var summarizerInput string
	compactGenerate = func(_ context.Context, _ model.BaseChatModel, messages []*schema.Message) (*schema.Message, error) {
		summarizerInput = messages[len(messages)-1].Content
		return schema.AssistantMessage("Verified inventory: crates=3812 lots=928 under the hosted lookup definition.", nil), nil
	}

	e := newTestEngine(t)
	th, err := e.CreateThread("Inventory", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := &store.Turn{ThreadID: th.ID, UserText: "summarize the hosted counts"}
	if err := e.Store().CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	e.record(store.Event{ThreadID: th.ID, TurnID: turn.ID, Kind: KindUser, Text: "summarize the hosted counts"})
	e.record(store.Event{ThreadID: th.ID, TurnID: turn.ID, AgentID: swarm.DefaultManagerID, Kind: KindBuiltinTool,
		Text: `{"type":"aigateway.tool","request_id":"req","id":"status","tool_name":"inventory_lookup","status":"completed"}`})
	e.record(store.Event{ThreadID: th.ID, TurnID: turn.ID, AgentID: swarm.DefaultManagerID, Kind: KindBuiltinTool,
		Text: `{"type":"aigateway.tool","request_id":"req","id":"lookup","tool_name":"inventory_lookup","status":"completed","result":"crates=3812 lots=928"}`})
	for _, ev := range []store.Event{
		hostedReceipt("agent", "started", "", 0),
		hostedReceipt("agent", "running", "Warehouse Q delivered 46 cases.", 2),
		hostedReceipt("agent", "completed", "", 0),
	} {
		ev.ThreadID, ev.TurnID, ev.AgentID = th.ID, turn.ID, swarm.DefaultManagerID
		e.record(ev)
	}
	e.record(store.Event{ThreadID: th.ID, TurnID: turn.ID, AgentID: swarm.DefaultManagerID, Kind: swarm.NotifyAgentMessage.String(),
		Text: "I will keep those hosted figures for later."})

	if err := e.syncSessionMemory(context.Background(), th.ID, turn.ID, true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(summarizerInput, "crates=3812 lots=928") || strings.Count(summarizerInput, "Warehouse Q delivered 46 cases.") != 1 {
		t.Fatalf("session-memory model input omitted gateway figures:\n%s", summarizerInput)
	}
	got, err := e.Store().GetThread(th.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got.SessionMemory, "crates=3812 lots=928") || strings.Count(got.SessionMemory, "Warehouse Q delivered 46 cases.") != 1 {
		t.Fatalf("accepted session_memory omitted gateway figures: %q", got.SessionMemory)
	}
	m := e.newAutoCompact(th.ID, turn.ID, got)
	m.keep = 1
	folded := m.foldWithBriefing(&adk.ChatModelAgentState{Messages: []*schema.Message{
		schema.SystemMessage("coordinate the task"),
		schema.UserMessage("earlier hosted analysis that must fold"),
		schema.AssistantMessage("working", nil),
		schema.UserMessage("continue"),
	}}, got.SessionMemory)
	if folded == nil {
		t.Fatal("auto-compact must fold the refreshed briefing")
	}
	summary := briefingFromMessages(folded.Messages)
	if !strings.Contains(summary, "crates=3812 lots=928") || strings.Count(summary, "Warehouse Q delivered 46 cases.") != 1 {
		t.Fatalf("compacted briefing lost gateway figures: %q", summary)
	}
}
