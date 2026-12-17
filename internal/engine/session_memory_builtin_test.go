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
	const stats = "total_records=5564 unique_ips=2677"
	cases := []struct {
		name string
		ev   store.Event
		ok   bool
		sub  string
	}{
		{
			name: "completed result",
			ev:   store.Event{Kind: KindBuiltinTool, Seq: 1, TurnID: "t", Text: `{"type":"aigateway.tool","request_id":"req","id":"lookup","tool_name":"inventory_lookup","status":"completed","result":"total_records=5564 unique_ips=2677"}`},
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
			ev:   store.Event{Kind: KindBuiltinTool, Seq: 3, TurnID: "t", Text: `{"type":"aigateway.tool","request_id":"req","id":"agent","agent":true,"tool_name":"Review","status":"running","schema":"agent_output.v2","event_index":2,"text":"total_records=5564 unique_ips=2677"}`},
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
	events := []store.Event{
		{Seq: 1, Kind: KindBuiltinTool, TurnID: "t", Text: `{"type":"aigateway.tool","request_id":"req","id":"agent","agent":true,"tool_name":"Review","status":"running","schema":"agent_output.v2","event_index":1,"text":"total_records="}`},
		{Seq: 2, Kind: KindBuiltinTool, TurnID: "t", Text: `{"type":"aigateway.tool","request_id":"req","id":"agent","agent":true,"tool_name":"Review","status":"running","schema":"agent_output.v2","event_index":2,"text":"5564 unique_ips="}`},
		{Seq: 3, Kind: KindBuiltinTool, TurnID: "t", Text: `{"type":"aigateway.tool","request_id":"req","id":"agent","agent":true,"tool_name":"Review","status":"running","schema":"agent_output.v2","event_index":3,"text":"2677"}`},
		{Seq: 4, Kind: KindBuiltinTool, TurnID: "t", Text: `{"type":"aigateway.tool","request_id":"req","id":"status","tool_name":"inventory_lookup","status":"completed"}`},
	}
	body := sessionMemoryInput("", events)
	if !strings.Contains(body, "total_records=5564 unique_ips=2677") {
		t.Fatalf("briefing input must assemble incremental agent_output fragments:\n%s", body)
	}
	if strings.Count(body, "total_records=") != 1 {
		t.Fatalf("assembled agent output must appear once:\n%s", body)
	}
	if strings.Contains(body, `"status":"completed"`) {
		t.Fatalf("status-only completion must stay out of the briefing:\n%s", body)
	}
}

func TestSessionMemoryInputRejectsUnsettledAssembledAgentOutput(t *testing.T) {
	body := sessionMemoryInput("", []store.Event{{
		Seq: 1, Kind: KindBuiltinTool, TurnID: "t",
		Text: `{"type":"aigateway.tool","request_id":"req","id":"agent","agent":true,"tool_name":"Review","status":"running","schema":"agent_output.v2","event_index":1,"text":"{\"status\":\"incomplete\"}"}`,
	}})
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
		return schema.AssistantMessage("Verified inventory: total_records=5564 unique_ips=2677 under the hosted lookup definition.", nil), nil
	}

	e := newTestEngine(t)
	th, err := e.CreateThread("", "", "")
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
		Text: `{"type":"aigateway.tool","request_id":"req","id":"lookup","tool_name":"inventory_lookup","status":"completed","result":"total_records=5564 unique_ips=2677"}`})
	e.record(store.Event{ThreadID: th.ID, TurnID: turn.ID, AgentID: swarm.DefaultManagerID, Kind: KindBuiltinTool,
		Text: `{"type":"aigateway.tool","request_id":"req","id":"agent","agent":true,"tool_name":"Review","status":"running","schema":"agent_output.v2","event_index":2,"text":"Fingerprint A has total_records=5564 unique_ips=2677"}`})
	e.record(store.Event{ThreadID: th.ID, TurnID: turn.ID, AgentID: swarm.DefaultManagerID, Kind: swarm.NotifyAgentMessage.String(),
		Text: "I will keep those hosted figures for later."})

	if err := e.syncSessionMemory(context.Background(), th.ID, turn.ID, true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(summarizerInput, "5564") || !strings.Contains(summarizerInput, "2677") {
		t.Fatalf("session-memory model input omitted gateway figures:\n%s", summarizerInput)
	}
	got, err := e.Store().GetThread(th.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got.SessionMemory, "5564") || !strings.Contains(got.SessionMemory, "2677") {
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
	if !strings.Contains(summary, "5564") || !strings.Contains(summary, "2677") {
		t.Fatalf("compacted briefing lost gateway figures: %q", summary)
	}
}
