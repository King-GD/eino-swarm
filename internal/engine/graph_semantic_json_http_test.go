package engine

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestGraphSemanticProviderAcceptsOneObjectAndRejectsAmbiguousEnvelopes(t *testing.T) {
	const secret = "response_marker_must_not_enter_trace"
	const quote = "The desk needs a follow-up."
	const object = `{"proposals":[{"source":%[1]d,"todos":[{"title":"Follow up","citations":[{"source_ref":%[1]d,"quote":"` + quote + `"}]}]}]}`
	for _, tc := range []struct {
		name, body, reason string
	}{
		{"plain", object, ""},
		{"uppercase fence", "```JSON\n" + object + "\n```", ""},
		{"neutral CRLF fence", "```\r\n" + object + "\r\n```", ""},
		{"compact single fence", "```json" + object + "```", ""},
		{"optional wrappers", "\ufeff <think>One response.</think>\n```json\n{\"result\":" + object + "}\n```", ""},
		{"extra wrapper member", `{"result":` + object + `,"` + secret + `":true}`, "invalid_result_wrapper"},
		{"deep wrapper", `{"result":{"result":` + object + `}}`, "unknown_field"},
		{"prefix prose", secret + ": " + object, "expected_object"},
		{"trailing prose", object + " " + secret, "trailing_content"},
		{"multiple objects", object + " " + object, "trailing_content"},
		{"multiple fenced objects", "```json\n" + object + "\n```\n```json\n" + object + "\n```", "trailing_content"},
		{"unterminated fence", "```json\n" + object, "invalid_fence"},
		{"unsupported fence language", "```javascript\n" + object + "\n```", "invalid_fence"},
		{"nested reasoning", "<think>draft<think>" + secret + "</think></think>" + object, "invalid_reasoning_wrapper"},
		{"unclosed reasoning", "<think>" + secret, "invalid_reasoning_wrapper"},
		{"duplicate root", `{"proposals":[],"PROPOSALS":[]}`, "duplicate_key"},
		{"duplicate nested value", strings.Replace(object, `"title":"Follow up"`, `"title":"`+secret+`","title":"Follow up"`, 1), "duplicate_key"},
		{"unknown nested field", strings.Replace(object, `"title":"Follow up"`, `"title":"Follow up","`+secret+`":"private"`, 1), "unknown_field"},
		{"wrong field type", strings.Replace(object, `"title":"Follow up"`, `"title":{"`+secret+`":1}`, 1), "wrong_field_type"},
		{"unterminated JSON", `{"proposals":[{"source":999`, "incomplete_json"},
		{"invalid syntax", `{"proposals":;}`, "json_syntax"},
		{"blank", "   ", "empty_response"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, requests := newGraphReplayHTTPEngine(t, func(w http.ResponseWriter, step int, req scheduleCompletionRequest) {
				var sources []graphSemanticSource
				if json.Unmarshal([]byte(req.Messages[1].Content), &sources) != nil || len(sources) != 1 {
					t.Error("invalid source request")
					http.Error(w, "invalid fixture request", http.StatusBadRequest)
					return
				}
				if step == 2 && !strings.Contains(req.Messages[0].Content, "single compact JSON object") {
					t.Error("format repair must ask for a small complete object")
				}
				body := tc.body
				if strings.Contains(body, "%[1]d") {
					body = fmt.Sprintf(body, sources[0].Seq)
				}
				writeContextFlowReply(w, req.Stream, map[string]any{"content": body}, "stop")
			})
			thread, err := e.CreateThread("Record the pending follow-up", "", "")
			if err != nil {
				t.Fatal(err)
			}
			source := saveGraphReplaySource(t, e, thread.ID, "Capture the follow-up", store.TurnDone)
			replayFixtureEvent(t, e, source, store.Event{Kind: "done", Text: quote})
			job, err := e.EnrichGraph(thread.ID)
			if err != nil {
				t.Fatal(err)
			}
			finished := waitForTurn(t, e, job.ID)
			waitSettled(t, e, thread.ID)
			view, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{All: true, Limit: -1})
			if err != nil {
				t.Fatal(err)
			}
			if tc.reason == "" {
				if finished.Status != store.TurnDone || len(view.Todos) != 1 || len(requests.snapshot()) != 1 {
					t.Fatalf("one complete response was refused: %+v, %+v", finished, view)
				}
				return
			}
			if finished.Status != store.TurnError || view.Revision != 0 || len(requests.snapshot()) != 2 ||
				!strings.Contains(finished.Error, tc.reason) || strings.Contains(finished.Error, secret) {
				t.Fatalf("ambiguous response was written or unsafe failure was exposed: %+v, %+v", finished, view)
			}
			events, err := e.store.ListTurnEvents(job.ID)
			if err != nil {
				t.Fatal(err)
			}
			var stages []string
			for _, event := range events {
				if event.Kind != KindGraphEnrichmentParse {
					continue
				}
				var diagnostic struct {
					Stage  string `json:"stage"`
					Reason string `json:"reason"`
					Bytes  int    `json:"bytes"`
				}
				if err := json.Unmarshal([]byte(event.Text), &diagnostic); err != nil || diagnostic.Reason != tc.reason ||
					(diagnostic.Bytes == 0 && tc.name != "blank") || strings.Contains(event.Text, secret) {
					t.Fatalf("unsafe or incomplete diagnostic: %q, %v", event.Text, err)
				}
				stages = append(stages, diagnostic.Stage)
			}
			if strings.Join(stages, ",") != "extraction,format_retry" {
				t.Fatalf("did not retain both format failures: %v", stages)
			}
		})
	}
}
