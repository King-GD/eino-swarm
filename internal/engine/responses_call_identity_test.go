package engine

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// The actual manager must only dispatch after validation. A rejected second
// call must also fence the first, even when its complete arguments arrived.
func TestResponsesReissuedCallIDsAtTheExecutor(t *testing.T) {
	for _, invalid := range []bool{false, true} {
		t.Run(fmt.Sprintf("changed_arguments=%t", invalid), func(t *testing.T) {
			type request struct {
				Input      json.RawMessage
				Previous   string `json:"previous_response_id"`
				Stream     bool
				ToolChoice string `json:"tool_choice"`
			}
			var mu sync.Mutex
			var seen []request
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var in request
				if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
					t.Error(err)
					http.Error(w, "bad request", 400)
					return
				}
				if replyNoScheduleClaimsResponsesFixture(t, w, in.Input, in.Stream, in.ToolChoice) {
					return
				}
				mu.Lock()
				seen = append(seen, in)
				n := len(seen)
				mu.Unlock()
				w.Header().Set("Content-Type", "text/event-stream")
				w.Header().Set("X-AIGateway-Responses-Mode", "native")
				w.Header().Set("X-AIGateway-Responses-Developer-History", "1")
				if n > 1 {
					fmt.Fprint(w, `data: {"type":"response.completed","response":{"id":"answer","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Finished."}]}]}}`+"\n\n")
					return
				}
				var items []string
				for i, name := range []string{"alpha", "beta"} {
					args := fmt.Sprintf(`{"file_path":"%s.txt","content":"%s"}`, name, name)
					fmt.Fprintf(w, `data: {"type":"response.output_item.added","output_index":%d,"item":{"type":"function_call","id":"item-%d","call_id":"live-%d","name":"write","arguments":""}}`+"\n\n", i, i, i)
					fmt.Fprintf(w, `data: {"type":"response.function_call_arguments.delta","output_index":%d,"item_id":"item-%d","delta":%q}`+"\n\n", i, i, args)
					fmt.Fprintf(w, `data: {"type":"response.output_item.done","output_index":%d,"item":{"type":"function_call","id":"item-%d","call_id":"live-%d","name":"write","arguments":%q}}`+"\n\n", i, i, i, args)
					if i == 1 && invalid {
						args = strings.Replace(args, "beta.txt", "different.txt", 1)
					}
					items = append(items, fmt.Sprintf(`{"type":"function_call","id":"final-%d","call_id":"provider-%d","name":"write","arguments":%q}`, i, i, args))
				}
				fmt.Fprintf(w, `data: {"type":"response.completed","response":{"id":"parent","status":"completed","output":[%s]}}`+"\n\n", strings.Join(items, ","))
			}))
			t.Cleanup(upstream.Close)
			e, thread := gatewayResponsesFixtureEngine(t, upstream.URL)
			turn, err := e.StartTurn(thread.ID, "Prepare the two artifacts.")
			if err != nil {
				t.Fatal(err)
			}
			finished := waitForTurn(t, e, turn.ID)
			waitSettled(t, e, thread.ID)
			mu.Lock()
			sent := append([]request(nil), seen...)
			mu.Unlock()
			events, err := e.Store().ListTurnEvents(turn.ID)
			if err != nil {
				t.Fatal(err)
			}
			calls, results := map[string]int{}, map[string]int{}
			for _, ev := range events {
				switch ev.Kind {
				case swarm.NotifyToolCall.String():
					calls[ev.ToolCallID]++
				case swarm.NotifyToolResult.String():
					results[ev.ToolCallID]++
				}
			}
			for _, name := range []string{"alpha", "beta", "different"} {
				b, err := os.ReadFile(filepath.Join(e.WorkspaceDir(thread.ID), name+".txt"))
				if invalid || name == "different" {
					if !os.IsNotExist(err) {
						t.Errorf("unconfirmed file %s was written: %v", name, err)
					}
				} else if err != nil || string(b) != name {
					t.Errorf("artifact %s: %q, %v", name, b, err)
				}
			}
			if invalid {
				if finished.Status != store.TurnError || len(calls)+len(results) != 0 || len(sent) != 1 {
					t.Fatalf("conflicting batch executed: status=%s calls=%v results=%v requests=%d", finished.Status, calls, results, len(sent))
				}
				return
			}
			if finished.Status != store.TurnDone || len(sent) != 2 || sent[1].Previous != "parent" || len(calls) != 2 || len(results) != 2 {
				t.Fatalf("status=%s err=%s calls=%v results=%v requests=%d", finished.Status, finished.Error, calls, results, len(sent))
			}
			var outputs []struct {
				Type, Output string
				CallID       string `json:"call_id"`
			}
			if json.Unmarshal(sent[1].Input, &outputs) != nil || len(outputs) != 2 {
				t.Fatalf("expected two new results: %s", sent[1].Input)
			}
			returned := map[string]int{}
			for _, o := range outputs {
				if o.Type != "function_call_output" || o.Output == "" {
					t.Errorf("invalid result: %+v", o)
				}
				returned[o.CallID]++
			}
			for _, i := range []string{"0", "1"} {
				if calls["live-"+i] != 1 || results["live-"+i] != 1 || returned["provider-"+i] != 1 {
					t.Fatalf("a local call or wire result was replayed or lost: %v %v %v", calls, results, returned)
				}
			}
		})
	}
}
