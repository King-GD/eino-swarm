package engine

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestSideChatResponsesAnswersAfterOneLookup(t *testing.T) {
	const question = "What unit appears in the recorded result?"
	const evidence = "saved unit: millimeters"
	const answer = "The recorded unit is millimeters."
	requests := make(chan sideChatWireRequest, 6)
	e := newSideChatHTTPEngine(t, config.APIModeResponses, func(w http.ResponseWriter, _ *http.Request, req sideChatWireRequest) {
		requests <- req
		item := map[string]any{
			"type": "function_call", "call_id": "call_unit", "name": sideChatSearchTool,
			"arguments": `{"query":"saved unit"}`,
		}
		if len(req.Tools) == 0 {
			item = map[string]any{
				"type": "message", "role": "assistant",
				"content": []map[string]string{{"type": "output_text", "text": answer}},
			}
		}
		response := map[string]any{"status": "completed", "output": []any{item}}
		raw, _ := json.Marshal(map[string]any{"type": "response.completed", "response": response})
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprintf(w, "data: %s\n\n", raw)
	})
	thread, err := e.CreateThread("Previous measurement", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := &store.Turn{ThreadID: thread.ID, Status: store.TurnDone}
	if err := e.store.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	if err := e.store.AppendEvent(&store.Event{ThreadID: thread.ID, TurnID: turn.ID, Kind: "tool_result", Text: evidence}); err != nil {
		t.Fatal(err)
	}
	var preview strings.Builder
	out, err := e.StreamSideChat(t.Context(), thread.ID, SideChatInput{Question: question}, func(delta SideChatDelta) {
		if delta.Replace {
			t.Error("tool-only first round unexpectedly replaced the preview")
		}
		preview.WriteString(delta.Text)
	})
	if err != nil || out != answer || preview.String() != answer {
		t.Fatalf("answer=%q preview=%q err=%v", out, preview.String(), err)
	}
	first := waitSideChatResult(t, requests)
	sideLookupToolNames(t, first.Tools)
	second := waitSideChatResult(t, requests)
	var input []struct {
		Role    string
		Content []struct{ Text string }
	}
	if err := json.Unmarshal(second.Input, &input); err != nil || len(input) == 0 || len(second.Tools) != 0 {
		t.Fatalf("invalid tool-free Responses answer request: %s err=%v", second.Input, err)
	}
	var found bool
	for _, message := range input {
		if message.Role != "system" && message.Role != "user" || len(message.Content) != 1 {
			t.Fatalf("provider tool transcript reached Responses answer: %s", second.Input)
		}
		part := message.Content[0].Text
		found = found || message.Role == "user" && json.Valid([]byte(part)) && strings.Contains(part, evidence)
	}
	last := input[len(input)-1]
	if !found || last.Role != "user" || last.Content[0].Text != question {
		t.Fatalf("Responses answer request missed the quoted result or question: %s", second.Input)
	}
	assertSideChatNoMoreRequests(t, requests)
}
