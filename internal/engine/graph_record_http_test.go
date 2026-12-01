package engine

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/schema"
)

func TestGraphResponsesSchemaRequiresLinksInTheWriteBatch(t *testing.T) {
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Stream bool                  `json:"stream"`
			Input  []answerResponsesItem `json:"input"`
			Tools  []struct {
				Name       string `json:"name"`
				Parameters struct {
					Required   []string `json:"required"`
					Properties map[string]struct {
						Items *struct {
							Required []string `json:"required"`
						} `json:"items"`
					} `json:"properties"`
				} `json:"parameters"`
			} `json:"tools"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		if len(request.Input) > 0 && len(request.Input[0].Content) > 0 &&
			strings.HasPrefix(request.Input[0].Content[0].Text, "## Schedule answer claims") {
			writeAnswerResponses(w, false, []map[string]any{{
				"type": "message", "role": "assistant", "id": "graph-schema-policy",
				"content": []map[string]any{{"type": "output_text", "text": `{"claims":[]}`}},
			}})
			return
		}
		found := false
		for _, f := range request.Tools {
			if f.Name != ToolUpdateGraph {
				continue
			}
			found = true
			if !slices.Contains(f.Parameters.Required, "links") {
				t.Errorf("model can omit the whole link list: required=%v", f.Parameters.Required)
			}
			items := f.Parameters.Properties["links"].Items
			if items == nil || !slices.Contains(items.Required, "from") ||
				!slices.Contains(items.Required, "to") || !slices.Contains(items.Required, "rel") {
				t.Errorf("model has no complete link contract: %+v", items)
			}
		}
		if r.URL.Path != "/responses" || !request.Stream || !found {
			t.Errorf("expected the graph schema on the streaming manager request: %s, stream=%v, graph=%v", r.URL.Path, request.Stream, found)
		}
		writeAnswerResponses(w, request.Stream, []map[string]any{{
			"type": "message", "role": "assistant", "id": "graph-schema-answer",
			"content": []map[string]any{{"type": "output_text", "text": "Check complete."}},
		}})
	}))
	t.Cleanup(endpoint.Close)
	e := newTestEngine(t)
	e.cfg.Swarm.AutoTitle = false
	e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview, e.cfg.Memory.AutoDream = false, false, false
	e.cfg.Models.Providers = []config.Provider{{ID: "graph-schema", BaseURL: endpoint.URL, Model: "fixture", APIMode: config.APIModeResponses}}
	e.pool = provider.New(e.cfg)
	thread, err := e.CreateThread("Check the graph write schema", "graph-schema", "")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := e.StartTurn(thread.ID, "Check the requested record.")
	if err != nil {
		t.Fatal(err)
	}
	got := waitForTurn(t, e, turn.ID)
	waitSettled(t, e, thread.ID)
	if got.Status != store.TurnDone || got.Final != "Check complete." {
		t.Fatalf("status=%s final=%q error=%s", got.Status, got.Final, got.Error)
	}
}

func TestOrdinaryAnswerIsDeliveredWithoutRecordingToolResults(t *testing.T) {
	const chart = "Observed values.\n\n```chart\n{\"type\":\"bar\",\"x\":\"name\",\"y\":\"value\",\"data\":[{\"name\":\"A\",\"value\":1},{\"name\":\"B\",\"value\":2}]}\n```"
	e, requests := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, request scheduleCompletionRequest) {
		if !requestHasTool(request, ToolUpdateGraph) || !requestHasTool(request, ToolReadGraph) {
			t.Errorf("ordinary tool surface: %s", requestToolNames(request))
		}
		if strings.Contains(requestText(request), legacyGraphRecordCue) {
			t.Error("the ordinary answer was withheld to request a graph write")
		}
		switch step {
		case 1:
			panelAdmissionCall(w, request, "look", "exec", `{"command":"printf 203.0.113.10"}`)
		case 2:
			if !strings.Contains(scriptedToolReceipt(request, "look"), "203.0.113.10") {
				t.Error("the answer did not receive the real tool result")
			}
			writeContextFlowReply(w, request.Stream, map[string]any{"content": chart}, "stop")
		default:
			t.Errorf("model called after the answer was ready: step %d", step)
			writeContextFlowReply(w, request.Stream, map[string]any{"content": "Unexpected continuation."}, "stop")
		}
	})
	e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false
	thread, err := e.CreateThread("Graph record", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := e.StartTurn(thread.ID, "Check the values and show a chart.")
	if err != nil {
		t.Fatal(err)
	}
	got := waitForTurn(t, e, turn.ID)
	waitSettled(t, e, thread.ID)
	if got.Status != store.TurnDone || got.Final != chart || got.GraphReadOnly || len(requests.snapshot()) != 2 {
		t.Fatalf("turn=%+v requests=%d", got, len(requests.snapshot()))
	}
	view, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{Limit: -1})
	if err != nil || view.Revision != 0 || len(view.Subjects) != 0 {
		t.Fatalf("view=%+v err=%v", view, err)
	}
	if n, err := e.store.GraphUnrecorded(t.Context(), thread.ID, turn.ID); err != nil || n != 1 {
		t.Fatalf("durable evidence for later extraction: count=%d err=%v", n, err)
	}
}

