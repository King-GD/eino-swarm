package remote

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestGatewayDelegationReceiptsKeepStructuredTextInPairedReplay(t *testing.T) {
	tool := store.Event{Kind: "builtin_tool", Text: `{"type":"aigateway.tool","request_id":"req","id":"lookup","parent_call_id":"agent","tool_name":"Lookup","status":"failed","error_code":"mcp_tool_timeout","error_message":"The tool request timed out after 30 seconds."}`}
	answerText := strings.Repeat("<", 825) + "账户"
	answer := store.Event{Kind: "builtin_tool"}
	raw, err := json.Marshal(map[string]any{
		"type": "aigateway.tool", "request_id": "req", "id": "agent", "agent": true,
		"tool_name": "Review", "status": "running", "schema": "agent_output.v2",
		"text": answerText, "event_index": 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	answer.Text = string(raw)
	if len(answer.Text) <= config.DefaultRemoteEventChars {
		t.Fatal("fixture would not reach the old raw JSON clip")
	}
	for _, row := range []store.Event{tool, answer} {
		if deferredHistoryWork(row, nil) {
			t.Errorf("delegated activity was hidden in the historical work fold: %s", row.Kind)
		}
		if view := historyEventView(row, config.RemoteConfig{}); view.Text != row.Text {
			t.Errorf("paired replay lost a structured receipt: valid=%t bytes=%d/%d", json.Valid([]byte(view.Text)), len(view.Text), len(row.Text))
		}
		frame, ok := encodeEventPush("path", "session", "thread", row, config.RemoteConfig{})
		var push Response
		if !ok || json.Unmarshal(frame, &push) != nil || push.Event == nil || push.Event.Text != row.Text {
			t.Fatal("paired live push lost a structured receipt")
		}
	}
}
