package remote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

type sideChatModelRequest struct {
	Model    string
	Stream   bool
	Messages []struct{ Role, Content string }
	Tools    []struct {
		Type     string
		Function struct{ Name string }
	}
}

func sideChatTestModel(t *testing.T, serve func(http.ResponseWriter, *http.Request, sideChatModelRequest)) *engine.Engine {
	t.Helper()
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req sideChatModelRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		serve(w, r, req)
	}))
	t.Cleanup(model.Close)
	return catalogEngine(t, config.Provider{ID: "side-fixture", Model: "main-model", BaseURL: model.URL, APIMode: config.APIModeChatCompletions})
}

func writePhoneSideChatDelta(w http.ResponseWriter, text string) {
	w.Header().Set("Content-Type", "text/event-stream")
	frame, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{
		"index": 0, "delta": map[string]string{"content": text},
	}}})
	_, _ = fmt.Fprintf(w, "data: %s\n\n", frame)
	w.(http.Flusher).Flush()
}

func waitPhoneSideChat(t *testing.T, done <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

func TestPhoneSideChatSealedStreamCarriesQuoteHistoryAndFinalAnswer(t *testing.T) {
	const question, quote, earlier = "What did this task find?", "Quoted task evidence", "Previous side answer"
	const first, last = "Evidence: ", "任务已检查。"
	release := make(chan struct{})
	var calls atomic.Int32
	e := sideChatTestModel(t, func(w http.ResponseWriter, r *http.Request, req sideChatModelRequest) {
		calls.Add(1)
		if req.Model != "side-only-model" || !req.Stream || len(req.Messages) != 3 ||
			req.Messages[2].Content != question || req.Messages[2].Role != "user" ||
			!strings.Contains(req.Messages[1].Content, quote) || !strings.Contains(req.Messages[1].Content, earlier) ||
			len(req.Tools) != 1 || req.Tools[0].Type != "function" || req.Tools[0].Function.Name != "search_task" {
			t.Errorf("unexpected model request for scoped side chat: %+v", req)
		}
		writePhoneSideChatDelta(w, first)
		select {
		case <-release:
			writePhoneSideChatDelta(w, last)
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
		case <-r.Context().Done():
		}
	})
	thread, err := e.CreateThread("side discussion", "", "")
	if err != nil {
		t.Fatal(err)
	}
	phone := newHostLinkRelay(t, e).phone(t)
	start := Request{ID: "ask", Op: OpSideChat, ThreadID: thread.ID, SideChat: &engine.SideChatInput{
		Question: question, Quote: quote, ProviderID: "side-fixture", Model: "side-only-model",
		History: []engine.SideChatExchange{{Question: "Which record was read?", Answer: earlier}},
	}}
	phone.send(t, start)
	assertDelta := func(text string) {
		t.Helper()
		got := phone.receive(t, func(r Response) bool { return r.ID == "ask" })
		if !got.OK || got.Op != OpSideChatDelta || got.ThreadID != thread.ID || got.SideChatDelta != text || got.Event != nil || got.Seq != 0 {
			t.Fatalf("delta was missing or entered task watch state: %+v", got)
		}
	}
	assertDelta(first)
	// A duplicate raw request cannot dislodge the pending stream. An ordinary
	// RPC still settles while the model waits for its second chunk.
	phone.send(t, start)
	phone.send(t, Request{ID: "other", Op: OpSideChat, ThreadID: thread.ID, SideChat: start.SideChat})
	busy := phone.receive(t, func(r Response) bool { return r.ID == "other" || r.ID == "ask" })
	if busy.ID != "other" || busy.Code != "side_chat_busy" {
		t.Fatalf("pending stream was displaced: %+v", busy)
	}
	got := hostUpdateRPC(t, phone, Request{ID: "open", Op: OpOpen, ThreadID: thread.ID})
	if !got.OK || got.Detail == nil || got.Detail.ProviderID != thread.ProviderID || got.Detail.Model != thread.Model {
		t.Fatalf("ordinary task RPC blocked or changed model selection: %+v", got)
	}
	close(release)
	assertDelta(last)
	got = phone.receive(t, func(r Response) bool { return r.ID == "ask" })
	if !got.OK || got.Op != OpSideChat || got.ThreadID != thread.ID || got.SideChatAnswer != first+last || calls.Load() != 1 {
		t.Fatalf("terminal frame=%+v model calls=%d", got, calls.Load())
	}
	turns, turnErr := e.Store().ListTurns(thread.ID)
	events, eventErr := e.Store().ListEvents(thread.ID, 0, 0)
	followups, queueErr := e.ListFollowups(thread.ID)
	if len(turns) != 0 || len(events) != 0 || len(followups) != 0 || turnErr != nil || eventErr != nil || queueErr != nil {
		t.Fatalf("side chat wrote to the task: turns=%v/%v events=%v/%v queue=%v/%v", turns, turnErr, events, eventErr, followups, queueErr)
	}
	history := hostUpdateRPC(t, phone, Request{ID: "history", Op: OpSideChatHistory, ThreadID: thread.ID})
	if !history.OK || history.Op != OpSideChatHistory || len(history.SideChatExchanges) != 1 ||
		history.SideChatExchanges[0].Question != question || history.SideChatExchanges[0].Answer != first+last {
		t.Fatalf("saved phone side chat=%+v", history)
	}
}

func TestPhoneSideChatHistoryRejectsMissingConversations(t *testing.T) {
	e := sideChatTestModel(t, func(http.ResponseWriter, *http.Request, sideChatModelRequest) {})
	if got := Handle(e, config.RemoteConfig{}, Request{ID: "history", Op: OpSideChatHistory}, "relay", "session"); got.Code != "bad_request" {
		t.Fatalf("history without a thread: %+v", got)
	}
	if got := Handle(e, config.RemoteConfig{}, Request{ID: "history", Op: OpSideChatHistory, ThreadID: "missing"}, "relay", "session"); got.Code != "not_found" {
		t.Fatalf("history for a missing thread: %+v", got)
	}
	thread, err := e.CreateThread("side discussion", "", "")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := e.Store().AppendSideChatExchange(t.Context(), thread.ID, store.SideChatExchange{
			Question: strings.Repeat("q", 200), Answer: strings.Repeat("a", 200),
		}); err != nil {
			t.Fatal(err)
		}
	}
	full := Handle(e, config.RemoteConfig{}, Request{ID: "history", Op: OpSideChatHistory, ThreadID: thread.ID}, "relay", "session")
	if !full.OK || len(full.SideChatExchanges) != 3 {
		t.Fatalf("full history=%+v", full)
	}
	raw, err := json.Marshal(full)
	if err != nil {
		t.Fatal(err)
	}
	prev := maxCatalogFrame
	maxCatalogFrame = len(raw) - 1
	t.Cleanup(func() { maxCatalogFrame = prev })
	got := Handle(e, config.RemoteConfig{}, Request{ID: "history", Op: OpSideChatHistory, ThreadID: thread.ID}, "relay", "session")
	if !got.OK || len(got.SideChatExchanges) == 0 || len(got.SideChatExchanges) >= 3 {
		t.Fatalf("oversized history was not clipped to one frame: %+v", got)
	}
	if got.SideChatExchanges[len(got.SideChatExchanges)-1] != full.SideChatExchanges[len(full.SideChatExchanges)-1] {
		t.Fatalf("clipped history dropped the newest exchange: %+v", got.SideChatExchanges)
	}
	maxCatalogFrame = 1
	got = Handle(e, config.RemoteConfig{}, Request{ID: "history", Op: OpSideChatHistory, ThreadID: thread.ID}, "relay", "session")
	if got.OK || got.Code != "too_large" {
		t.Fatalf("history that cannot fit one frame: %+v", got)
	}
}

