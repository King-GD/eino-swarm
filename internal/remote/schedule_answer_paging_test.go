package remote

import (
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestPhoneEarlierKeepsVisibleRetryNoticesAndSkipsInvisiblePayloads(t *testing.T) {
	for _, tc := range []struct {
		name string
		text string
		want bool
	}{
		{"workers_uncollected", `{"reason":"workers_uncollected"}`, true},
		{"scheduled_tool_prose", `{"reason":"scheduled_tool_prose"}`, true},
		{"schedule_claim_unverified", `{"reason":"schedule_claim_unverified"}`, true},
		{"context_overflow", `{"reason":"context_overflow"}`, true},
		{"invalid_tool_json", `{"reason":"invalid_tool_json"}`, true},
		{"rate_limited", `{"reason":"rate_limited"}`, true},
		{"model_unavailable", `{"reason":"model_unavailable"}`, true},
		{"model_response_invalid", `{"reason":"model_response_invalid"}`, true},
		{"model_transport", `{"reason":"model_transport"}`, true},
		{"model_idle", `{"reason":"model_idle"}`, true},
		{"unknown", `{"reason":"future_reason"}`, false},
		{"missing", `{"attempt":1}`, false},
		{"malformed", `{"reason":`, false},
		{"wrong_type", `{"reason":5}`, false},
		{"null", `null`, false},
		{"ordinary_text", "legacy retry envelope", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := testEngine(t)
			th, err := e.CreateThread("", "", "")
			if err != nil {
				t.Fatal(err)
			}
			// The newest Earlier page has only a retry notice and an orphaned
			// tool result. Returning older text loses a visible correction; an
			// invisible retry must instead keep walking to that older text.
			for _, ev := range []store.Event{
				{ThreadID: th.ID, Kind: "agent_message", AgentID: "manager", Text: "earlier answer"},
				{ThreadID: th.ID, Kind: "model_retry", AgentID: "manager", Text: tc.text},
				{ThreadID: th.ID, Kind: "tool_result", AgentID: "manager", Text: `{"ok":false}`, ToolCallID: "hidden"},
				{ThreadID: th.ID, Kind: "user_message", Text: "later task"},
			} {
				if err := e.Store().AppendEvent(&ev); err != nil {
					t.Fatal(err)
				}
			}
			response := Handle(e, config.RemoteConfig{WatchEvents: 2}, Request{ID: "earlier", Op: OpLog, ThreadID: th.ID, Before: 4}, "relay", "session")
			if !response.OK {
				t.Fatalf("Earlier request failed: %+v", response)
			}
			if tc.want {
				if len(response.Events) != 2 || response.Events[0].Kind != "model_retry" || response.Events[0].Text != tc.text || response.Seq != 2 || !response.More {
					t.Fatalf("Earlier skipped the visible retry notice: %+v", response)
				}
			} else if len(response.Events) != 1 || response.Events[0].Text != "earlier answer" || response.Seq != 1 || response.More {
				t.Fatalf("Earlier stopped on invisible retry payload: %+v", response)
			}
		})
	}
}

func TestPhoneEarlierSkipsTraceOnlyAnswerChecks(t *testing.T) {
	for _, tc := range []struct {
		name    string
		text    string
		visible bool
	}{
		{"invalid response", `{"scope":"schedule_answer","candidate_id":"answer","code":"classification_invalid","detail":"scope_quote","wait_ms":5000}`, false},
		{"invalid budget", `{"scope":"schedule_answer","candidate_id":"answer","code":"classification_deferred","detail":"invalid","wait_ms":0}`, false},
		{"security guard block", `{"scope":"schedule_answer","candidate_id":"answer","code":"classification_deferred","detail":"security_guard","wait_ms":0}`, false},
		{"forbidden block", `{"scope":"schedule_answer","candidate_id":"answer","code":"classification_deferred","detail":"forbidden","wait_ms":0}`, false},
		{"content filter block", `{"scope":"schedule_answer","candidate_id":"answer","code":"classification_deferred","detail":"content_filter","wait_ms":0}`, false},
		{"legacy invalid deferral", `{"candidate_id":"answer","code":"classification_deferred","last_failure":{"code":"classification_invalid"},"wait_ms":0}`, false},
		{"request failure", `{"scope":"schedule_answer","code":"classification_unavailable","wait_ms":5000}`, true},
		{"total attempt budget", `{"scope":"schedule_answer","code":"classification_deferred","detail":"attempts","last_failure":{"code":"classification_invalid"},"wait_ms":0}`, true},
		{"origin wait", `{"scope":"origin","wait_ms":5000}`, true},
		{"malformed", `{"scope":`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := testEngine(t)
			th, err := e.CreateThread("", "", "")
			if err != nil {
				t.Fatal(err)
			}
			for _, ev := range []store.Event{
				{ThreadID: th.ID, Kind: "agent_message", Text: "earlier answer"},
				{ThreadID: th.ID, Kind: "model_backoff", Text: tc.text},
				{ThreadID: th.ID, Kind: "tool_result", ToolCallID: "hidden", Text: `{"ok":false}`},
				{ThreadID: th.ID, Kind: "user_message", Text: "later task"},
			} {
				if err := e.Store().AppendEvent(&ev); err != nil {
					t.Fatal(err)
				}
			}
			response := Handle(e, config.RemoteConfig{WatchEvents: 2}, Request{ID: "earlier", Op: OpLog, ThreadID: th.ID, Before: 4}, "relay", "session")
			if tc.visible {
				if !response.OK || len(response.Events) != 2 || response.Events[0].Text != tc.text || response.Seq != 2 || !response.More {
					t.Fatalf("Earlier skipped the visible retry: %+v", response)
				}
			} else if !response.OK || len(response.Events) != 1 || response.Events[0].Text != "earlier answer" || response.Seq != 1 || response.More {
				t.Fatalf("Earlier stopped on an invisible answer check: %+v", response)
			}
			compact := Handle(e, config.RemoteConfig{WatchEvents: 2}, Request{ID: "compact", Op: OpLog, ThreadID: th.ID, Before: 4, CompactHistory: true}, "relay", "session")
			hasBackoff := false
			for _, ev := range compact.Events {
				hasBackoff = hasBackoff || ev.Kind == "model_backoff"
			}
			if !compact.OK || hasBackoff != tc.visible || compact.FocusSeq != 1 {
				t.Fatalf("compact history disagrees on backoff visibility: %+v", compact)
			}
		})
	}
}
