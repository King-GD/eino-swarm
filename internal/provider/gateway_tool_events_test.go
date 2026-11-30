package provider

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
)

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
	content("b", "", "agent_output.v2", "**second result**\n", 2)
	content("a", "", "agent_output.v2", "first", 2)
	content("a", "", "agent_output.v2", "duplicate", 2)
	content("a", "b", "agent_output.v2", "forged parent", 3)
	content("a", "", "agent_output.v2", " result", 3)
	lifecycle("nested", "a", "Account lookup", "failed", false)
	lifecycle("a", "", "Review", "completed", false)
	lifecycle("b", "", "Review", "completed", false)
	content("a", "", "agent_output.v2", "late", 4)

	// These are the real durable receipt fields used by desktop replay and
	// paired phones, not a second copy of the provider wire envelope.
	type receipt struct {
		ID     string `json:"id"`
		Parent string `json:"parent_call_id"`
		Status string `json:"status"`
		Agent  bool   `json:"agent"`
		Schema string `json:"schema"`
		Index  int    `json:"event_index"`
		Text   string `json:"text"`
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
		{ID: "b", Agent: true, Status: "running", Schema: "agent_output.v2", Index: 2, Text: "**second result**\n"},
		{ID: "a", Agent: true, Status: "running", Schema: "agent_output.v2", Index: 2, Text: "first"},
		{ID: "a", Agent: true, Status: "running", Schema: "agent_output.v2", Index: 3, Text: " result"},
		{ID: "nested", Parent: "a", Status: "failed"},
		{ID: "a", Agent: true, Status: "completed"},
		{ID: "b", Agent: true, Status: "completed"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("child events crossed channels or owners:\ngot  %+v\nwant %+v", got, want)
	}
}