func TestPhoneSideChatSealedStreamReplacesProvisionalReply(t *testing.T) {
	const question = "What does the older record establish?"
	const provisional = "I will check the record."
	const first, last = "The record confirms ", "the earlier reading."
	allowLookup := make(chan struct{})
	finish := make(chan struct{})
	var calls atomic.Int32
	e := sideChatTestModel(t, func(w http.ResponseWriter, r *http.Request, req sideChatModelRequest) {
		switch calls.Add(1) {
		case 1:
			writePhoneSideChatDelta(w, provisional)
			select {
			case <-allowLookup:
				_, _ = io.WriteString(w, `data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"lookup","type":"function","function":{"name":"search_task","arguments":"{\"query\":\"earlier reading\"}"}}]},"finish_reason":"tool_calls"}]}`+"\n\ndata: [DONE]\n\n")
			case <-r.Context().Done():
			}
		case 2:
			if len(req.Tools) != 0 || len(req.Messages) < 3 || req.Messages[len(req.Messages)-1].Content != question {
				t.Errorf("the final side question still exposed tools or lost the original question: %+v", req)
			}
			writePhoneSideChatDelta(w, first)
			select {
			case <-finish:
				writePhoneSideChatDelta(w, last)
				_, _ = io.WriteString(w, "data: [DONE]\n\n")
			case <-r.Context().Done():
			}
		default:
			t.Error("side chat made an unexpected extra model request")
			http.Error(w, "unexpected request", http.StatusBadGateway)
		}
	})
	thread, err := e.CreateThread("side discussion", "", "")
	if err != nil {
		t.Fatal(err)
	}
	phone := newHostLinkRelay(t, e).phone(t)
	answerForRequest := func(r Response) bool { return r.ID == "replace-preview" }
	phone.send(t, Request{ID: "replace-preview", Op: OpSideChat, ThreadID: thread.ID, SideChat: &engine.SideChatInput{Question: question}})
	assertDelta := func(text string, replace bool) {
		t.Helper()
		got := phone.receive(t, answerForRequest)
		if !got.OK || got.Op != OpSideChatDelta || got.ThreadID != thread.ID || got.SideChatDelta != text || got.SideChatReplace != replace || got.Seq != 0 {
			t.Fatalf("wanted side delta %q with replace=%t, got %+v", text, replace, got)
		}
	}
	assertDelta(provisional, false)
	close(allowLookup)
	// The final model is still streaming when the provisional preview is replaced.
	assertDelta(first, true)
	close(finish)
	assertDelta(last, false)
	got := phone.receive(t, answerForRequest)
	if !got.OK || got.Op != OpSideChat || got.ThreadID != thread.ID || got.SideChatAnswer != first+last || got.SideChatReplace || calls.Load() != 2 {
		t.Fatalf("terminal frame=%+v model calls=%d", got, calls.Load())
	}
}

