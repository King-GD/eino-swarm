package provider

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestGatewayToolResultPersistsOnCompletedReceiptOnly(t *testing.T) {
	const request = "request"
	var observed []GatewayToolLifecycle
	ctx := context.WithValue(context.Background(), gatewayToolObserverKey{}, func(event GatewayToolLifecycle) {
		observed = append(observed, event)
	})
	stream := newGatewayToolStream(ctx, request)
	emit := func(fields map[string]any) {
		t.Helper()
		for key, value := range map[string]any{"type": "aigateway.tool", "version": "2", "request_id": request} {
			if _, present := fields[key]; !present {
				fields[key] = value
			}
		}
		body, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		stream.accept(string(body))
	}
	emit(map[string]any{"kind": "lifecycle", "call_id": "lookup", "tool_name": "inventory_lookup", "status": "started"})
	emit(map[string]any{"kind": "data", "call_id": "lookup", "tool_name": "inventory_lookup", "status": "running",
		"schema": "tool_arguments.v2", "default_display": true, "message": "Look up Example Org",
		"data": map[string]string{"organization": "Example Org"}})
	emit(map[string]any{"kind": "data", "call_id": "lookup", "tool_name": "inventory_lookup", "status": "running",
		"schema": "tool_result.v2", "data": map[string]string{"text": "Example Org maintains example-service."}})
	emit(map[string]any{"kind": "lifecycle", "call_id": "lookup", "tool_name": "inventory_lookup", "status": "completed"})
	emit(map[string]any{"kind": "lifecycle", "call_id": "bare", "tool_name": "inventory_lookup", "status": "started"})
	emit(map[string]any{"kind": "lifecycle", "call_id": "bare", "tool_name": "inventory_lookup", "status": "completed"})

	if len(observed) != 5 {
		t.Fatalf("tool_result.v2 must stay off the live projection until completion: %+v", observed)
	}
	if observed[0].Status != "started" || observed[1].Status != "running" || observed[1].Arguments == "" ||
		observed[2].Status != "completed" || observed[2].Result != "Example Org maintains example-service." ||
		observed[2].Arguments == "" {
		t.Fatalf("completed receipt lost the citable body: %+v", observed)
	}
	if observed[2].Schema != "" || observed[2].Text != "" || observed[3].Result != "" || observed[4].Result != "" {
		t.Fatalf("status-only completion invented a result body: %+v", observed)
	}
}

func TestGatewayToolReceiptKeepsProviderReasoningOffTheWire(t *testing.T) {
	const request = "request"
	var observed []GatewayToolLifecycle
	ctx := context.WithValue(context.Background(), gatewayToolObserverKey{}, func(event GatewayToolLifecycle) {
		observed = append(observed, event)
	})
	stream := newGatewayToolStream(ctx, request)
	stream.noteReasoning("Need the lookup.")
	body, err := json.Marshal(map[string]any{
		"type": "aigateway.tool", "version": "2", "request_id": request,
		"kind": "lifecycle", "call_id": "lookup", "tool_name": "inventory_lookup", "status": "started",
	})
	if err != nil {
		t.Fatal(err)
	}
	stream.accept(string(body))
	if len(observed) != 1 || observed[0].ReasoningSoFar != "Need the lookup." {
		t.Fatalf("hosted-tool observer lost the thinking snapshot: %+v", observed)
	}
	wire, err := json.Marshal(observed[0])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(wire), "Need the lookup.") || strings.Contains(string(wire), "ReasoningSoFar") {
		t.Fatalf("thinking snapshot leaked into the public receipt: %s", wire)
	}
}

