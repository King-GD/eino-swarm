package engine

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// Hosted tools run inside one model output, so thinking before, between and
// after those batches must be stored as separate incremental reasoning rows.
// Replaying those rows must keep the causal order the live stream showed.
func TestHostedToolBatchesSplitIncrementalReasoningWithoutChangingOutputIdentity(t *testing.T) {
	const requestID = "0123456789abcdef0123456789abcdef"
	const firstThought = "Need the first lookup."
	const secondThought = "Need a second lookup."
	const thirdThought = "Ready to answer."
	const answer = "The fixture is available."
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Input      json.RawMessage
			Stream     bool
			ToolEvents struct{ Version string } `json:"tool_events"`
			ToolChoice json.RawMessage          `json:"tool_choice"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("invalid request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if replyNoScheduleClaimsResponsesFixture(t, w, body.Input, body.Stream, strings.Trim(string(body.ToolChoice), "\"")) {
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != "/client/desktop/v1/responses" ||
			!body.Stream || body.ToolEvents.Version != "2" {
			t.Errorf("wrong negotiated manager request: %s %s stream=%t v=%q", r.Method, r.URL.Path, body.Stream, body.ToolEvents.Version)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("X-Request-ID", requestID)
		writeTool := func(id, status string) {
			fmt.Fprintf(w, "event: aigateway.tool\ndata: "+`{"type":"aigateway.tool","version":"2","request_id":%q,"kind":"lifecycle","call_id":%q,"tool_name":"inventory_lookup","status":%q}`+"\n\n", requestID, id, status)
		}
		fmt.Fprint(w, "data: "+`{"type":"response.reasoning_summary_text.delta","delta":"`+firstThought+`"}`+"\n\n")
		writeTool("lookup-a", "started")
		writeTool("lookup-a", "completed")
		fmt.Fprint(w, "data: "+`{"type":"response.reasoning_summary_text.delta","delta":"`+secondThought+`"}`+"\n\n")
		writeTool("lookup-b", "started")
		writeTool("lookup-b", "completed")
		fmt.Fprint(w, "data: "+`{"type":"response.reasoning_summary_text.delta","delta":"`+thirdThought+`"}`+"\n\n")
		fmt.Fprint(w, "data: "+`{"type":"response.output_text.delta","delta":"`+answer+`"}`+"\n\n")
		fmt.Fprintf(w, "data: "+`{"type":"response.completed","response":{"id":"hosted-thought","status":"completed","output":[{"type":"reasoning","summary":[{"text":%q}]},{"type":"message","role":"assistant","content":[{"type":"output_text","text":%q}]}]}}`+"\n\n", firstThought+secondThought+thirdThought, answer)
	}))
	t.Cleanup(remote.Close)

	e := newTestEngineAt(t, t.TempDir())
	e.cfg.Product.Mode = config.ProductModeFOFA
	e.cfg.Swarm.AutoTitle, e.cfg.Swarm.ComposerPredictions = false, false
	e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview, e.cfg.Memory.AutoDream = false, false, false
	useEngineBackoffClock(t, e)
	source, err := provider.NewAccountSource("gateway:reasoning-fixture", "Gateway fixture", remote.URL+"/client/desktop/v1", "fixture-only-token", provider.Catalog{Names: []string{"conversation"}})
	if err != nil {
		t.Fatal(err)
	}
	source.SetModelPolicy(false, map[string]string{"conversation": "conversation"})
	source.SetCatalogGroup("third_party")
	source.SetCapabilities(&provider.SourceCapabilities{Authorized: true, Available: true,
		Capabilities: map[string]provider.RoleCapability{
			"conversation": {Supported: true, Available: true, Endpoints: []string{config.APIModeResponses}, ToolEventsVersion: "2"},
		}})
	e.pool.SetAccountSource(source)
	thread, err := e.CreateThread("Hosted thinking fixture", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := e.StartTurn(thread.ID, "Summarize the fixture.")
	if err != nil {
		t.Fatal(err)
	}
	got := waitForTurn(t, e, turn.ID)
	waitSettled(t, e, thread.ID)
	if got.Status != store.TurnDone || got.Final != answer {
		t.Fatalf("turn=%+v", got)
	}
	events, err := e.Store().ListTurnEvents(turn.ID)
	if err != nil {
		t.Fatal(err)
	}

	var thoughts []store.Event
	var timeline []string
	var messageID string
	for _, ev := range events {
		switch ev.Kind {
		case KindReasoning:
			thoughts = append(thoughts, ev)
			timeline = append(timeline, "reasoning:"+ev.Text)
			if ev.MessageID == "" {
				t.Fatalf("segment lost generation identity: %+v", ev)
			}
			if messageID == "" {
				messageID = ev.MessageID
			} else if ev.MessageID != messageID {
				t.Fatalf("hosted thinking changed output identity: %q then %q", messageID, ev.MessageID)
			}
		case KindBuiltinTool:
			var receipt provider.GatewayToolLifecycle
			if err := json.Unmarshal([]byte(ev.Text), &receipt); err != nil {
				t.Fatal(err)
			}
			if receipt.Status == "started" {
				timeline = append(timeline, "tool:"+receipt.CallID)
			}
		case swarm.NotifyAgentMessage.String():
			timeline = append(timeline, "answer:"+ev.Text)
		case swarm.NotifyGenerationStarted.String(), swarm.NotifyGenerationCompleted.String(), swarm.NotifyGenerationInterrupted.String():
			if ev.MessageID == "" {
				t.Fatalf("generation event lost identity: %+v", ev)
			}
			if messageID != "" && ev.MessageID != messageID {
				t.Fatalf("generation identity drifted from thinking: %+v", ev)
			}
		}
	}
	if len(thoughts) != 3 {
		t.Fatalf("want three incremental thoughts, got %+v", thoughts)
	}
	if thoughts[0].Text != firstThought || thoughts[1].Text != secondThought || thoughts[2].Text != thirdThought {
		t.Fatalf("reasoning was stored cumulatively: %+v", thoughts)
	}
	if thoughts[0].ReasoningSegment == thoughts[1].ReasoningSegment || thoughts[1].ReasoningSegment == thoughts[2].ReasoningSegment {
		t.Fatalf("segments were not distinguishable: %+v", thoughts)
	}
	want := []string{
		"reasoning:" + firstThought, "tool:lookup-a",
		"reasoning:" + secondThought, "tool:lookup-b",
		"reasoning:" + thirdThought, "answer:" + answer,
	}
	if strings.Join(timeline, ",") != strings.Join(want, ",") {
		t.Fatalf("timeline %v\nwant     %v", timeline, want)
	}

	client, err := e.Store().ListClientEvents(thread.ID, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, ev := range client {
		if ev.Kind == KindReasoning && ev.TurnID == turn.ID {
			found++
			if ev.ReasoningSegment != thoughts[found-1].ReasoningSegment {
				t.Fatalf("client catch-up dropped the segment identity: %+v", ev)
			}
		}
	}
	if found != 3 {
		t.Fatalf("client catch-up lost reasoning segments: %d", found)
	}
}

func TestHostedToolBatchFlushesOnlyNewThinkingOnce(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := &store.Turn{ThreadID: th.ID}
	if err := e.Store().CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	acc := newAccumulator(e, th.ID, turn.ID, 0)
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyGenerationStarted, AgentID: swarm.DefaultManagerID, MessageID: "output"})
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyReasoningDelta, AgentID: swarm.DefaultManagerID, MessageID: "output", Text: "Need "})
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyReasoningDelta, AgentID: swarm.DefaultManagerID, MessageID: "output", Text: "Need the lookup."})
	e.recordGatewayTool(th.ID, turn.ID, swarm.DefaultManagerID, provider.GatewayToolLifecycle{
		RequestID: "req", CallID: "first", ToolName: "inventory_lookup", Status: "started",
		ReasoningSoFar: "Need the lookup.",
	})
	e.recordGatewayTool(th.ID, turn.ID, swarm.DefaultManagerID, provider.GatewayToolLifecycle{
		RequestID: "req", CallID: "second", ToolName: "inventory_lookup", Status: "started",
	})
	e.recordGatewayTool(th.ID, turn.ID, swarm.DefaultManagerID, provider.GatewayToolLifecycle{
		RequestID: "req", CallID: "first", ToolName: "inventory_lookup", Status: "completed",
	})
	e.recordGatewayTool(th.ID, turn.ID, swarm.DefaultManagerID, provider.GatewayToolLifecycle{
		RequestID: "req", CallID: "second", ToolName: "inventory_lookup", Status: "completed",
	})
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyReasoningDelta, AgentID: swarm.DefaultManagerID, MessageID: "output", Text: "Need the lookup. Then answer."})
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyDelta, AgentID: swarm.DefaultManagerID, MessageID: "output", Text: "Done."})
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyAgentMessage, AgentID: swarm.DefaultManagerID, MessageID: "output", Text: "Done."})
	acc.flushAll()

	events, err := e.store.ListTurnEvents(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	var thoughts []store.Event
	for _, ev := range events {
		if ev.Kind == KindReasoning {
			thoughts = append(thoughts, ev)
		}
	}
	if len(thoughts) != 2 || thoughts[0].Text != "Need the lookup." || thoughts[1].Text != " Then answer." {
		t.Fatalf("parallel hosted tools rewrote thinking: %+v", thoughts)
	}
	if thoughts[0].MessageID != "output" || thoughts[1].MessageID != "output" || thoughts[0].ReasoningSegment == thoughts[1].ReasoningSegment {
		t.Fatalf("segment identity or generation identity lost: %+v", thoughts)
	}
}

func TestNotifyTurnKeepsHostedThinkingCursorForTheSameOutput(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := &store.Turn{ThreadID: th.ID}
	if err := e.Store().CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	acc := newAccumulator(e, th.ID, turn.ID, 0)
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyGenerationStarted, AgentID: swarm.DefaultManagerID, MessageID: "output"})
	e.recordGatewayTool(th.ID, turn.ID, swarm.DefaultManagerID, provider.GatewayToolLifecycle{
		RequestID: "req", CallID: "first", ToolName: "inventory_lookup", Status: "started",
		ReasoningSoFar: "Need the lookup.",
	})
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyTurn, AgentID: swarm.DefaultManagerID, MessageID: "output", Text: "turn 1"})
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyReasoningDelta, AgentID: swarm.DefaultManagerID, MessageID: "output", Text: "Need the lookup."})
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyReasoningDelta, AgentID: swarm.DefaultManagerID, MessageID: "output", Text: "Need the lookup. Then answer."})
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyAgentMessage, AgentID: swarm.DefaultManagerID, MessageID: "output", Text: "Done."})
	acc.flushAll()

	events, err := e.store.ListTurnEvents(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	var thoughts []store.Event
	for _, ev := range events {
		if ev.Kind == KindReasoning {
			thoughts = append(thoughts, ev)
		}
	}
	if len(thoughts) != 2 || thoughts[0].Text != "Need the lookup." || thoughts[1].Text != " Then answer." {
		t.Fatalf("NotifyTurn rewrote a hosted-tool thought: %+v", thoughts)
	}
	if thoughts[0].MessageID != "output" || thoughts[1].MessageID != "output" {
		t.Fatalf("NotifyTurn dropped generation identity: %+v", thoughts)
	}
}

func TestLateHostedReasoningDeltaDoesNotRewriteAFlushedSegment(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := &store.Turn{ThreadID: th.ID}
	if err := e.Store().CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	acc := newAccumulator(e, th.ID, turn.ID, 0)
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyGenerationStarted, AgentID: swarm.DefaultManagerID, MessageID: "output"})
	e.recordGatewayTool(th.ID, turn.ID, swarm.DefaultManagerID, provider.GatewayToolLifecycle{
		RequestID: "req", CallID: "first", ToolName: "inventory_lookup", Status: "started",
		ReasoningSoFar: "Need the lookup.",
	})
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyReasoningDelta, AgentID: swarm.DefaultManagerID, MessageID: "output", Text: "Need the lookup."})
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyReasoningDelta, AgentID: swarm.DefaultManagerID, MessageID: "output", Text: "Need the lookup. Then answer."})
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyAgentMessage, AgentID: swarm.DefaultManagerID, MessageID: "output", Text: "Done."})
	acc.flushAll()

	events, err := e.store.ListTurnEvents(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	var thoughts []store.Event
	for _, ev := range events {
		if ev.Kind == KindReasoning {
			thoughts = append(thoughts, ev)
		}
	}
	if len(thoughts) != 2 || thoughts[0].Text != "Need the lookup." || thoughts[1].Text != " Then answer." {
		t.Fatalf("a late cumulative delta rewrote a flushed hosted-tool thought: %+v", thoughts)
	}
}

func TestLocalToolCallStillPersistsOneThoughtPerModelRound(t *testing.T) {
	e := newTestEngine(t)
	th, _ := e.CreateThread("", "", "")
	turn := &store.Turn{ThreadID: th.ID}
	if err := e.Store().CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	acc := newAccumulator(e, th.ID, turn.ID, 0)
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyReasoningDelta, AgentID: "worker", Role: "researcher", MessageID: "round-1", Text: "Inspect the file."})
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyToolCall, AgentID: "worker", Role: "researcher", MessageID: "round-1", Text: "read({})", ToolCallID: "c1"})
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyToolResult, AgentID: "worker", Role: "researcher", Text: "body", ToolCallID: "c1"})
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyTurn, AgentID: "worker", Role: "researcher", MessageID: "round-2", Text: "turn 2"})
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyReasoningDelta, AgentID: "worker", Role: "researcher", MessageID: "round-2", Text: "Now answer."})
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyAgentMessage, AgentID: "worker", Role: "researcher", MessageID: "round-2", Text: "Done."})
	acc.flushAll()

	events, err := e.store.ListTurnEvents(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	var thoughts []store.Event
	for _, ev := range events {
		if ev.Kind == KindReasoning {
			thoughts = append(thoughts, ev)
		}
	}
	if len(thoughts) != 2 || thoughts[0].Text != "Inspect the file." || thoughts[1].Text != "Now answer." {
		t.Fatalf("local tool thinking changed: %+v", thoughts)
	}
	if thoughts[0].MessageID != "round-1" || thoughts[1].MessageID != "round-2" {
		t.Fatalf("local rounds lost output identity: %+v", thoughts)
	}
}

func TestHostedReasoningHelpersKeepOutputBoundaries(t *testing.T) {
	var missing *Engine
	missing.bindAccumulator(nil)
	e := newTestEngine(t)
	e.bindAccumulator(nil)
	if e.liveAccumulator("missing") != nil {
		t.Fatal("an unbound thread reported a live accumulator")
	}

	th, err := e.CreateThread("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := &store.Turn{ThreadID: th.ID}
	if err := e.Store().CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	e.recordGatewayTool(th.ID, turn.ID, swarm.DefaultManagerID, provider.GatewayToolLifecycle{
		RequestID: "req", CallID: "orphan", ToolName: "inventory_lookup", Status: "started",
	})

	acc := newAccumulator(e, th.ID, turn.ID, 0)
	acc.noteGeneration(swarm.Notification{AgentID: swarm.DefaultManagerID})
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyGenerationStarted, AgentID: swarm.DefaultManagerID, MessageID: "first"})
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyReasoningDelta, AgentID: swarm.DefaultManagerID, MessageID: "first", Text: "Look once."})
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyReasoningDelta, AgentID: swarm.DefaultManagerID, MessageID: "second", Text: "Look again."})
	e.recordGatewayTool(th.ID, turn.ID, swarm.DefaultManagerID, provider.GatewayToolLifecycle{
		RequestID: "req", CallID: "after-reset", ToolName: "inventory_lookup", Status: "started",
	})
	acc.flushAll()

	events, err := e.store.ListTurnEvents(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	foundOrphan, foundReset := false, false
	for _, ev := range events {
		if ev.Kind == KindBuiltinTool && strings.Contains(ev.Text, `"id":"orphan"`) {
			foundOrphan = true
		}
		if ev.Kind == KindReasoning && ev.Text == "Look again." && ev.MessageID == "second" {
			foundReset = true
		}
		if ev.Kind == KindReasoning && ev.Text == "Look once." {
			t.Fatalf("a new output identity kept the previous thought: %+v", ev)
		}
	}
	if !foundOrphan || !foundReset {
		t.Fatalf("missing accumulator or a new output identity lost hosted thinking: %+v", events)
	}
	if reasoningIncrement("abc", "zzz") != "abc" {
		t.Fatal("a non-prefix flush must keep the new cumulative text")
	}

	later := &store.Turn{ThreadID: th.ID}
	if err := e.Store().CreateTurn(later); err != nil {
		t.Fatal(err)
	}
	next := newAccumulator(e, th.ID, later.ID, 0)
	next.onNotify(swarm.Notification{Kind: swarm.NotifyGenerationStarted, AgentID: swarm.DefaultManagerID, MessageID: "next"})
	next.onNotify(swarm.Notification{Kind: swarm.NotifyReasoningDelta, AgentID: swarm.DefaultManagerID, MessageID: "next", Text: "Later turn thinking."})
	e.recordGatewayTool(th.ID, turn.ID, swarm.DefaultManagerID, provider.GatewayToolLifecycle{
		RequestID: "req", CallID: "stale", ToolName: "inventory_lookup", Status: "started",
		ReasoningSoFar: "Should not flush the later turn.",
	})
	nextEvents, err := e.store.ListTurnEvents(later.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range nextEvents {
		if ev.Kind == KindReasoning {
			t.Fatalf("a previous turn's hosted tool flushed the successor thinking: %+v", nextEvents)
		}
	}
	oldEvents, err := e.store.ListTurnEvents(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	foundStale := false
	for _, ev := range oldEvents {
		if ev.Kind == KindBuiltinTool && strings.Contains(ev.Text, `"id":"stale"`) {
			foundStale = true
		}
	}
	if !foundStale {
		t.Fatalf("a successor accumulator dropped the original hosted-tool receipt: %+v", oldEvents)
	}
	next.flushAll()

	seeded := newAccumulator(e, th.ID, turn.ID, 0)
	seeded.reasoning[swarm.DefaultManagerID] = outputSnapshot{text: "Need the lookup.", messageID: "seed"}
	seeded.gate.Lock()
	seeded.splitForHostedToolLocked(swarm.DefaultManagerID, "")
	seeded.gate.Unlock()
	seededEvents, err := e.store.ListTurnEvents(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	foundSeed := false
	for _, ev := range seededEvents {
		if ev.Kind == KindReasoning && ev.Text == "Need the lookup." && ev.MessageID == "seed" {
			foundSeed = true
		}
	}
	if !foundSeed {
		t.Fatalf("a snapshot without a cumulative cursor was not flushed: %+v", seededEvents)
	}
}

func reasoningThoughts(t *testing.T, events []store.Event) []store.Event {
	t.Helper()
	var thoughts []store.Event
	for _, ev := range events {
		if ev.Kind == KindReasoning {
			thoughts = append(thoughts, ev)
		}
	}
	return thoughts
}

// The stream reader can observe a hosted tool after it has consumed more
// reasoning than the swarm notification consumer has delivered. Persisting
// only the shorter buffered paragraph and then advancing the cursor to the
// provider snapshot would drop the missing suffix from history forever.
func TestHostedToolFlushKeepsTheProviderSuffixAheadOfTheConsumer(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := &store.Turn{ThreadID: th.ID}
	if err := e.Store().CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	acc := newAccumulator(e, th.ID, turn.ID, 0)
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyGenerationStarted, AgentID: swarm.DefaultManagerID, MessageID: "output"})
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyReasoningDelta, AgentID: swarm.DefaultManagerID, MessageID: "output", Text: "A"})
	e.recordGatewayTool(th.ID, turn.ID, swarm.DefaultManagerID, provider.GatewayToolLifecycle{
		RequestID: "req", CallID: "first", ToolName: "inventory_lookup", Status: "started",
		ReasoningSoFar: "AB",
	})
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyReasoningDelta, AgentID: swarm.DefaultManagerID, MessageID: "output", Text: "AB"})
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyReasoningDelta, AgentID: swarm.DefaultManagerID, MessageID: "output", Text: "ABC"})
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyAgentMessage, AgentID: swarm.DefaultManagerID, MessageID: "output", Text: "Done."})
	acc.flushAll()

	events, err := e.store.ListTurnEvents(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	thoughts := reasoningThoughts(t, events)
	if len(thoughts) != 2 || thoughts[0].Text != "AB" || thoughts[1].Text != "C" {
		t.Fatalf("a lagged consumer lost the provider suffix: %+v", thoughts)
	}
	if thoughts[0].MessageID != "output" || thoughts[1].MessageID != "output" || thoughts[0].ReasoningSegment == thoughts[1].ReasoningSegment {
		t.Fatalf("lagged hosted thinking lost generation or segment identity: %+v", thoughts)
	}
}

// A retained worker can keep the same model output across manager checks.
// Replacing the live accumulator must not rewind that output to segment 0,
// or replay would fold the later paragraph back into the first thought.
func TestRetainedWorkerKeepsHostedThinkingCursorAcrossManagerChecks(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	first := &store.Turn{ThreadID: th.ID}
	if err := e.Store().CreateTurn(first); err != nil {
		t.Fatal(err)
	}
	acc := newAccumulator(e, th.ID, first.ID, 0)
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyGenerationStarted, AgentID: "worker", Role: "researcher", MessageID: "output"})
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyReasoningDelta, AgentID: "worker", Role: "researcher", MessageID: "output", Text: "A"})
	e.recordGatewayTool(th.ID, first.ID, "worker", provider.GatewayToolLifecycle{
		RequestID: "req", CallID: "first", ToolName: "inventory_lookup", Status: "started",
		ReasoningSoFar: "A",
	})
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyReasoningDelta, AgentID: "worker", Role: "researcher", MessageID: "output", Text: "AB"})
	acc.flushAll()

	later := &store.Turn{ThreadID: th.ID}
	if err := e.Store().CreateTurn(later); err != nil {
		t.Fatal(err)
	}
	next := newAccumulator(e, th.ID, later.ID, 0)
	next.onNotify(swarm.Notification{Kind: swarm.NotifyReasoningDelta, AgentID: "worker", Role: "researcher", MessageID: "output", Text: "ABC"})
	next.flushAll()

	firstEvents, err := e.store.ListTurnEvents(first.ID)
	if err != nil {
		t.Fatal(err)
	}
	laterEvents, err := e.store.ListTurnEvents(later.ID)
	if err != nil {
		t.Fatal(err)
	}
	firstThoughts := reasoningThoughts(t, firstEvents)
	laterThoughts := reasoningThoughts(t, laterEvents)
	if len(firstThoughts) != 2 || firstThoughts[0].Text != "A" || firstThoughts[1].Text != "B" {
		t.Fatalf("the first check lost segmented worker thinking: %+v", firstThoughts)
	}
	// The later checkpoint is the growing paragraph of the current segment,
	// not a new suffix: flushed stays at the last hosted-tool boundary so live
	// deltas keep replacing that same block.
	if len(laterThoughts) != 1 || laterThoughts[0].Text != "BC" || laterThoughts[0].MessageID != "output" || laterThoughts[0].ReasoningSegment != firstThoughts[1].ReasoningSegment {
		t.Fatalf("a replaced accumulator rewound the continuing worker output: first=%+v later=%+v", firstThoughts, laterThoughts)
	}
}

// A retained worker can hit another hosted-tool batch after the next manager
// check has replaced the accumulator. That later batch must still flush the
// current paragraph as its own segment, not restart the output at segment 0.
func TestRetainedWorkerHostedToolStillSplitsAfterManagerCheck(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	first := &store.Turn{ThreadID: th.ID}
	if err := e.Store().CreateTurn(first); err != nil {
		t.Fatal(err)
	}
	acc := newAccumulator(e, th.ID, first.ID, 0)
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyGenerationStarted, AgentID: "worker", Role: "researcher", MessageID: "output"})
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyReasoningDelta, AgentID: "worker", Role: "researcher", MessageID: "output", Text: "A"})
	e.recordGatewayTool(th.ID, first.ID, "worker", provider.GatewayToolLifecycle{
		RequestID: "req", CallID: "first", ToolName: "inventory_lookup", Status: "started",
		ReasoningSoFar: "A",
	})
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyReasoningDelta, AgentID: "worker", Role: "researcher", MessageID: "output", Text: "AB"})
	acc.flushAll()

	later := &store.Turn{ThreadID: th.ID}
	if err := e.Store().CreateTurn(later); err != nil {
		t.Fatal(err)
	}
	next := newAccumulator(e, th.ID, later.ID, 0)
	next.onNotify(swarm.Notification{Kind: swarm.NotifyReasoningDelta, AgentID: "worker", Role: "researcher", MessageID: "output", Text: "ABC"})
	e.recordGatewayTool(th.ID, later.ID, "worker", provider.GatewayToolLifecycle{
		RequestID: "req", CallID: "second", ToolName: "inventory_lookup", Status: "started",
		ReasoningSoFar: "ABC",
	})
	next.onNotify(swarm.Notification{Kind: swarm.NotifyReasoningDelta, AgentID: "worker", Role: "researcher", MessageID: "output", Text: "ABCD"})
	next.flushAll()

	laterEvents, err := e.store.ListTurnEvents(later.ID)
	if err != nil {
		t.Fatal(err)
	}
	thoughts := reasoningThoughts(t, laterEvents)
	if len(thoughts) != 2 || thoughts[0].Text != "BC" || thoughts[1].Text != "D" {
		t.Fatalf("a later hosted-tool batch lost the continuing worker paragraph: %+v", thoughts)
	}
	if thoughts[0].MessageID != "output" || thoughts[1].MessageID != "output" || thoughts[0].ReasoningSegment == 0 || thoughts[0].ReasoningSegment == thoughts[1].ReasoningSegment {
		t.Fatalf("a later hosted-tool batch rewound the continuing worker output: %+v", thoughts)
	}
}

// Unsegmented worker thinking is still the cumulative paragraph. A later
// manager check must keep replaying that full text, not only the new suffix.
func TestRetainedWorkerUnsegmentedThinkingStillReplaysTheFullParagraph(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	first := &store.Turn{ThreadID: th.ID}
	if err := e.Store().CreateTurn(first); err != nil {
		t.Fatal(err)
	}
	acc := newAccumulator(e, th.ID, first.ID, 0)
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyGenerationStarted, AgentID: "worker", Role: "researcher", MessageID: "output"})
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyReasoningDelta, AgentID: "worker", Role: "researcher", MessageID: "output", Text: "Inspect the file."})
	acc.flushAll()

	later := &store.Turn{ThreadID: th.ID}
	if err := e.Store().CreateTurn(later); err != nil {
		t.Fatal(err)
	}
	next := newAccumulator(e, th.ID, later.ID, 0)
	next.onNotify(swarm.Notification{Kind: swarm.NotifyReasoningDelta, AgentID: "worker", Role: "researcher", MessageID: "output", Text: "Inspect the file. Now more."})
	next.flushAll()

	laterEvents, err := e.store.ListTurnEvents(later.ID)
	if err != nil {
		t.Fatal(err)
	}
	thoughts := reasoningThoughts(t, laterEvents)
	if len(thoughts) != 1 || thoughts[0].Text != "Inspect the file. Now more." || thoughts[0].ReasoningSegment != 0 {
		t.Fatalf("unsegmented worker thinking lost the cumulative paragraph: %+v", thoughts)
	}
}

func TestDeletedConversationReleasesHostedThinkingCursor(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := &store.Turn{ThreadID: th.ID}
	if err := e.Store().CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	acc := newAccumulator(e, th.ID, turn.ID, 0)
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyGenerationStarted, AgentID: swarm.DefaultManagerID, MessageID: "output"})
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyReasoningDelta, AgentID: swarm.DefaultManagerID, MessageID: "output", Text: "Need the lookup."})
	acc.flushAll()
	next := newAccumulator(e, th.ID, turn.ID, 0)
	e.unbindAccumulator(th.ID, acc)
	if e.liveAccumulator(th.ID) != next {
		t.Fatal("an older accumulator removed the successor binding")
	}
	e.unbindAccumulator(th.ID, nil)
	if e.liveAccumulator(th.ID) != nil {
		t.Fatal("runtime teardown kept the hosted-thinking cursor")
	}
	acc = newAccumulator(e, th.ID, turn.ID, 0)
	if err := e.DeleteThread(th.ID); err != nil {
		t.Fatal(err)
	}
	if e.liveAccumulator(th.ID) != nil {
		t.Fatal("a deleted conversation kept its hosted-thinking cursor")
	}
	var missing *Engine
	missing.unbindAccumulator("gone", acc)
}