func TestPhoneSideChatSealedCancelAndReconnectKeepRequestOwnership(t *testing.T) {
	cancelled := map[string]chan struct{}{"will cancel": make(chan struct{}), "will disconnect": make(chan struct{})}
	var calls atomic.Int32
	e := sideChatTestModel(t, func(w http.ResponseWriter, r *http.Request, req sideChatModelRequest) {
		calls.Add(1)
		if len(req.Messages) != 3 {
			t.Errorf("expected three side chat messages: %+v", req)
			return
		}
		q := req.Messages[2].Content
		writePhoneSideChatDelta(w, q)
		switch q {
		case "will cancel", "will disconnect":
			<-r.Context().Done()
			close(cancelled[q])
		case "private upstream failure":
			_, _ = io.WriteString(w, "data: this is a private upstream detail\n\n")
		default:
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
		}
	})
	thread, err := e.CreateThread("side discussion", "", "")
	if err != nil {
		t.Fatal(err)
	}
	relay := newHostLinkRelay(t, e)
	first, second := relay.phone(t), relay.phone(t)
	ask := func(id, question string) {
		t.Helper()
		first.send(t, Request{ID: id, Op: OpSideChat, ThreadID: thread.ID, SideChat: &engine.SideChatInput{Question: question}})
		got := first.receive(t, func(r Response) bool { return r.ID == id })
		if !got.OK || got.SideChatDelta != question {
			t.Fatalf("start failed: %+v", got)
		}
	}
	cancel := func(phone *hostLinkPhone, callID, tid string) {
		t.Helper()
		got := hostUpdateRPC(t, phone, Request{ID: "cancel-" + callID, Op: OpSideChatCancel, ThreadID: tid, CallID: callID})
		if !got.OK {
			t.Fatalf("cancel ack was not idempotent: %+v", got)
		}
	}
	ask("old", "will cancel")
	cancel(second, "old", thread.ID)
	cancel(first, "old", "wrong-thread")
	cancel(first, "different", thread.ID)
	// Dispatch a new side question on the same sealed link as a receive-loop
	// barrier. A wrong cancellation would settle the original or open the slot.
	busy := hostUpdateRPC(t, first, Request{ID: "barrier", Op: OpSideChat, ThreadID: thread.ID, SideChat: &engine.SideChatInput{Question: "unexpected"}})
	if busy.Code != "side_chat_busy" {
		t.Fatalf("foreign/incorrect cancel released the request: %+v", busy)
	}
	select {
	case <-cancelled["will cancel"]:
		t.Fatal("foreign cancel reached the model")
	default:
	}
	cancel(first, "old", thread.ID)
	got := first.receive(t, func(r Response) bool { return r.ID == "old" })
	if got.OK || got.Op != OpSideChat || got.Code != "side_chat_cancelled" || got.SideChatAnswer != "" {
		t.Fatalf("cancellation must terminate only the side stream: %+v", got)
	}
	waitPhoneSideChat(t, cancelled["will cancel"], "cancellation at the model adapter")

	ask("disconnect", "will disconnect")
	owner := currentHostLink(t, relay.host, first)
	cancel(first, "old", thread.ID)
	// Keep the interrupted exchange in flight until a real socket disconnect
	// and fresh Noise handshake supersede its old pump.
	relay.reconnect(t, first)
	waitHostLinkExit(t, owner)
	waitPhoneSideChat(t, cancelled["will disconnect"], "superseded model request cancellation")
	ask("failed", "private upstream failure")
	got = first.receive(t, func(r Response) bool { return r.ID == "failed" })
	if got.OK || got.Code != "side_chat_unavailable" || strings.Contains(got.Error, "private upstream detail") || got.SideChatAnswer != "" {
		t.Fatalf("failed stream exposed private upstream data or committed an answer: %+v", got)
	}
	ask("fresh", "fresh question")
	got = first.receive(t, func(r Response) bool { return r.ID == "fresh" })
	if !got.OK || got.SideChatAnswer != "fresh question" || calls.Load() != 4 {
		t.Fatalf("reconnect replayed old work, lost the fresh answer or changed protocol: %+v calls=%d", got, calls.Load())
	}
}

