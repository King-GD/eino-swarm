package engine

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	jsonschema "github.com/eino-contrib/jsonschema"
)

// A provider may send a to-do description and quote the human-visible
// contents of a JSON result. One write should preserve both and need no repair.
func TestGraphTodoWriteUsesTheModelContractAndExactToolEvidence(t *testing.T) {
	const quote = "Inspection started.\nPump 4 is isolated."
	const result = "The inspection is underway."
	e, requests := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, request scheduleCompletionRequest) {
		switch step {
		case 1:
			if !requestHasTool(request, ToolUpdateGraph) {
				t.Error("update_graph was absent on the first request")
			}
			for _, tool := range request.Tools {
				if tool.Function.Name != ToolUpdateGraph {
					continue
				}
				if !slices.Contains(tool.Function.Parameters.Required, "links") {
					t.Error("links array is missing from the required fields")
				}
				for _, name := range graphWriteCollections {
					item := tool.Function.Parameters.Properties[name].Items
					var citations jsonschema.Schema
					err := json.Unmarshal(item.Properties["citations"], &citations)
					if !slices.Contains(item.Required, "citations") || err != nil || citations.MinItems == nil ||
						*citations.MinItems != 1 || citations.MaxItems == nil || *citations.MaxItems != graph.MaxOwnToolCalls ||
						citations.Items == nil || len(citations.Items.AnyOf) != 2 ||
						citations.Items.Properties.Value("source_ref").Minimum != "1" ||
						citations.Items.Properties.Value("passage").MinLength == nil ||
						citations.Items.Properties.Value("quote").MinLength == nil ||
						!slices.Equal(citations.Items.AnyOf[0].Required, []string{"passage"}) ||
						!slices.Equal(citations.Items.AnyOf[1].Required, []string{"source_ref", "quote"}) {
						t.Errorf("%s does not advertise the verified citation forms: %s", name, item.Properties["citations"])
					}
				}
			}
			args, _ := json.Marshal(map[string]string{"command": "printf 'Inspection started.\\nPump 4 is isolated.'"})
			panelAdmissionCall(w, request, "inspection-receipt", "exec", string(args))
		case 2:
			var source struct {
				Ref    int64  `json:"__zwai_graph_source_ref"`
				Stdout string `json:"stdout"`
			}
			if err := json.Unmarshal([]byte(scriptedToolReceipt(request, "inspection-receipt")), &source); err != nil || source.Ref <= 0 || source.Stdout != quote {
				t.Errorf("missing eligible JSON receipt, ref=%d stdout=%q err=%v", source.Ref, source.Stdout, err)
			}
			args := fmt.Sprintf(`{"links":[],"todos":[{"title":"Inspect the pump","status":"doing","description":%q,"citations":[{"source_ref":%d,"quote":%q}]}]}`, result, source.Ref, quote)
			panelAdmissionCall(w, request, "first-todo-write", ToolUpdateGraph, args)
		case 3:
			if receipt := scriptedToolReceipt(request, "first-todo-write"); !strings.Contains(receipt, `"ok":true`) || !strings.Contains(receipt, `"revision":1`) {
				t.Errorf("first update should commit: %s", receipt)
			}
			writeContextFlowReply(w, request.Stream, map[string]any{"content": "Inspection underway."}, "stop")
		default:
			t.Errorf("unexpected model request %d", step)
			writeContextFlowReply(w, request.Stream, map[string]any{"content": "Unexpected request."}, "stop")
		}
	})
	e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false
	thread, err := e.CreateThread("Pump inspection", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := e.StartTurn(thread.ID, "Check the pump inspection status.")
	if err != nil {
		t.Fatal(err)
	}
	got := waitForTurn(t, e, turn.ID)
	waitSettled(t, e, thread.ID)
	if got.Status != store.TurnDone || len(requests.snapshot()) != 3 {
		t.Fatalf("turn status=%s error=%q requests=%d", got.Status, got.Error, len(requests.snapshot()))
	}
	view, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{Todos: true})
	if err != nil || view.Revision != 1 || len(view.Todos) != 1 {
		t.Fatalf("one verified to-do should commit: graph=%+v err=%v", view, err)
	}
	todo := view.Todos[0]
	if todo.Result != result || todo.Status != graph.TodoDoing || len(todo.OriginEvidence) != 1 || todo.OriginEvidence[0].Span == nil {
		t.Fatalf("to-do lost its progress or evidence: %+v", todo)
	}
	events, err := e.store.ListTurnEvents(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.Kind == "tool_result" && event.ToolCallID == "inspection-receipt" {
			evidence := todo.OriginEvidence[0]
			const rawQuote = `Inspection started.\nPump 4 is isolated.`
			start := strings.Index(event.Text, rawQuote)
			if start < 0 || evidence.Seq != event.Seq || evidence.Span.Start != start ||
				evidence.Span.End != start+len(rawQuote) || evidence.Span.SHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(rawQuote))) {
				t.Fatalf("citation does not address the exact stored bytes: %+v", evidence)
			}
			return
		}
	}
	t.Fatal("missing durable inspection tool result")
}
