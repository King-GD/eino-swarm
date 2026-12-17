package engine

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// The manager never repeats the hosted result, and the summarizer deliberately
// omits it. The only source for the next request is the original stream.
func TestAutoCompactKeepsHostedAnswersAcrossGatewayRequests(t *testing.T) {
	const first = "warehouse K, packed units=47"
	const second = "31, unique lots=853"
	const answer = first + second
	const absent = "not-in-the-briefing"
	const prose = "The audit is in progress. Check the warehouse report before replying."
	const requestID = "0123456789abcdef0123456789abcdef"
	var mu sync.Mutex
	var inputs, briefings []string
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Input      json.RawMessage
			Stream     bool
			ToolEvents struct{ Version string } `json:"tool_events"`
			ToolChoice json.RawMessage          `json:"tool_choice"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if replyNoScheduleClaimsResponsesFixture(t, w, body.Input, body.Stream, strings.Trim(string(body.ToolChoice), "\"")) {
			return
		}
		var messages []struct {
			Role    string
			Content []struct{ Text string }
		}
		if err := json.Unmarshal(body.Input, &messages); err != nil || len(messages) == 0 || !body.Stream {
			t.Errorf("unexpected Responses input, stream=%v err=%v", body.Stream, err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var parts []string
		for _, m := range messages {
			for _, c := range m.Content {
				parts = append(parts, c.Text)
			}
		}
		text := strings.Join(parts, "\n")
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("X-Request-ID", requestID)
		mu.Lock()
		defer mu.Unlock()
		reply := "The audit has started."
		if len(parts) > 0 && parts[0] == sessionMemoryPrompt() {
			briefings = append(briefings, text)
			reply = prose
		} else {
			inputs = append(inputs, text)
			switch len(inputs) {
			case 1:
				if body.ToolEvents.Version != "2" {
					t.Error("missing negotiated tool events")
				}
				emit := func(id, status, kind, tool, schema, content string, index int) {
					data := map[string]any{"type": "aigateway.tool", "version": "2", "request_id": requestID, "call_id": id, "kind": kind, "tool_name": tool, "status": status, "agent": true}
					if schema != "" {
						data["schema"] = schema
						data["event_index"] = index
						data["data"] = map[string]string{"text": content}
					}
					b, _ := json.Marshal(data)
					fmt.Fprintf(w, "event: aigateway.tool\ndata: %s\n\n", b)
				}
				emit("r1", "started", "lifecycle", "inventory", "", "", 0)
				emit("r1", "running", "data", "inventory", "agent_reasoning.v2", absent, 1)
				emit("r1", "running", "data", "inventory", "agent_output.v2", first, 2)
				emit("r2", "started", "lifecycle", absent, "", "", 0)
				emit("r2", "completed", "lifecycle", absent, "", "", 0)
				emit("r1", "running", "data", "inventory", "agent_output.v2", second, 4)
				emit("r1", "completed", "lifecycle", "inventory", "", "", 0)
			case 2:
				reply = "The report is unavailable."
				if strings.Contains(text, answer) {
					reply = answer
				}
			default:
				t.Errorf("unexpected manager request %d", len(inputs))
			}
		}
		fmt.Fprintf(w, "data: "+`{"type":"response.completed","response":{"id":"response_%d","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":%q}]}]}}`+"\n\n", len(inputs)+len(briefings), reply)
	}))
	t.Cleanup(endpoint.Close)
	e := newTestEngineAt(t, t.TempDir())
	e.cfg.Product.Mode = config.ProductModeFOFA
	e.cfg.Swarm.AutoTitle, e.cfg.Swarm.ComposerPredictions = false, false
	e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview, e.cfg.Memory.AutoDream = false, false, false
	e.cfg.Swarm.CompactKeepMessages = 1
	e.cfg.Swarm.AutoCompactTokens = 10
	useEngineBackoffClock(t, e)
	source, err := provider.NewAccountSource("gateway:briefing-fixture", "Gateway fixture", endpoint.URL+"/client/desktop/v1", "fixture-only-token", provider.Catalog{Names: []string{"conversation"}})
	if err != nil {
		t.Fatal(err)
	}
	source.SetModelPolicy(false, map[string]string{"conversation": "conversation"})
	source.SetCatalogGroup("third_party")
	source.SetCapabilities(&provider.SourceCapabilities{Authorized: true, Available: true, Capabilities: map[string]provider.RoleCapability{
		"conversation": {Supported: true, Available: true, Endpoints: []string{config.APIModeResponses}, ToolEventsVersion: "2"},
	}})
	e.pool.SetAccountSource(source)
	th, err := e.CreateThread("Inventory check", "", "")
	if err != nil {
		t.Fatal(err)
	}
	var final string
	for _, prompt := range []string{"Start a warehouse audit.", "Report both quantities."} {
		turn, err := e.StartTurn(th.ID, prompt)
		if err != nil {
			t.Fatal(err)
		}
		done := waitForTurn(t, e, turn.ID)
		waitSettled(t, e, th.ID)
		if done.Status != store.TurnDone {
			t.Fatalf("turn %s: %s", done.Status, done.Error)
		}
		final = done.Final
	}
	events, err := e.Store().ListEvents(th.ID, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	var trace strings.Builder
	var summaries []string
	for _, ev := range events {
		switch ev.Kind {
		case KindBuiltinTool:
			var entry provider.GatewayToolLifecycle
			if err := json.Unmarshal([]byte(ev.Text), &entry); err != nil {
				t.Fatal(err)
			}
			if entry.Schema == "agent_output.v2" {
				trace.WriteString(entry.Text)
				t.Logf("Trace %d output %q", ev.Seq, entry.Text)
			}
		case KindSessionMemory, KindCompacted:
			var payload compactPayload
			if err := json.Unmarshal([]byte(ev.Text), &payload); err != nil {
				t.Fatalf("%s: %v %s", ev.Kind, err, ev.Err)
			}
			if ev.Kind == KindCompacted && !payload.Auto {
				t.Fatal("expected automatic compaction")
			}
			summaries = append(summaries, payload.Summary)
			t.Logf("%s seq=%d, result=%t", ev.Kind, ev.Seq, strings.Contains(payload.Summary, answer))
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if trace.String() != answer || len(briefings) != 1 || len(inputs) != 2 || len(summaries) != 2 {
		t.Fatalf("expected a hosted result, one refresh and automatic fold: trace=%q refreshes=%d managers=%d summaries=%d", trace.String(), len(briefings), len(inputs), len(summaries))
	}
	for i, body := range []string{briefings[0], summaries[0], summaries[1], inputs[1], final} {
		if !strings.Contains(body, answer) || strings.Contains(body, absent) {
			t.Errorf("%s: hosted output=%v private/status-only content=%v", []string{"briefing input", "session memory", "compacted", "next manager input", "final"}[i], strings.Contains(body, answer), strings.Contains(body, absent))
		}
	}
}