// The ask waiter and the streamed tool call are published independently.
// Before taking the baseline, observe both durable events for the same call.
func pausedQuestionRecorded(threadID, turnID string) func(Response) bool {
	var questionID string
	calls := make(map[string]bool)
	return func(r Response) bool {
		event := r.Event
		if event == nil || event.Seq <= 0 || event.ThreadID != threadID || event.TurnID != turnID || event.ToolCallID == "" {
			return false
		}
		switch event.Kind {
		case engine.KindAskReady:
			questionID = event.ToolCallID
		case "tool_call":
			calls[event.ToolCallID] = true
		}
		return calls[questionID]
	}
}

func TestPhoneSideChatWaitsForMatchingQuestionReceiptsInEitherOrder(t *testing.T) {
	ask := EventView{ThreadID: "thread", TurnID: "turn", ToolCallID: "ask", Seq: 1, Kind: engine.KindAskReady}
	call := ask
	call.Kind, call.Seq = "tool_call", 2
	for _, pair := range [][2]EventView{{ask, call}, {call, ask}} {
		match := pausedQuestionRecorded(ask.ThreadID, ask.TurnID)
		if match(Response{}) || match(Response{Event: &pair[0]}) {
			t.Fatal("a single event cannot establish the paused turn baseline")
		}
		for _, change := range []func(*EventView){
			func(e *EventView) { e.Seq = 0 },
			func(e *EventView) { e.ThreadID = "another" },
			func(e *EventView) { e.TurnID = "another" },
			func(e *EventView) { e.ToolCallID = "" },
			func(e *EventView) { e.ToolCallID = "another" },
			func(e *EventView) { e.Kind = "agent_message" },
		} {
			other := pair[1]
			change(&other)
			if match(Response{Event: &other}) {
				t.Fatalf("unrelated or transient event matched: %+v", other)
			}
		}
		if !match(Response{Event: &pair[1]}) {
			t.Fatalf("missing matching question in order %s, %s", pair[0].Kind, pair[1].Kind)
		}
	}
}

