package engine

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/memory"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// The query tool reports a refusal inside successful JSON transport. A
// reviewer must still be able to learn from a later successful lookup.
func TestReviewRepairsARejectedQueryCitationWithoutTeachingTheRefusal(t *testing.T) {
	const fact = "This project keeps the original file after import."
	var denied, verified reviewCitation
	e, fixture := newReviewProtocolEngine(t, func(n int) (string, []reviewOperation) {
		op := reviewOperation{Target: memory.ToolMemory, Action: "add", Content: fact, Evidence: []reviewCitation{verified}}
		if n == 1 {
			op.Content = "Original records cannot be read in this project."
			op.Evidence = []reviewCitation{denied}
		}
		return "", []reviewOperation{op}
	})
	th, turn, pc := qualityReviewTurn(t, e, store.TurnDone, []store.Event{{Kind: KindUser, Text: "Check the current policy."}})
	if err := e.store.AppendMessages(th.ID, turn.ID, []store.Message{{Role: "user", Source: store.MessageSourceHuman, Content: fact}}); err != nil {
		t.Fatal(err)
	}
	tools, err := e.conversationTools(t.Context(), th)
	if err != nil {
		t.Fatal(err)
	}
	var query *historyQueryTool
	for _, tool := range tools.Tools {
		if h, ok := tool.(*historyQueryTool); ok {
			query = h
		}
	}
	if query == nil {
		t.Fatal("query tool missing")
	}
	run := func(key, args string, want bool) reviewCitation {
		t.Helper()
		emit := func(kind, body string) int64 {
			event := &store.Event{AgentID: "manager", ThreadID: th.ID, TurnID: turn.ID, ToolCallID: key, Kind: kind, Text: body}
			if err := e.store.AppendEvent(event); err != nil {
				t.Fatal(err)
			}
			return event.Seq
		}
		emit(swarm.NotifyToolCall.String(), ToolQueryHistory+"("+args+")")
		raw, err := query.InvokableRun(withHistoryReadOwner(t.Context(), th.ID, turn.ID), args)
		var response struct {
			OK    bool
			Error struct{ Code string }
		}
		if err != nil || json.Unmarshal([]byte(raw), &response) != nil || response.OK != want {
			t.Fatalf("query result %.300s %v", raw, err)
		}
		quote := response.Error.Code
		if want {
			quote = fact
		}
		if quote == "" || !strings.Contains(raw, quote) {
			t.Fatal("missing reference")
		}
		return reviewCitation{Seq: emit(swarm.NotifyToolResult.String(), raw), Quote: quote}
	}
	denied = run("catalog", `{"sql":"SELECT name FROM sqlite_master"}`, false)
	verified = run("current", `{"sql":"SELECT content FROM messages WHERE role='user'"}`, true)
	e.scheduleReview(th.ID, turn, store.TurnDone, pc, "Checked.")
	settleReviewProtocol(t, e)
	out := decodeReview(t, waitForReview(t, e, turn.ID))
	snap, err := pc.memory.Read()
	requests := fixture.snapshot()
	if err != nil || !slices.Equal(snap.Entries, []string{fact}) || len(requests) != 2 || out.Err != "" ||
		len(out.Refused) != 1 || out.Refused[0].Code != "evidence" || len(out.Evidence) != 1 || !slices.Equal(out.Evidence[0].Sources, []int64{verified.Seq}) {
		t.Fatalf("requests=%d notes=%v source=%+v refused=%+v err=%s %v", len(requests), snap.Entries, out.Evidence, out.Refused, out.Err, err)
	}
	initial := reviewProtocolUserInput(t, requests[0])
	if strings.Count(initial, "[diagnostic only, do not cite] tool: ") != 1 ||
		!strings.Contains(initial, denied.Quote) || !strings.Contains(string(requests[1]), "source_unavailable") {
		t.Fatal("lost diagnostic context or correction")
	}
}

func TestReviewAndProjectDistillationRejectUnfinishedReceiptsBeforeClipping(t *testing.T) {
	for _, tc := range []struct {
		body    string
		allowed bool
	}{
		{`{"ok":false,"text":"not applied"}`, false},
		{`{"success":false,"status":409}`, false},
		{`{"isError":true,"text":"not applied"}`, false},
		{`{"status":"in_progress","text":"not finished"}`, false},
		{`{"failed":true,"text":"not applied"}`, false},
		{`{"exit_code":7,"stdout":"partial"}`, false},
		{`{"error":{"message":"unavailable"}}`, false},
		{`{"text":"` + strings.Repeat("observed ", 600) + `","ok":false}`, false},
		{`{"ok":true,"rows":[{"success":false}],"error":null}`, true},
		{`{"exit_code":0,"success":true,"stdout":"verified"}`, true},
		{"The original quote includes \"ok\":false.", true},
	} {
		events := []store.Event{
			{Seq: 1, Kind: "tool_call", AgentID: "reader", ToolCallID: "one", Text: "inspect({})"},
			{Seq: 2, Kind: "tool_result", AgentID: "reader", ToolCallID: "one", Text: tc.body},
		}
		input := selectReviewInput(events, "", "")
		_, ok := reviewEvidenceSources(events, input.Events)[2]
		if ok != tc.allowed {
			t.Errorf("review admitted %v for %.100s", ok, tc.body)
		}
		selected := selectDistillationSources([]store.DistillationTurn{{Turn: store.Turn{Status: store.TurnDone}, Events: events}}, false)
		if (len(selected.memory) > 0) != tc.allowed || (len(selected.sources) > 0) != tc.allowed {
			t.Errorf("distillation accepted %d for %.100s", len(selected.memory), tc.body)
		}
	}
}
