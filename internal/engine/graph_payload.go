package engine

import (
	"encoding/json"

	"github.com/LubyRuffy/eino-swarm/internal/memory"
	"github.com/cloudwego/eino/schema"
)

// graphWriteCommitted identifies a fresh commit in the update_graph receipt.
// A replay returns success while leaving the graph revision unchanged.
func graphWriteCommitted(text string) bool {
	var head struct {
		OK       bool `json:"ok"`
		Replayed bool `json:"replayed"`
	}
	return json.Unmarshal([]byte(text), &head) == nil && head.OK && !head.Replayed
}

// Graph results and project topics restate existing records. Their receipts
// must stay out of compaction, review and the eligible graph sources, even
// after replay. Keep the original work tool names for older conversations.
func isWorkRecordTool(name string) bool {
	switch name {
	case ToolUpdateGraph, ToolReadGraph, memory.ToolProjectTopic, "read_work", "record_work":
		return true
	}
	return false
}

const workRecordPayloadKey = "zwai_work_record_payload"

func workRecordToolResult(message *schema.Message) bool {
	if message.Role != schema.Tool {
		return false
	}
	marked, _ := message.Extra[workRecordPayloadKey].(bool)
	return marked || isWorkRecordTool(message.ToolName)
}

// Reconstructed receipts keep the persisted payload boundary without needing
// to infer a tool name from its arbitrary result text.
func restoredToolReceipt(content, callID string, workRecordPayload bool) *schema.Message {
	message := schema.ToolMessage(content, callID)
	if workRecordPayload {
		message.Extra = map[string]any{workRecordPayloadKey: true}
	}
	return message
}