func TestPhoneSideChatPreservesThePausedMainTurnAndItsQuestion(t *testing.T) {
	provider.SetMockAskUser(true)
	t.Cleanup(func() { provider.SetMockAskUser(false) })
	e := testEngine(t)
	thread, err := e.CreateThread("task waiting for approval", "", "")
	if err != nil {
		t.Fatal(err)
	}
	phone := newHostLinkRelay(t, e).phone(t)
	phone.watch(t, thread.ID)
	turn, err := e.StartTurn(thread.ID, "Ask for the next step before continuing.")
	if err != nil {
		t.Fatal(err)
	}
	phone.receive(t, pausedQuestionRecorded(thread.ID, turn.ID))
	before, err := e.Store().ListEvents(thread.ID, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	phone.send(t, Request{ID: "side", Op: OpSideChat, ThreadID: thread.ID, SideChat: &engine.SideChatInput{Question: "What is the pending decision?"}})
	got := phone.receive(t, func(r Response) bool { return r.ID == "side" && r.Op != OpSideChatDelta })
	if !got.OK || got.SideChatAnswer == "" {
		t.Fatalf("side chat was blocked behind the pending human question: %+v", got)
	}
	after, eventErr := e.Store().ListEvents(thread.ID, 0, 0)
	turns, turnErr := e.Store().ListTurns(thread.ID)
	queue, queueErr := e.ListFollowups(thread.ID)
	status := e.Status(thread.ID)
	if turnErr != nil || eventErr != nil || queueErr != nil || len(turns) != 1 || turns[0].ID != turn.ID ||
		turns[0].Status != store.TurnRunning || !status.AwaitingAnswer || len(queue) != 0 || !reflect.DeepEqual(before, after) {
		t.Fatalf("side chat altered task/wait: status=%+v turns=%v events=%d/%d followups=%v errors=%v/%v/%v",
			status, turns, len(before), len(after), queue, turnErr, eventErr, queueErr)
	}
}

func TestPhoneSideChatRejectsInvalidUnpairedAndUnauthorizedRequests(t *testing.T) {
	e := testEngine(t)
	thread, err := e.CreateThread("side discussion", "", "")
	if err != nil {
		t.Fatal(err)
	}
	p, replies := catalogPump(t, e)
	valid := &engine.SideChatInput{Question: "What was recorded?"}
	base := Request{ID: "good", Op: OpSideChat, ThreadID: thread.ID, SideChat: valid}
	if got := Handle(e, config.RemoteConfig{}, base, "relay", "session"); got.Code != "link_required" {
		t.Fatalf("side chat admitted without a paired pump: %+v", got)
	}
	if got := Handle(e, config.RemoteConfig{}, Request{Op: OpSideChatCancel}, "relay", "session"); got.Code != "link_required" {
		t.Fatalf("cancel admitted without a paired pump: %+v", got)
	}
	for _, tc := range []struct {
		name, code string
		edit       func(*Request)
	}{
		{"missing ID", "bad_request", func(r *Request) { r.ID = "" }},
		{"wrong version", "bad_version", func(r *Request) { r.V = ProtocolV + 1 }},
		{"missing thread", "bad_request", func(r *Request) { r.ThreadID = "" }},
		{"empty call", "invalid_side_chat", func(r *Request) { r.SideChat = nil }},
		{"empty question", "invalid_side_chat", func(r *Request) { r.SideChat = &engine.SideChatInput{Question: " "} }},
		{"highly escaped frame", "invalid_side_chat", func(r *Request) {
			r.SideChat = &engine.SideChatInput{Question: strings.Repeat("\x00", sealedPlaintextLimit/6+1)}
		}},
		{"missing conversation", "not_found", func(r *Request) { r.ThreadID = "missing" }},
		{"cancel collides with original request", "bad_request", func(r *Request) { r.Op, r.CallID = OpSideChatCancel, r.ID }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := base
			tc.edit(&req)
			dispatchCatalog(p, req)
			if got := takeCatalogReply(t, replies); got.OK || got.Code != tc.code {
				t.Fatalf("invalid request: %+v", got)
			}
		})
	}
	var authorized atomic.Bool
	p.allow = func() (bool, bool) { return authorized.Load(), false }
	dispatchCatalog(p, base)
	if got := takeCatalogReply(t, replies); got.Code != "login_required" {
		t.Fatalf("signed-out request admitted: %+v", got)
	}
	e.BeginRestore()
	authorized.Store(true)
	dispatchCatalog(p, base)
	if got := takeCatalogReply(t, replies); got.Code != "restoring" {
		t.Fatalf("startup gate bypassed: %+v", got)
	}
	authorized.Store(false)
	dispatchCatalog(p, Request{ID: "cancel", Op: OpSideChatCancel, ThreadID: thread.ID, CallID: base.ID})
	if got := takeCatalogReply(t, replies); !got.OK {
		t.Fatalf("restore/sign-out blocked safe cleanup: %+v", got)
	}
	p.Close()
	authorized.Store(true)
	p.startSideChat(base)
	dispatchCatalog(p, Request{ID: "late-cancel", Op: OpSideChatCancel, ThreadID: thread.ID, CallID: base.ID})
	select {
	case got := <-replies:
		t.Fatalf("retired pump replied: %+v", got)
	default:
	}
	if got := p.sideChatResult(base, "", context.DeadlineExceeded); got.Code != "side_chat_timeout" {
		t.Fatalf("deadline was reported as another error: %+v", got)
	}
}

