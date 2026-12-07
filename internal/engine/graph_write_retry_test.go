package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
)

func TestGraphRefusalsSuspendOnlyWritesUntilFreshEvidence(t *testing.T) {
	const malformedWrite = `{"links":[true]}`
	e, requests := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, request scheduleCompletionRequest) {
		if offered := requestHasTool(request, ToolUpdateGraph); offered != (step < 4 || step >= 8) {
			t.Errorf("request %d offered graph write=%v", step, offered)
		}
		if !requestHasTool(request, ToolReadGraph) || !requestHasTool(request, "exec") {
			t.Errorf("request %d lost graph reading or business work", step)
		}
		switch step {
		case 1:
			panelAdmissionCall(w, request, "earlier-source", "exec", `{"command":"printf 'The Lantern bulletin is available.'"}`)
		case 2:
			panelAdmissionCall(w, request, "bad-graph-1", ToolUpdateGraph, malformedWrite)
		case 3:
			if receipt := scriptedToolReceipt(request, "bad-graph-1"); !strings.Contains(receipt, `"ok":false`) || strings.Contains(receipt, graphWritePausedCode) {
				t.Errorf("first rejection should allow repair: %s", receipt)
			}
			panelAdmissionCall(w, request, "bad-graph-2", ToolUpdateGraph, malformedWrite)
		case 4:
			if receipt := scriptedToolReceipt(request, "bad-graph-2"); !strings.Contains(receipt, graphWritePausedCode) || !strings.Contains(receipt, "invalid") {
				t.Errorf("second rejection lost its validation detail or pause: %s", receipt)
			}
			panelAdmissionCall(w, request, "review-graph", ToolReadGraph, `{"sources":true}`)
		case 5:
			panelAdmissionCall(w, request, "guessed-write", ToolUpdateGraph, `{"todos":[{"title":"Unverified task"}]}`)
		case 6:
			if receipt := scriptedToolReceipt(request, "guessed-write"); !strings.Contains(receipt, graphWritePausedCode) {
				t.Errorf("guessed call bypassed the write guard: %s", receipt)
			}
			panelAdmissionCall(w, request, "same-source", "exec", `{"command":"printf 'The Lantern bulletin is available.'"}`)
		case 7:
			panelAdmissionCall(w, request, "new-source", "exec", `{"command":"printf 'Cedar issued the revised equipment list.'"}`)
		case 8:
			var result map[string]json.RawMessage
			if err := json.Unmarshal([]byte(scriptedToolReceipt(request, "new-source")), &result); err != nil || len(result[graphSourceRefField]) == 0 {
				t.Errorf("fresh business result lacks a source receipt: %v", err)
				writeContextFlowReply(w, request.Stream, map[string]any{"content": "Missing source."}, "stop")
				return
			}
			args := fmt.Sprintf(`{"subjects":[{"kind":"company","attrs":{"name":"Cedar"},"citations":[{"source_ref":%s,"quote":%q}]}],"links":[]}`, result[graphSourceRefField], `"stdout":"Cedar issued the revised equipment list."`)
			panelAdmissionCall(w, request, "new-graph", ToolUpdateGraph, args)
		case 9:
			if receipt := scriptedToolReceipt(request, "new-graph"); !strings.Contains(receipt, `"ok":true`) {
				t.Errorf("write with fresh evidence was not committed: %s", receipt)
			}
			writeContextFlowReply(w, request.Stream, map[string]any{"content": "Checked the revised list."}, "stop")
		default:
			t.Errorf("unexpected model request %d", step)
			writeContextFlowReply(w, request.Stream, map[string]any{"content": "Unexpected request."}, "stop")
		}
	})
	e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false
	thread, err := e.CreateThread("Equipment list verification", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := e.StartTurn(thread.ID, "Confirm which bulletin is available and who issued the revised list.")
	if err != nil {
		t.Fatal(err)
	}
	got := waitForTurn(t, e, turn.ID)
	waitSettled(t, e, thread.ID)
	if got.Status != store.TurnDone || got.Final != "Checked the revised list." || len(requests.snapshot()) != 9 {
		t.Fatalf("turn=%+v model requests=%d", got, len(requests.snapshot()))
	}

	view, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{})
	if err != nil || len(view.Subjects) != 1 || view.Subjects[0].Name != "Cedar" || len(view.Todos) != 0 {
		t.Fatalf("expected only the supported write: graph=%+v err=%v", view, err)
	}
	events, err := e.store.ListTurnEvents(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.ToolCallID == "bad-graph-2" && event.Kind == "tool_result" {
			if event.GraphWrite || !strings.Contains(event.Text, graphWritePausedCode) || !strings.Contains(event.Text, "invalid") {
				t.Fatalf("stored rejection lost its reason: %+v", event)
			}
			return
		}
	}
	t.Fatal("the repeated graph rejection is missing from Trace")
}