// A real HTTP model can select a specific earlier receipt even when a newer
// result exists. An address alone and an invented id must not commit graph rows.
func TestVoluntaryGraphWriteCitesTheSelectedToolResult(t *testing.T) {
	const claim = `{"subjects":[{"kind":"domain","attrs":{"domain":"source.example.test"},"status":"confirmed"}]`
	e, requests := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, request scheduleCompletionRequest) {
		switch step {
		case 1:
			for _, f := range request.Tools {
				if f.Function.Name == ToolUpdateGraph {
					if len(f.Function.Description) > 900 || !strings.Contains(f.Function.Description, "domain") {
						t.Errorf("write description lost the compact identity catalog: %q", f.Function.Description)
					}
					properties := f.Function.Parameters.Properties
					_, hasExternal := properties["evidence"]
					_, hasLegacy := properties["own_tool_call_ids"]
					_, hasRefs := properties["source_refs"]
					if hasExternal || hasLegacy || !hasRefs {
						t.Errorf("ordinary write should advertise only source_refs for evidence: %+v", properties)
					}
				}
			}
			panelAdmissionCall(w, request, "fact-source", "exec", `{"command":"printf source.example.test"}`)
		case 2:
			panelAdmissionCall(w, request, "unrelated", "exec", `{"command":"printf unrelated-marker"}`)
		case 3:
			panelAdmissionCall(w, request, "source-menu", ToolReadGraph, `{"sources":true,"limit":1}`)
		case 4:
			menu := scriptedToolReceipt(request, "source-menu")
			if strings.Count(menu, `"ref"`) != 1 || !strings.Contains(menu, `"tool":"exec"`) {
				t.Errorf("limit should return just the newest eligible receipt: %s", menu)
			}
			for _, private := range []string{"fact-source", "unrelated", "source.example.test", "unrelated-marker"} {
				if strings.Contains(menu, private) {
					t.Errorf("the evidence list exposed a provider ID or payload: %s", menu)
				}
			}
			panelAdmissionCall(w, request, "unsupported-evidence", ToolUpdateGraph, claim+`,"evidence":[{"url":"https://source.example.test"}]}`)
		case 5:
			if receipt := scriptedToolReceipt(request, "unsupported-evidence"); !strings.Contains(receipt, `"ok":false`) || !strings.Contains(receipt, "source_refs") {
				t.Errorf("external address was not refused with a source hint: %s", receipt)
			}
			panelAdmissionCall(w, request, "ambiguous-evidence", ToolUpdateGraph, claim+`}`)
		case 6:
			if receipt := scriptedToolReceipt(request, "ambiguous-evidence"); !strings.Contains(receipt, `"ok":false`) || !strings.Contains(receipt, "sources") {
				t.Errorf("ambiguous implicit source was not refused: %s", receipt)
			}
			panelAdmissionCall(w, request, "unknown-evidence", ToolUpdateGraph, claim+`,"own_tool_call_ids":["fact-source","invented"]}`)
		case 7:
			if receipt := scriptedToolReceipt(request, "unknown-evidence"); !strings.Contains(receipt, `"ok":false`) || !strings.Contains(receipt, "sources") {
				t.Errorf("unknown receipt was not refused: %s", receipt)
			}
			panelAdmissionCall(w, request, "record", ToolUpdateGraph, claim+`,"own_tool_call_ids":["fact-source"]}`)
		case 8:
			if receipt := scriptedToolReceipt(request, "record"); !strings.Contains(receipt, `"ok":true`) {
				t.Errorf("the selected receipt should commit: %s", receipt)
			}
			writeContextFlowReply(w, request.Stream, map[string]any{"content": "Verified."}, "stop")
		default:
			t.Errorf("unexpected extra model request: %d", step)
			writeContextFlowReply(w, request.Stream, map[string]any{"content": "Verified."}, "stop")
		}
	})
	e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false
	thread, err := e.CreateThread("Cited observation", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := e.StartTurn(thread.ID, "Check a value that is useful in later work.")
	if err != nil {
		t.Fatal(err)
	}
	got := waitForTurn(t, e, turn.ID)
	waitSettled(t, e, thread.ID)
	if got.Status != store.TurnDone || got.Final != "Verified." || len(requests.snapshot()) != 8 {
		t.Fatalf("status=%s final=%q requests=%d err=%s", got.Status, got.Final, len(requests.snapshot()), got.Error)
	}
	view, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{})
	if err != nil || view.Revision != 1 || len(view.Subjects) != 1 {
		t.Fatalf("graph=%+v err=%v", view, err)
	}
	subject := view.Subjects[0]
	if subject.Status != "confirmed" || len(subject.Evidence) != 1 {
		t.Fatalf("subject=%+v", subject)
	}
	events, err := e.store.ListTurnEvents(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range events {
		if ev.Kind == "tool_result" && ev.ToolCallID == "fact-source" &&
			subject.Evidence[0].TurnID == turn.ID && subject.Evidence[0].Seq == ev.Seq {
			return
		}
	}
	t.Fatalf("stored evidence did not cite the selected result: %+v", subject.Evidence)
}

