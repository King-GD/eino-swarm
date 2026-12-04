package engine

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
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
	if passages, ok := strings.CutPrefix(remaining, `"`+graphSourcePassagesField+`":`); ok && strings.HasPrefix(passages, "[") {
		decoder := json.NewDecoder(strings.NewReader(passages))
		var excerpts []store.GraphCitationPassage
		if err := decoder.Decode(&excerpts); err != nil || len(excerpts) == 0 {
			t.Errorf("invalid graph passages in model receipt: %q", content)
			return content
		}
		remaining = strings.TrimPrefix(passages[decoder.InputOffset():], ",")
	}
	return "{" + remaining
}

func TestModelJSONReceiptBodyPreservesOriginalToolBytes(t *testing.T) {
	body := `{"status":"done", "output":"line 1, [line 2]"}`
	passages := store.GraphCitationPassages(store.GraphCitationSource{
		ThreadID: "thread", TurnID: "turn", Seq: 11, Text: body,
	}, 11)
	withPassages := graphSourceContent(body, 11, passages...)
	if !strings.Contains(withPassages, graphSourcePassagesField) {
		t.Fatal("test receipt did not get passage metadata")
	}
	withToolField := `{"__zwai_graph_passages":"tool value","status":"done"}`
	for _, test := range []struct {
		name    string
		content string
		want    string
	}{
		{"original", body, body},
		{"source ref only", graphSourceContent(body, 11), body},
		{"source ref and passages", withPassages, body},
		{"empty result", graphSourceContent("{}", 11), "{}"},
		{"tool field", graphSourceContent(withToolField, 11), withToolField},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := modelJSONReceiptBody(t, test.content); got != test.want {
				t.Fatalf("receipt body changed: got %q, want %q", got, test.want)
			}
		})
	}
}