func TestGatewayDelegationPreservesIndependentChannelsAndParents(t *testing.T) {
	const request = "request"
	var observed []GatewayToolLifecycle
	ctx := context.WithValue(context.Background(), gatewayToolObserverKey{}, func(event GatewayToolLifecycle) {
		observed = append(observed, event)
	})
	stream := newGatewayToolStream(ctx, request)
	emit := func(fields map[string]any) {
		t.Helper()
		for key, value := range map[string]any{"type": "aigateway.tool", "version": "2", "request_id": request} {
			if _, present := fields[key]; !present {
				fields[key] = value
			}
		}
		body, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		stream.accept(string(body))
	}
	lifecycle := func(id, parent, name, status string, agent bool) {
		emit(map[string]any{"kind": "lifecycle", "call_id": id, "parent_call_id": parent, "tool_name": name, "status": status, "agent": agent})
	}
	content := func(id, parent, schema, text string, index int) {
		emit(map[string]any{"kind": "data", "call_id": id, "parent_call_id": parent, "tool_name": "Review", "status": "running", "schema": schema, "event_index": index, "data": map[string]string{"text": text}})
	}
	lifecycle("a", "", "Review", "started", true)
	lifecycle("b", "", "Review", "started", true)
	content("a", "", "agent_reasoning.v2", "first", 1)
	content("b", "", "agent_reasoning.v2", "second", 1)
	lifecycle("nested", "a", "Account lookup", "started", false)
	lifecycle("invalid", "b", "Account lookup", "started", false)
	lifecycle("malformed", "b", "Account lookup", "started", false)
	content("b", "", "agent_output.v2", "**second result**\n", 2)
	content("a", "", "agent_output.v2", "first", 2)
	content("a", "", "agent_output.v2", "duplicate", 2)
	content("a", "b", "agent_output.v2", "forged parent", 3)
	content("a", "", "agent_output.v2", " result", 3)
	emit(map[string]any{"kind": "lifecycle", "call_id": "nested", "parent_call_id": "b", "tool_name": "Account lookup", "status": "failed", "error_code": "mcp_tool_timeout", "message": "Wrong parent"})
	emit(map[string]any{"kind": "lifecycle", "call_id": "nested", "parent_call_id": "a", "tool_name": "Account lookup", "status": "failed", "error_code": "mcp_tool_timeout", "message": "The tool request timed out after 30 seconds."})
	emit(map[string]any{"kind": "lifecycle", "call_id": "invalid", "parent_call_id": "b", "tool_name": "Account lookup", "status": "failed", "error_code": "mcp_tool_error", "message": "Unsafe\u202e diagnostic"})
	emit(map[string]any{"kind": "lifecycle", "call_id": "malformed", "parent_call_id": "b", "tool_name": "Account lookup", "status": "failed", "error_code": []string{"mcp_tool_error"}, "message": map[string]string{"text": "Unapproved detail"}})
	lifecycle("a", "", "Review", "completed", false)
	emit(map[string]any{"kind": "lifecycle", "call_id": "b", "tool_name": "Review", "status": "completed", "error_code": "mcp_tool_error", "message": "No error on successful completion"})
	content("a", "", "agent_output.v2", "late", 4)

	// These are the real durable receipt fields used by desktop replay and
	// paired phones, not a second copy of the provider wire envelope.
	type receipt struct {
		ID           string `json:"id"`
		Parent       string `json:"parent_call_id"`
		Status       string `json:"status"`
		Agent        bool   `json:"agent"`
		Schema       string `json:"schema"`
		Index        int    `json:"event_index"`
		Text         string `json:"text"`
		ErrorCode    string `json:"error_code"`
		ErrorMessage string `json:"error_message"`
	}
	var got []receipt
	body, err := json.Marshal(observed)
	if err != nil || json.Unmarshal(body, &got) != nil {
		t.Fatalf("invalid receipts: %s, %v", body, err)
	}
	want := []receipt{
		{ID: "a", Agent: true, Status: "started"},
		{ID: "b", Agent: true, Status: "started"},
		{ID: "a", Agent: true, Status: "running", Schema: "agent_reasoning.v2", Index: 1, Text: "first"},
		{ID: "b", Agent: true, Status: "running", Schema: "agent_reasoning.v2", Index: 1, Text: "second"},
		{ID: "nested", Parent: "a", Status: "started"},
		{ID: "invalid", Parent: "b", Status: "started"},
		{ID: "malformed", Parent: "b", Status: "started"},
		{ID: "b", Agent: true, Status: "running", Schema: "agent_output.v2", Index: 2, Text: "**second result**\n"},
		{ID: "a", Agent: true, Status: "running", Schema: "agent_output.v2", Index: 2, Text: "first"},
		{ID: "a", Agent: true, Status: "running", Schema: "agent_output.v2", Index: 3, Text: " result"},
		{ID: "nested", Parent: "a", Status: "failed", ErrorCode: "mcp_tool_timeout", ErrorMessage: "The tool request timed out after 30 seconds."},
		{ID: "invalid", Parent: "b", Status: "failed", ErrorCode: "mcp_tool_error"},
		{ID: "malformed", Parent: "b", Status: "failed"},
		{ID: "a", Agent: true, Status: "completed"},
		{ID: "b", Agent: true, Status: "completed"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("child events crossed channels or owners:\ngot  %+v\nwant %+v", got, want)
	}
}

func TestGatewayToolResultFrameAllowsPayloadUpToResultLimit(t *testing.T) {
	const request = "request"
	var observed []GatewayToolLifecycle
	ctx := context.WithValue(context.Background(), gatewayToolObserverKey{}, func(event GatewayToolLifecycle) {
		observed = append(observed, event)
	})
	stream := newGatewayToolStream(ctx, request)
	emit := func(fields map[string]any) {
		t.Helper()
		for key, value := range map[string]any{"type": "aigateway.tool", "version": "2", "request_id": request} {
			if _, present := fields[key]; !present {
				fields[key] = value
			}
		}
		body, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		stream.accept(string(body))
	}
	text := strings.Repeat("a", 20<<10)
	emit(map[string]any{"kind": "lifecycle", "call_id": "lookup", "tool_name": "inventory_lookup", "status": "started"})
	emit(map[string]any{"kind": "data", "call_id": "lookup", "tool_name": "inventory_lookup", "status": "running",
		"schema": "tool_result.v2", "data": map[string]string{"text": text}})
	emit(map[string]any{"kind": "lifecycle", "call_id": "lookup", "tool_name": "inventory_lookup", "status": "completed"})
	// Oversized non-result frames must still be refused.
	emit(map[string]any{"kind": "lifecycle", "call_id": "huge", "tool_name": "inventory_lookup", "status": "started",
		"description": strings.Repeat("d", 20<<10)})

	if len(observed) != 2 || observed[0].Status != "started" || observed[1].Status != "completed" || observed[1].Result != text {
		t.Fatalf("20KiB tool_result.v2 must reach the completed receipt: %+v", observed)
	}
	if len(stream.active) != 1 || stream.active["lookup"].ToolName != "" {
		t.Fatalf("oversized lifecycle must not invent another call: %+v", stream.active)
	}
}
