package store

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSessionMemoryBuiltinBodyRetainsHostedResults(t *testing.T) {
	const (
		stats = "total_records=5564 unique_ips=2677"
		tool  = "inventory_lookup"
	)
	cases := []struct {
		name    string
		body    string
		wantOK  bool
		wantSub string
		wantKey string
	}{
		{
			name:    "completed gateway result",
			body:    `{"type":"aigateway.tool","request_id":"req","id":"lookup","tool_name":"inventory_lookup","status":"completed","result":"total_records=5564 unique_ips=2677"}`,
			wantOK:  true,
			wantSub: stats,
		},
		{
			name:   "status-only completion",
			body:   `{"type":"aigateway.tool","request_id":"req","id":"status","tool_name":"inventory_lookup","status":"completed"}`,
			wantOK: false,
		},
		{
			name:    "agent analysis output",
			body:    `{"type":"aigateway.tool","request_id":"req","id":"agent","agent":true,"tool_name":"Review","status":"running","schema":"agent_output.v2","event_index":2,"text":"total_records=5564 unique_ips=2677"}`,
			wantOK:  true,
			wantSub: stats,
			wantKey: "aigateway\x00req\x00agent\x00output",
		},
		{
			name:   "agent reasoning stays out",
			body:   `{"type":"aigateway.tool","request_id":"req","id":"agent","agent":true,"tool_name":"Review","status":"running","schema":"agent_reasoning.v2","event_index":1,"text":"thinking about totals"}`,
			wantOK: false,
		},
		{
			name:   "agent completed without a result body",
			body:   `{"type":"aigateway.tool","request_id":"req","id":"agent","agent":true,"tool_name":"Review","status":"completed","result":"Delegation prose is not a tool receipt."}`,
			wantOK: false,
		},
		{
			name:   "started lifecycle",
			body:   `{"type":"aigateway.tool","request_id":"req","id":"lookup","tool_name":"inventory_lookup","status":"started"}`,
			wantOK: false,
		},
		{
			name:    "agent output without a tool name",
			body:    `{"type":"aigateway.tool","request_id":"req","id":"agent","agent":true,"status":"running","schema":"agent_output.v2","event_index":1,"text":"total_records=5564 unique_ips=2677"}`,
			wantOK:  true,
			wantSub: stats,
			wantKey: "aigateway\x00req\x00agent\x00output",
		},
		{
			name:    "agent output fragment keeps join spaces",
			body:    `{"type":"aigateway.tool","request_id":"req","id":"agent","agent":true,"tool_name":"Review","status":"running","schema":"agent_output.v2","event_index":3,"text":" result"}`,
			wantOK:  true,
			wantSub: " result",
			wantKey: "aigateway\x00req\x00agent\x00output",
		},
		{
			name:   "empty agent output text",
			body:   `{"type":"aigateway.tool","request_id":"req","id":"agent","agent":true,"tool_name":"Review","status":"running","schema":"agent_output.v2","event_index":1,"text":""}`,
			wantOK: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotTool, gotBody, key, ok := SessionMemoryBuiltinBody(Event{Kind: "builtin_tool", Text: tc.body, Seq: 1, TurnID: "turn"})
			if ok != tc.wantOK {
				t.Fatalf("ok=%v want %v body=%q", ok, tc.wantOK, gotBody)
			}
			if !tc.wantOK {
				return
			}
			if !strings.Contains(gotBody, tc.wantSub) {
				t.Fatalf("body=%q missing %q", gotBody, tc.wantSub)
			}
			if gotTool == "" {
				t.Fatal("tool name must be present for briefing projection")
			}
			if tc.name == "agent output without a tool name" && gotTool != "agent" {
				t.Fatalf("anonymous agent output tool=%q", gotTool)
			}
			if tc.wantKey != "" && key != tc.wantKey {
				t.Fatalf("dedupe key=%q want %q", key, tc.wantKey)
			}
			if strings.Contains(gotTool, "5564") {
				t.Fatalf("tool name must not swallow the result body: %q", gotTool)
			}
		})
	}
	if _, _, _, ok := SessionMemoryBuiltinBody(Event{Kind: "tool_result", Text: `{"ok":true}`}); ok {
		t.Fatal("local tool results are not builtin briefing bodies")
	}
	if _, _, _, ok := SessionMemoryBuiltinBody(Event{Kind: "builtin_tool", WorkRecordPayload: true, Text: `{"type":"aigateway.tool","request_id":"req","id":"lookup","tool_name":"inventory_lookup","status":"completed","result":"x"}`}); ok {
		t.Fatal("work-record payloads stay out of the conversation briefing")
	}
	if _, _, _, ok := SessionMemoryBuiltinBody(Event{Kind: "builtin_tool", Err: "failed", Text: `{"type":"aigateway.tool","request_id":"req","id":"lookup","tool_name":"inventory_lookup","status":"completed","result":"x"}`}); ok {
		t.Fatal("errored builtin receipts stay out of the briefing")
	}
	if _, _, _, ok := SessionMemoryBuiltinBody(Event{Kind: "builtin_tool", Text: ""}); ok {
		t.Fatal("empty builtin text is not briefing evidence")
	}
	if _, _, _, ok := SessionMemoryBuiltinBody(Event{Kind: "builtin_tool", Text: strings.Repeat("x", 64<<10+1)}); ok {
		t.Fatal("oversized builtin text is not briefing evidence")
	}

	details, err := json.Marshal(map[string]any{
		"id": "mcp_1", "type": "mcp_call", "name": tool, "status": "completed", "output": stats,
	})
	if err != nil {
		t.Fatal(err)
	}
	mcp, err := json.Marshal(map[string]any{
		"id": "mcp_1", "type": "mcp_call", "status": "completed", "details": json.RawMessage(details),
	})
	if err != nil {
		t.Fatal(err)
	}
	gotTool, gotBody, _, ok := SessionMemoryBuiltinBody(Event{Kind: "builtin_tool", Text: string(mcp), Seq: 2, TurnID: "turn"})
	if !ok || gotTool != tool || !strings.Contains(gotBody, stats) {
		t.Fatalf("mcp output tool=%q body=%q ok=%v", gotTool, gotBody, ok)
	}
}

func TestScanSessionMemoryEventsIncludesBuiltinTool(t *testing.T) {
	s := open(t)
	thread := &Thread{}
	if err := s.CreateThread(thread); err != nil {
		t.Fatal(err)
	}
	turn := &Turn{ThreadID: thread.ID, UserText: "analyze"}
	if err := s.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	const stats = "total_records=5564 unique_ips=2677"
	for _, body := range []string{
		`{"type":"aigateway.tool","request_id":"req","id":"lookup","tool_name":"inventory_lookup","status":"started"}`,
		`{"type":"aigateway.tool","request_id":"req","id":"lookup","tool_name":"inventory_lookup","status":"completed","result":"` + stats + `"}`,
	} {
		if err := s.AppendEvent(&Event{ThreadID: thread.ID, TurnID: turn.ID, Kind: "builtin_tool", Text: body}); err != nil {
			t.Fatal(err)
		}
	}
	var kinds []string
	if err := s.ScanSessionMemoryEvents(thread.ID, 0, 10, func(event Event) {
		kinds = append(kinds, event.Kind)
	}); err != nil {
		t.Fatal(err)
	}
	if len(kinds) != 2 || kinds[0] != "builtin_tool" || kinds[1] != "builtin_tool" {
		t.Fatalf("briefing scan must visit builtin_tool rows, got %v", kinds)
	}
}