func TestPhoneSideChatRechecksWorkAuthorityDuringStreaming(t *testing.T) {
	proceed, left := make(chan struct{}), make(chan struct{})
	e := sideChatTestModel(t, func(w http.ResponseWriter, r *http.Request, _ sideChatModelRequest) {
		writePhoneSideChatDelta(w, "Initially authorized")
		select {
		case <-proceed:
			writePhoneSideChatDelta(w, "private after authority loss")
		case <-r.Context().Done():
		}
		<-r.Context().Done()
		close(left)
	})
	thread, err := e.CreateThread("side discussion", "", "")
	if err != nil {
		t.Fatal(err)
	}
	p, replies := catalogPump(t, e)
	var calls atomic.Int32
	var ready atomic.Bool
	ready.Store(true)
	p.allow = func() (bool, bool) {
		calls.Add(1)
		return ready.Load(), false
	}
	req := Request{ID: "side", Op: OpSideChat, ThreadID: thread.ID, SideChat: &engine.SideChatInput{Question: "Read the task context."}}
	dispatchCatalog(p, req)
	if got := takeCatalogReply(t, replies); !got.OK || got.SideChatDelta != "Initially authorized" {
		t.Fatalf("initial authorized delta: %+v", got)
	}
	ready.Store(false)
	close(proceed)
	if got := takeCatalogReply(t, replies); got.OK || got.Code != "login_required" || got.SideChatDelta != "" || got.SideChatAnswer != "" {
		t.Fatalf("authority loss exposed a late frame: %+v", got)
	}
	waitPhoneSideChat(t, left, "upstream cancellation after auth loss")

	// A race between dispatcher admission and the worker must also fail
	// closed without invoking a model or publishing an empty success.
	before := calls.Load()
	p.allow = func() (bool, bool) { return calls.Add(1) == before+1, false }
	dispatchCatalog(p, req)
	if got := takeCatalogReply(t, replies); got.OK || got.Code != "login_required" {
		t.Fatalf("authority lost before starting the worker: %+v", got)
	}
}

func TestPhoneSideChatCannotChooseAModelOutsideTheExecutionPolicy(t *testing.T) {
	e := catalogEngine(t, config.Provider{ID: "local-only", Model: "personal", BaseURL: "http://127.0.0.1:1"})
	thread, err := e.CreateThread("side discussion", "", "")
	if err != nil {
		t.Fatal(err)
	}
	mode := config.ProductConfig{Mode: config.ProductModeFOFA}
	if err := e.UpdateConfigForMode(&mode, func(cfg *config.Config) error { cfg.Product = mode; return nil }); err != nil {
		t.Fatal(err)
	}
	p, replies := catalogPump(t, e)
	p.allow = func() (bool, bool) { return true, false }
	dispatchCatalog(p, Request{ID: "side", Op: OpSideChat, ThreadID: thread.ID, SideChat: &engine.SideChatInput{
		Question: "Read the task context.", ProviderID: "local-only", Model: "personal",
	}})
	if got := takeCatalogReply(t, replies); got.OK || got.Code != "custom_models_disabled" {
		t.Fatalf("side chat bypassed current execution policy: %+v", got)
	}
}