// A nonconverging graph repair leaves the ordinary answer available. Only a
// successful tool write may change the graph revision, and a new turn may
// attempt its own writes regardless of the previous turn's refusals.
func TestGraphWriteBudgetStillAllowsAnswerAndFreshTurn(t *testing.T) {
	e, requests := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, request scheduleCompletionRequest) {
		if offered := requestHasTool(request, ToolUpdateGraph); offered != (step != maxGraphRefusals+1) {
			t.Errorf("request %d offered graph write=%v", step, offered)
		}
		switch {
		case step <= maxGraphRefusals:
			id := fmt.Sprintf("shape-%d", step)
			args := fmt.Sprintf(`{"shape_%d":true}`, step)
			panelAdmissionCall(w, request, id, ToolUpdateGraph, args)
		case step == maxGraphRefusals+1:
			receipt := scriptedToolReceipt(request, fmt.Sprintf("shape-%d", maxGraphRefusals))
			if !strings.Contains(receipt, graphWritePausedCode) || !strings.Contains(receipt, "unknown field") {
				t.Errorf("final refusal lost its graph diagnosis: %s", receipt)
			}
			writeContextFlowReply(w, request.Stream, map[string]any{"content": "The inspection is complete."}, "stop")
		default:
			writeContextFlowReply(w, request.Stream, map[string]any{"content": "A fresh inspection is complete."}, "stop")
		}
	})
	e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false
	thread, err := e.CreateThread("Sequential equipment inspections", "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"The inspection is complete.", "A fresh inspection is complete."} {
		turn, err := e.StartTurn(thread.ID, "Confirm the equipment inspection is complete.")
		if err != nil {
			t.Fatal(err)
		}
		got := waitForTurn(t, e, turn.ID)
		waitSettled(t, e, thread.ID)
		if got.Status != store.TurnDone || got.Final != want {
			t.Fatalf("turn=%+v want final=%q", got, want)
		}
	}
	if len(requests.snapshot()) != maxGraphRefusals+2 {
		t.Fatalf("extra repair requests after suspension: %d", len(requests.snapshot()))
	}
	view, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{})
	if err != nil || view.Revision != 0 {
		t.Fatalf("refusals committed a graph revision: graph=%+v err=%v", view, err)
	}
}