// Planning may consult task records, including after write support has been
// enabled for ordinary turns.
func TestPlanningKeepsGraphToolsReadOnly(t *testing.T) {
	e, requests := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, _ int, request scheduleCompletionRequest) {
		if requestHasTool(request, ToolUpdateGraph) || !requestHasTool(request, ToolReadGraph) {
			t.Errorf("planning tools: %s", requestToolNames(request))
		}
		writeContextFlowReply(w, request.Stream, map[string]any{"content": "Plan ready."}, "stop")
	})
	e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false
	thread, err := e.CreateThread("Plan changes", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.SetPlanMode(thread.ID, true); err != nil {
		t.Fatal(err)
	}
	turn, err := e.StartTurn(thread.ID, "Propose a plan.")
	if err != nil {
		t.Fatal(err)
	}
	got := waitForTurn(t, e, turn.ID)
	waitSettled(t, e, thread.ID)
	if got.Status != store.TurnDone || !got.GraphTools || !got.GraphReadOnly || len(requests.snapshot()) != 1 {
		t.Fatalf("status=%s tools=%v read-only=%v requests=%d", got.Status, got.GraphTools, got.GraphReadOnly, len(requests.snapshot()))
	}
}

func requestText(request scheduleCompletionRequest) string {
	var b strings.Builder
	for _, message := range request.Messages {
		if message != nil && message.Role != schema.System {
			b.WriteString(message.Content)
			b.WriteByte('\n')
		}
	}
	return b.String()
}