func TestPhoneAndPCShareTheIndependentSideChatBudget(t *testing.T) {
	entered := make(chan struct{}, 5)
	release := make(chan struct{})
	e := sideChatTestModel(t, func(w http.ResponseWriter, r *http.Request, req sideChatModelRequest) {
		entered <- struct{}{}
		select {
		case <-release:
			if req.Stream {
				writePhoneSideChatDelta(w, "complete")
				_, _ = io.WriteString(w, "data: [DONE]\n\n")
			} else {
				_, _ = io.WriteString(w, `{"choices":[{"index":0,"message":{"role":"assistant","content":"complete"},"finish_reason":"stop"}]}`)
			}
		case <-r.Context().Done():
		}
	})
	thread, err := e.CreateThread("side discussion", "", "")
	if err != nil {
		t.Fatal(err)
	}
	p, replies := catalogPump(t, e)
	side := engine.SideChatInput{Question: "Read the task context."}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	dispatchCatalog(p, Request{ID: "phone", Op: OpSideChat, ThreadID: thread.ID, SideChat: &side})
	waitPhoneSideChat(t, entered, "phone provider request")
	pcResults := make(chan error, 3)
	for range cap(pcResults) {
		go func() {
			_, err := e.AskSideChat(ctx, thread.ID, side)
			pcResults <- err
		}()
		waitPhoneSideChat(t, entered, "PC provider request")
	}
	another, otherReplies := catalogPump(t, e)
	dispatchCatalog(another, Request{ID: "phone-2", Op: OpSideChat, ThreadID: thread.ID, SideChat: &side})
	if got := takeCatalogReply(t, otherReplies); got.OK || got.Code != "side_chat_busy" {
		t.Fatalf("other link bypassed shared side chat admission: %+v", got)
	}
	close(release)
	for range cap(pcResults) {
		select {
		case err := <-pcResults:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("PC request did not settle")
		}
	}
	if got := takeCatalogReply(t, replies); !got.OK || got.SideChatDelta != "complete" {
		t.Fatalf("side chat lost its stream: %+v", got)
	}
	if got := takeCatalogReply(t, replies); !got.OK || got.SideChatAnswer != "complete" {
		t.Fatalf("side chat lost its answer: %+v", got)
	}
}

func TestPhoneSideChatEscapedMaximumAnswerFitsTheSealedFrame(t *testing.T) {
	// Go JSON escapes this character into six bytes. A decoded-size test
	// alone would omit the transport's worst-case expansion.
	answer := strings.Repeat("<", 8192)
	e := sideChatTestModel(t, func(w http.ResponseWriter, _ *http.Request, _ sideChatModelRequest) {
		writePhoneSideChatDelta(w, answer)
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	})
	thread, err := e.CreateThread("side discussion", "", "")
	if err != nil {
		t.Fatal(err)
	}
	phone := newHostLinkRelay(t, e).phone(t)
	phone.send(t, Request{ID: "maximum", Op: OpSideChat, ThreadID: thread.ID, SideChat: &engine.SideChatInput{Question: "Read the task context."}})
	for _, want := range []string{OpSideChatDelta, OpSideChat} {
		got := phone.receive(t, func(r Response) bool { return r.ID == "maximum" })
		if !got.OK || got.Op != want || got.SideChatDelta+got.SideChatAnswer != answer {
			t.Fatalf("frame %s returned %s with lengths %d/%d and code %s", want, got.Op, len(got.SideChatDelta), len(got.SideChatAnswer), got.Code)
		}
	}
}

func TestPhoneSideChatStopsAProviderWhenAnEncryptedWriteFails(t *testing.T) {
	left := make(chan struct{})
	e := sideChatTestModel(t, func(w http.ResponseWriter, r *http.Request, _ sideChatModelRequest) {
		writePhoneSideChatDelta(w, "read the task context")
		<-r.Context().Done()
		close(left)
	})
	thread, err := e.CreateThread("side discussion", "", "")
	if err != nil {
		t.Fatal(err)
	}
	p, replies := catalogPump(t, e)
	connected := p.send
	p.send = func(raw []byte) error {
		var resp Response
		if err := json.Unmarshal(raw, &resp); err != nil {
			return err
		}
		if resp.Op == OpSideChatDelta {
			return errors.New("test transport write refused")
		}
		return connected(raw)
	}
	dispatchCatalog(p, Request{ID: "side", Op: OpSideChat, ThreadID: thread.ID, SideChat: &engine.SideChatInput{Question: "Read the task context."}})
	if got := takeCatalogReply(t, replies); got.OK || got.Code != "side_chat_cancelled" {
		t.Fatalf("terminal result after write failure: %+v", got)
	}
	waitPhoneSideChat(t, left, "upstream cancellation after a failed encrypted write")
}
