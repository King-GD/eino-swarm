package engine

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

// scriptedToolReply makes the offline model answer with one tool call.
func scriptedToolReply(w http.ResponseWriter, request scheduleCompletionRequest, id, name, args string) {
	writeContextFlowReply(w, request.Stream, map[string]any{"tool_calls": []any{map[string]any{
		"index": 0, "id": id, "type": "function", "function": map[string]any{"name": name, "arguments": args},
	}}}, "tool_calls")
}

// scriptedToolReceipt returns the newest tool result the engine fed back for id.
func scriptedToolReceipt(request scheduleCompletionRequest, id string) string {
	for i := len(request.Messages) - 1; i >= 0; i-- {
		if request.Messages[i].Role == "tool" && request.Messages[i].ToolCallID == id {
			return request.Messages[i].Content
		}
	}
	return ""
}

// modelJSONReceiptBody removes only the graph metadata added to a cloned model
// input. Compare the remaining bytes against the original durable receipt.
func modelJSONReceiptBody(t *testing.T, content string) string {
	t.Helper()
	fields, annotated := strings.CutPrefix(content, `{"`+graphSourceRefField+`":`)
	if !annotated {
		return content
	}
	refText, remaining, hasPayload := strings.Cut(fields, ",")
	if !hasPayload {
		refText = strings.TrimSuffix(refText, "}")
		remaining = "}"
	}
	ref, err := strconv.ParseInt(refText, 10, 64)
	if !json.Valid([]byte(content)) || err != nil || ref <= 0 {
		t.Errorf("invalid graph source reference in model receipt: %q", content)
		return content
	}
	return "{" + remaining
}
