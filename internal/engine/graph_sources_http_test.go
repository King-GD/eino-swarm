package engine

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// The trace had several same-name tool receipts with long provider IDs, a
// sources read carrying limit, and a two-subject write. Keep that shape using
// offline results, and require the first write itself to commit.
func TestGraphTraceSourcesCommitOnTheFirstWrite(t *testing.T) {
	for _, encoding := range []string{"ordinary object", "provider encoded tail"} {
		t.Run(encoding, func(t *testing.T) {
			testGraphTraceSourcesCommitOnTheFirstWrite(t, encoding == "provider encoded tail")
		})
	}
}

func testGraphTraceSourcesCommitOnTheFirstWrite(t *testing.T, encodedTail bool) {
	const idPrefix = "provider-call-0123456789abcdef01234567-"
	jsonRefPrefix := fmt.Sprintf(`{%q:`, graphSourceRefField)
	annotated := func(result string) bool {
		return strings.HasPrefix(result, graphSourceRefHeader) || strings.HasPrefix(result, jsonRefPrefix)
	}
	calls := []struct{ name, result string }{
		{"earlier", "earlier observation"},
		{"unrelated", "unrelated observation"},
		{"address", "observed address 192.0.2.17"},
		{"hostname", "example.test has address 192.0.2.17"},
		{"later1", "first later observation"},
		{"later2", "second later observation"},
		{"later3", "third later observation"},
		{"later4", "fourth later observation"},
	}
	e, requests := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, request scheduleCompletionRequest) {
		switch step {
		case 1:
			parallel := make([]any, 0, len(calls))
			for index, call := range calls {
				parallel = append(parallel, map[string]any{
					"index": index, "id": idPrefix + call.name, "type": "function",
					"function": map[string]any{"name": "exec", "arguments": fmt.Sprintf(`{"command":"printf '%s'"}`, call.result)},
				})
			}
			writeContextFlowReply(w, request.Stream, map[string]any{"tool_calls": parallel}, "tool_calls")
		case 2:
			hinted := 0
			for _, message := range request.Messages {
				if message != nil && message.Role == "tool" && annotated(message.Content) {
					hinted++
				}
			}
			if hinted != len(calls) {
				t.Errorf("model received %d annotated results, want %d before its first graph call", hinted, len(calls))
			}
			panelAdmissionCall(w, request, "select-sources", ToolReadGraph, `{"limit":30,"sources":true}`)
		case 3:
			receipt := scriptedToolReceipt(request, "select-sources")
			type sourceChoice struct {
				Ref     int64  `json:"ref"`
				Tool    string `json:"tool"`
				CallSeq int64  `json:"call_seq"`
			}
			var menu struct {
				Sources []sourceChoice `json:"sources"`
			}
			if err := json.Unmarshal([]byte(receipt), &menu); err != nil || len(menu.Sources) != len(calls) ||
				strings.Contains(receipt, idPrefix) || strings.Contains(receipt, "observation") ||
				strings.Contains(receipt, "192.0.2.17") || strings.Contains(receipt, "example.test") {
				t.Errorf("source selection should expose refs without provider IDs or output: %s (err=%v)", receipt, err)
				writeContextFlowReply(w, request.Stream, map[string]any{"content": "Graph fixture could not select evidence."}, "stop")
				return
			}
			for _, source := range menu.Sources {
				if source.CallSeq <= 0 || source.Ref <= source.CallSeq || source.Tool != "exec" {
					t.Errorf("unusable source: %+v", source)
				}
			}
			// Identify the two cited exec calls by invocation order. Parallel
			// results can finish in any order, even for identical tool names.
			slices.SortFunc(menu.Sources, func(a, b sourceChoice) int { return cmp.Compare(a.CallSeq, b.CallSeq) })
			var hostnamePassage string
			for i, call := range calls {
				result := scriptedToolReceipt(request, idPrefix+call.name)
				ref := menu.Sources[i].Ref
				textHeader := fmt.Sprintf("%s%d\n\n", graphSourceRefHeader, ref)
				jsonHeader := fmt.Sprintf("%s%d,", jsonRefPrefix, ref)
				if (!strings.HasPrefix(result, textHeader) && !strings.HasPrefix(result, jsonHeader)) || !strings.Contains(result, call.result) {
					t.Errorf("result %q lost its exact ref or tool output", call.name)
				}
				if call.name == "hostname" {
					var offered struct {
						Passages []store.GraphCitationPassage `json:"__zwai_graph_passages"`
					}
					if err := json.Unmarshal([]byte(result), &offered); err != nil {
						t.Errorf("model result with passages lost its JSON shape: %v", err)
					}
					for _, passage := range offered.Passages {
						if strings.HasPrefix(passage.ID, fmt.Sprintf("%d:p_", ref)) && passage.Label == "stdout" && passage.Text == fmt.Sprintf("%q", call.result) {
							hostnamePassage = passage.ID
						}
					}
					if hostnamePassage == "" {
						t.Error("model request omitted a verified matching passage")
					}
				}
			}
			subjects := fmt.Sprintf(`[
				{"ref":"address","kind":"address","attrs":{"address":"192.0.2.17"},"status":"confirmed","citations":[{"source_ref":%d,"quote":%q}]},
				{"ref":"hostname","kind":"domain","attrs":{"domain":"example.test"},"status":"confirmed","citations":[{"passage":%q}]}
			]`, menu.Sources[2].Ref, fmt.Sprintf(`"stdout":%q`, calls[2].result),
				hostnamePassage)
			links := fmt.Sprintf(`[{"from":"hostname","to":"address","rel":"has-address","citations":[{"passage":%q,"quote":%q}]}]`,
				hostnamePassage, calls[3].result)
			args := `{"links":` + links + `,"subjects":` + subjects + `}`
			if encodedTail {
				// The provider put the remainder of the object into the first
				// array's value. The real model adapter initially refused it.
				links = strings.Replace(links, `"citations":`, `"description":"Observed hostname mapping","citations":`, 1)
				raw, err := json.Marshal(map[string]string{"links": links + `,"subjects":` + subjects + `}`})
				if err != nil {
					t.Error(err)
				}
				args = string(raw)
			}
			panelAdmissionCall(w, request, "first-graph-write", ToolUpdateGraph, args)
		case 4:
			receipt := scriptedToolReceipt(request, "first-graph-write")
			if !strings.Contains(receipt, `"ok":true`) || !strings.Contains(receipt, `"revision":1`) ||
				strings.Contains(receipt, `"normalized_arguments":true`) != encodedTail {
				t.Errorf("the first graph write did not commit: %s", receipt)
			}
			writeContextFlowReply(w, request.Stream, map[string]any{"content": "Recorded."}, "stop")
		default:
			t.Errorf("unexpected model request %d", step)
			writeContextFlowReply(w, request.Stream, map[string]any{"content": "Unexpected request."}, "stop")
		}
	})
	e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false
	thread, err := e.CreateThread("Graph source fixture", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := e.StartTurn(thread.ID, "Record the observed relationship.")
	if err != nil {
		t.Fatal(err)
	}
	got := waitForTurn(t, e, turn.ID)
	waitSettled(t, e, thread.ID)
	if got.Status != store.TurnDone || got.Final != "Recorded." || len(requests.snapshot()) != 4 {
		t.Fatalf("status=%s final=%q requests=%d err=%s", got.Status, got.Final, len(requests.snapshot()), got.Error)
	}
	view, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{})
	if err != nil || view.Revision != 1 || len(view.Subjects) != 2 || len(view.Links) != 1 {
		t.Fatalf("expected one committed batch with two subjects and their link: %+v err=%v", view, err)
	}
	if !slices.ContainsFunc(view.Subjects, func(subject store.GraphSubject) bool {
		return subject.Kind == "ip" && subject.Name == "192.0.2.17"
	}) {
		t.Errorf("the literal IP landed under the wrong subject kind: %+v", view.Subjects)
	}
	events, err := e.store.ListTurnEvents(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	writes := 0
	receipts := make(map[string]int64)
	var hostnameEvidence string
	for _, ev := range events {
		if ev.Kind == "tool_result" && strings.HasPrefix(ev.ToolCallID, idPrefix) {
			if annotated(ev.Text) {
				t.Error("a model-only source ref leaked into a durable tool event")
			}
			receipts[strings.TrimPrefix(ev.ToolCallID, idPrefix)] = ev.Seq
			if ev.ToolCallID == idPrefix+"hostname" {
				hostnameEvidence = ev.Text
			}
		}
		if ev.Kind == "tool_call" && strings.HasPrefix(ev.Text, ToolUpdateGraph+"(") {
			writes++
			if strings.Contains(ev.Text, `"quote"`) {
				t.Error("the graph tool payload persisted the cited text")
			}
		}
	}
	messages, err := e.store.ListMessages(thread.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, message := range messages {
		if message.Role == "tool" && annotated(message.Content) {
			t.Error("a model-only source ref leaked into a durable transcript")
		}
	}
	if writes != 1 || len(receipts) != len(calls) {
		t.Fatalf("graph writes=%d evidence receipts=%v", writes, receipts)
	}
	for _, subject := range view.Subjects {
		want := receipts["hostname"]
		if subject.Kind == "ip" {
			want = receipts["address"]
		}
		if len(subject.Evidence) != 1 || subject.Evidence[0].Seq != want || subject.Evidence[0].TurnID != turn.ID ||
			subject.Evidence[0].ThreadID != thread.ID || subject.Evidence[0].Span == nil {
			t.Errorf("%s cited %+v, want only its exact passage in event %d", subject.Kind, subject.Evidence, want)
		} else if subject.Kind == "domain" {
			span := subject.Evidence[0].Span
			if span.Start < 0 || span.End > len(hostnameEvidence) || span.End <= span.Start || hostnameEvidence[span.Start:span.End] != fmt.Sprintf("%q", calls[3].result) {
				t.Errorf("passage-only citation did not bind the exact source bytes: %+v", span)
			}
		}
	}
	if encodedTail && view.Links[0].Attrs["detail"] != "Observed hostname mapping" {
		t.Fatal("the recovered relationship lost its original detail")
	}
	if evidence := view.Links[0].Evidence; len(evidence) != 1 || evidence[0].Seq != receipts["hostname"] || evidence[0].Span == nil {
		t.Errorf("link inherited the batch's evidence: %+v", evidence)
	}
}
