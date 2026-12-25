package engine

import (
	"encoding/json"

	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// KindBuiltinTool is a cloud execution receipt, distinct from a local tool call.
const KindBuiltinTool = "builtin_tool"

// IsGatewayDelegationReceipt identifies a bounded public delegation event
// whose owner, text or nested tool must survive compact transcript history.
func IsGatewayDelegationReceipt(row store.Event) bool {
	if row.Kind != KindBuiltinTool || len(row.Text) > 16<<10 {
		return false
	}
	var receipt struct {
		Type string `json:"type"`
		provider.GatewayToolLifecycle
	}
	return json.Unmarshal([]byte(row.Text), &receipt) == nil &&
		receipt.Type == "aigateway.tool" && receipt.RequestID != "" && receipt.CallID != "" &&
		(receipt.Agent || receipt.ParentCallID != "")
}

func (e *Engine) recordGatewayTool(threadID, turnID, agentID string, event provider.GatewayToolLifecycle) {
	body, err := json.Marshal(struct {
		provider.GatewayToolLifecycle
		Type string `json:"type"`
	}{event, "aigateway.tool"})
	if err != nil {
		e.log.Warn("could not encode a gateway tool receipt", "turn", turnID, "err", err)
		return
	}
	e.recordHostedTool(threadID, turnID, agentID, store.Event{
		ThreadID: threadID, TurnID: turnID, AgentID: agentID,
		Kind: KindBuiltinTool, Text: string(body),
	}, event.ReasoningSoFar, event.Status == "started")
}

func (e *Engine) recordBuiltinTools(call *store.LLMCall, events []provider.BuiltinToolEvent) {
	for _, event := range events {
		receipt := struct {
			provider.BuiltinToolEvent
			ProviderID string `json:"provider_id"`
			Model      string `json:"model"`
			LLMCallID  uint   `json:"llm_call_id"`
		}{event, call.ProviderID, call.Model, call.ID}
		body, err := json.Marshal(receipt)
		if err != nil {
			e.log.Warn("could not encode a cloud tool receipt", "turn", call.TurnID, "err", err)
			continue
		}
		e.record(store.Event{
			ThreadID: call.ThreadID, TurnID: call.TurnID, AgentID: call.AgentID,
			Kind: KindBuiltinTool, Text: string(body),
		})
	}
}