// A long turn can issue fresh business calls between every failed graph write.
// Those receipts should allow another input, but cannot erase its refusal cap.
func TestGraphWriteRefusalCapAlsoCountsAcrossNewToolResults(t *testing.T) {
	const pauseRequest = 2*maxGraphRefusals + 1
	e, requests := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, request scheduleCompletionRequest) {
		if offered := requestHasTool(request, ToolUpdateGraph); offered != (step != pauseRequest) {
			t.Errorf("request %d offered graph writes=%v", step, offered)
		}
		switch {
		case step < pauseRequest && step%2 == 1:
			panelAdmissionCall(w, request, fmt.Sprintf("observation-%d", step), "exec", fmt.Sprintf(`{"command":"printf 'Inspected device %d.'"}`, step))
		case step < pauseRequest:
			panelAdmissionCall(w, request, fmt.Sprintf("bad-write-%d", step), ToolUpdateGraph, fmt.Sprintf(`{"wrong_field_%d":true}`, step))
		case step == pauseRequest:
			if receipt := scriptedToolReceipt(request, fmt.Sprintf("bad-write-%d", step-1)); !strings.Contains(receipt, graphWritePausedCode) {
				t.Errorf("last refusal did not pause writes: %s", receipt)
			}
			panelAdmissionCall(w, request, "new-observation-after-pause", "exec", `{"command":"printf 'Inspected the remaining device.'"}`)
		default:
			writeContextFlowReply(w, request.Stream, map[string]any{"content": "Inspection complete."}, "stop")
		}
	})
	e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false
	thread, err := e.CreateThread("Device inspection", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := e.StartTurn(thread.ID, "Inspect the devices.")
	if err != nil {
		t.Fatal(err)
	}
	got := waitForTurn(t, e, turn.ID)
	waitSettled(t, e, thread.ID)
	if got.Status != store.TurnDone || len(requests.snapshot()) != pauseRequest+1 {
		t.Fatalf("turn status=%s error=%q requests=%d", got.Status, got.Error, len(requests.snapshot()))
	}
}

func TestGraphRetryPreservesNonValidationOutcomes(t *testing.T) {
	g := &graphWriteRetry{}
	upstream := errors.New("storage unavailable")
	calls := 0
	execute, err := g.WrapInvokableToolCall(t.Context(), func(context.Context, string, ...tool.Option) (string, error) {
		calls++
		return "", upstream
	}, &adk.ToolContext{Name: ToolUpdateGraph})
	if err != nil {
		t.Fatal(err)
	}
	canceled, stop := context.WithCancelCause(t.Context())
	stop(errors.New("turn stopped"))
	if _, err := execute(canceled, "{}"); !errors.Is(err, context.Cause(canceled)) || calls != 0 {
		t.Fatalf("canceled write reached the store: calls=%d err=%v", calls, err)
	}
	if _, err := execute(t.Context(), "{}"); !errors.Is(err, upstream) || calls != 1 || g.refused != 0 {
		t.Fatalf("storage failure was turned into graph feedback: calls=%d refusals=%d err=%v", calls, g.refused, err)
	}
	for _, receipt := range []string{`{}`, `{"ok":false,"code":"tool_switched_off"}`} {
		if got := g.observeWriteResult(receipt); got != receipt || g.refused != 0 {
			t.Fatalf("unrelated result was counted: result=%s refusals=%d", got, g.refused)
		}
	}
	g.observeWriteResult(askToolFailure("unsupported observation"))
	if replay := `{"ok":true,"replayed":true}`; g.observeWriteResult(replay) != replay || g.refused != 1 {
		t.Fatal("a replayed graph receipt reset the refusal limit")
	}
}

func TestGraphRetryDoesNotTreatRestoredHistoryAsNewEvidence(t *testing.T) {
	g := &graphWriteRetry{}
	state := &adk.ChatModelAgentState{Messages: []*schema.Message{
		schema.ToolMessage("Recorded source.", "old-source"),
	}}
	canceled, stop := context.WithCancel(t.Context())
	stop()
	if _, got, err := g.BeforeModelRewriteState(canceled, state, nil); got != state || err != nil || g.seen != nil {
		t.Fatalf("canceled model state changed: state=%+v err=%v", got, err)
	}
	if _, _, err := g.BeforeModelRewriteState(t.Context(), state, nil); err != nil {
		t.Fatal(err)
	}
	g.observeWriteResult(askToolFailure("unsupported observation"))
	g.observeWriteResult(askToolFailure("unsupported observation"))
	state.Messages[0] = schema.ToolMessage("Recorded source.", "repeat-source")
	if _, got, err := g.BeforeModelRewriteState(t.Context(), state, nil); got != state || err != nil || !g.paused {
		t.Fatalf("old evidence reopened graph writes: state=%+v err=%v paused=%v", got, err, g.paused)
	}
}
