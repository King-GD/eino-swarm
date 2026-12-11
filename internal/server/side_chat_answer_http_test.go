package server_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

func TestSideChatReplacesProvisionalTextAndStreamsAnAnswerAfterOneLookup(t *testing.T) {
	const question = "What value was recorded for the earlier reading?"
	const query = "archived-measurement"
	const result = "archived-measurement was 52 units"
	const provisional = "I’ll check the earlier record."
	const first = "The earlier reading was "
	const last = "52 units."
	finish := make(chan struct{})
	var modelCalls atomic.Int32
	var searches atomic.Int32
	writeChunk := func(w http.ResponseWriter, id string, delta map[string]any, finishReason string) {
		frame, _ := json.Marshal(map[string]any{"id": id, "choices": []any{map[string]any{
			"index": 0, "delta": delta, "finish_reason": finishReason,
		}}})
		_, _ = fmt.Fprintf(w, "data: %s\n\n", frame)
		if finishReason != "" {
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
		}
	}
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Stream     bool
			Tools      []json.RawMessage
			ToolChoice string `json:"tool_choice"`
			Messages   []struct{ Role, Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Errorf("invalid model request: %v", err)
			http.Error(w, "invalid model request", http.StatusBadRequest)
			return
		}
		if !input.Stream || len(input.Messages) < 3 {
			t.Errorf("wanted a streaming side question, got %+v", input)
			http.Error(w, "invalid side question", http.StatusBadRequest)
			return
		}
		switch modelCalls.Add(1) {
		case 1:
			if !sideChatLookupTools(input.Tools) || strings.Contains(input.Messages[1].Content, result) {
				t.Error("initial model prompt lacked a lookup or already contained the old result")
			}
			w.Header().Set("Content-Type", "text/event-stream")
			writeChunk(w, "side-lookup", map[string]any{"reasoning_content": "thinking about which record to read"}, "")
			writeChunk(w, "side-lookup", map[string]any{"content": provisional}, "")
			writeChunk(w, "side-lookup", map[string]any{"tool_calls": []any{map[string]any{
				"index": 0, "id": "find-reading", "type": "function",
				"function": map[string]string{"name": "search_task", "arguments": `{"query":"` + query + `"}`},
			}}}, "tool_calls")
		case 2:
			// Some upstreams reject a replayed tool exchange when the next
			// request is intended to produce an ordinary textual reply.
			quoted := false
			for _, msg := range input.Messages[:len(input.Messages)-1] {
				if msg.Role != "system" && msg.Role != "user" {
					t.Errorf("final model request replayed a %q message", msg.Role)
					http.Error(w, "unsupported tool transcript", http.StatusBadGateway)
					return
				}
				quoted = quoted || msg.Role == "user" && strings.Contains(msg.Content, result)
			}
			latest := input.Messages[len(input.Messages)-1]
			if len(input.Tools) != 0 || input.ToolChoice == "auto" || !quoted || latest.Role != "user" || latest.Content != question || searches.Load() != 1 {
				t.Errorf("final request must receive one lookup as reference before the original question: tools=%d choice=%q quoted=%t searches=%d last=%+v",
					len(input.Tools), input.ToolChoice, quoted, searches.Load(), latest)
				http.Error(w, "invalid final request", http.StatusBadGateway)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			writeChunk(w, "side-answer", map[string]any{"content": first}, "")
			w.(http.Flusher).Flush()
			select {
			case <-finish:
				writeChunk(w, "side-answer", map[string]any{"content": last}, "stop")
			case <-r.Context().Done():
			}
		default:
			t.Error("side chat started a third model request")
			http.Error(w, "unexpected extra request", http.StatusBadGateway)
		}
	}))
	t.Cleanup(fixture.Close)
	for _, key := range []string{"OPENAI_BASE_URL", "OPENAI_API_KEY", "OPENAI_MODEL"} {
		t.Setenv(key, "")
	}
	h, _ := newRestartAskHTTPHarness(t, t.TempDir(), fixture.URL)
	id := h.newThread()
	turn := &store.Turn{ThreadID: id, Status: store.TurnDone}
	if err := h.app.Store.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	if err := h.app.Store.AppendEvent(&store.Event{ThreadID: id, TurnID: turn.ID, Kind: "tool_result", Text: result}); err != nil {
		t.Fatal(err)
	}
	for i := range 8 {
		if err := h.app.Store.AppendEvent(&store.Event{ThreadID: id, TurnID: turn.ID, Kind: "tool_result", Text: fmt.Sprintf("Later reading %d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.app.Store.DB().Callback().Row().After("gorm:row").Register("side-chat-count-searches", func(tx *gorm.DB) {
		if strings.Contains(tx.Statement.SQL.String(), "e.text LIKE") {
			searches.Add(1)
		}
	}); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	body, _ := json.Marshal(map[string]string{"question": question})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.srv.URL+"/api/threads/"+id+"/side-chat", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept", "text/event-stream")
	resp, err := h.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "text/event-stream" {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("expected streaming answer, got %d: %s", resp.StatusCode, raw)
	}
	reader := bufio.NewReader(resp.Body)
	readFrame := func(kind, key, want string, wantReplace bool) {
		t.Helper()
		event, err := reader.ReadString('\n')
		if err != nil || event != "event: "+kind+"\n" {
			t.Fatalf("wanted %s event, got %q: %v", kind, event, err)
		}
		line, err := reader.ReadString('\n')
		if err != nil || !strings.HasPrefix(line, "data: ") {
			t.Fatalf("wanted a data line, got %q: %v", line, err)
		}
		var data map[string]json.RawMessage
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &data); err != nil {
			t.Fatalf("invalid SSE data %q: %v", line, err)
		}
		var value string
		if err := json.Unmarshal(data[key], &value); err != nil || value != want {
			t.Fatalf("wanted %s=%q, got %q: %v", key, want, line, err)
		}
		if raw := data["replace"]; (wantReplace && string(raw) != "true") || (!wantReplace && len(raw) != 0) {
			t.Fatalf("wanted replace flag=%t, got %q", wantReplace, line)
		}
		if blank, err := reader.ReadString('\n'); err != nil || blank != "\n" {
			t.Fatalf("unterminated SSE frame: %q %v", blank, err)
		}
	}
	readFrame("delta", "text", provisional, false)
	// The preview needs to show the new answer while the provider waits for its final chunk.
	readFrame("delta", "text", first, true)
	close(finish)
	readFrame("delta", "text", last, false)
	readFrame("done", "answer", first+last, false)
	if got := modelCalls.Load(); got != 2 {
		t.Fatalf("side chat sent %d model requests, want 2", got)
	}
}
