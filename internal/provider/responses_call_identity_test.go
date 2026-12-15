package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/cloudwego/eino/schema"
)

// Some servers build a new set of item and call IDs only when serializing
// response.completed. Two simultaneous calls must stay distinct through both
// full history replay and a previous_response_id continuation.
const streamedFunctions = `data: {"type":"response.output_item.added","output_index":0,"item":{"type":"reasoning","id":"thinking"}}

data: {"type":"response.reasoning_text.delta","output_index":0,"delta":"Checking."}

data: {"type":"response.output_item.added","output_index":1,"item":{"type":"function_call","id":"one","call_id":"local-a","name":"inspect","arguments":""}}

data: {"type":"response.function_call_arguments.delta","output_index":1,"item_id":"one","delta":"{\"x\":"}

data: {"type":"response.function_call_arguments.done","output_index":1,"item_id":"one","name":"inspect","arguments":"{\"x\":1}"}

data: {"type":"response.output_item.done","output_index":1,"item":{"type":"function_call","id":"one","call_id":"local-a","name":"inspect","arguments":"{\"x\":1}"}}

data: {"type":"response.output_item.added","output_index":2,"item":{"type":"function_call","id":"two","call_id":"local-b","name":"inspect","arguments":""}}

data: {"type":"response.function_call_arguments.delta","output_index":2,"item_id":"two","delta":"{\"x\":2}"}

data: {"type":"response.output_item.done","output_index":2,"item":{"type":"function_call","id":"two","call_id":"local-b","name":"inspect","arguments":"{\"x\":2}"}}

`

const completedFunctions = `data: {"type":"response.completed","response":{"id":"parent","status":"completed","output":[{"type":"reasoning","id":"reason","content":[{"type":"reasoning_text","text":"Checking."}]},{"type":"function_call","id":"final-one","call_id":"wire-a","name":"inspect","arguments":"{\"x\":1}"},{"type":"function_call","id":"final-two","call_id":"wire-b","name":"inspect","arguments":"{\"x\":2}"}]}}

`

func TestResponsesReissuedIDsKeepPreviewsAndReturnEachResultOnce(t *testing.T) {
	for _, mode := range []string{"replay", "continuation", "filtered", "persisted"} {
		t.Run(mode, func(t *testing.T) {
			type entry struct {
				Type, ID, Arguments, Output string
				CallID                      string `json:"call_id"`
			}
			type request struct {
				Input    []entry
				Previous string `json:"previous_response_id"`
				Stream   bool
			}
			requests := make(chan request, 3)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req request
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
				}
				requests <- req
				w.Header().Set("X-AIGateway-Responses-Mode", "native")
				w.Header().Set("X-AIGateway-Responses-Developer-History", "1")
				if req.Stream {
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprint(w, streamedFunctions, completedFunctions)
					return
				}
				fmt.Fprint(w, `{"status":"completed","output":[]}`)
			}))
			defer srv.Close()
			m := testResponsesModel(t, config.Provider{BaseURL: srv.URL, Model: "fixture"})
			if mode == "continuation" || mode == "filtered" {
				m = m.withContinuation(&ResponsesContinuation{})
			}
			seed := schema.UserMessage("question")
			sr, err := m.Stream(t.Context(), []*schema.Message{seed})
			if err != nil {
				t.Fatal(err)
			}
			parts, err := responsesReadAll(t, sr)
			if err != nil {
				t.Fatal(err)
			}
			<-requests
			out, err := schema.ConcatMessages(parts)
			if err != nil || len(out.ToolCalls) != 2 || out.ToolCalls[0].ID != "local-a" || out.ToolCalls[1].ID != "local-b" ||
				out.ToolCalls[0].Function.Arguments != `{"x":1}` || out.ToolCalls[1].Function.Arguments != `{"x":2}` || out.ReasoningContent != "Checking." {
				t.Fatalf("streamed calls were lost or duplicated: %+v, %v", out, err)
			}
			if mode == "persisted" {
				data, err := json.Marshal(out)
				out = new(schema.Message)
				if err != nil || json.Unmarshal(data, out) != nil {
					t.Fatal("cannot round trip the assistant state")
				}
			}
			history := []*schema.Message{seed, out, schema.ToolMessage("second", "local-b")}
			if mode == "filtered" {
				out.ToolCalls = out.ToolCalls[1:]
				out.ToolCalls[0].Function.Arguments = `{"corrected":true}`
			} else {
				history = append(history, schema.ToolMessage("first", "local-a"))
			}
			if _, err := m.Generate(t.Context(), history); err != nil {
				t.Fatal(err)
			}
			req := <-requests
			var got []string
			for _, item := range req.Input {
				if item.Type == "function_call" || item.Type == "function_call_output" {
					got = append(got, item.ID+":"+item.CallID+":"+item.Arguments+item.Output)
				}
			}
			want := `final-one:wire-a:{"x":1} final-two:wire-b:{"x":2} :wire-b:second :wire-a:first`
			switch mode {
			case "continuation":
				want = ":wire-b:second :wire-a:first"
				if req.Previous != "parent" || len(req.Input) != 2 {
					t.Fatalf("lost native continuation: %+v", req)
				}
			case "filtered":
				want = `final-two:wire-b:{"corrected":true} :wire-b:second`
				if req.Previous != "" {
					t.Fatal("filtered calls reused the original parent")
				}
			}
			if strings.Join(got, " ") != want || len(requests) != 0 {
				t.Fatalf("wrong request pairing: %+v", req)
			}
			// Another assistant may reuse a local ID, with no relation to this response.
			next := schema.AssistantMessage("", []schema.ToolCall{{ID: "local-a", Function: schema.FunctionCall{Name: "later", Arguments: "{}"}}})
			items, err := responsesInput(append(history, next, schema.ToolMessage("later", "local-a")))
			if err != nil || items[len(items)-1].(map[string]any)["call_id"] != "local-a" {
				t.Fatalf("another round inherited an alias: %+v, %v", items, err)
			}
		})
	}
}

func TestResponsesReissuedIDsDoNotAuthorizeAChangedCall(t *testing.T) {
	for _, tc := range []struct{ name, before, after string }{
		{"different tool", streamedFunctions, strings.Replace(completedFunctions, "inspect", "modify", 1)},
		{"different arguments", streamedFunctions, strings.Replace(completedFunctions, `1}`, `3}`, 1)},
		{"same prefix", streamedFunctions, strings.Replace(completedFunctions, `1}`, `1} `, 1)},
		{"duplicate final call", streamedFunctions, strings.Replace(completedFunctions, "wire-a", "wire-b", 1)},
		{"duplicate final item", streamedFunctions, strings.Replace(completedFunctions, "final-one", "final-two", 1)},
		{"another slot's id", streamedFunctions, strings.Replace(completedFunctions, "wire-b", "local-a", 1)},
		{"duplicate live id", strings.ReplaceAll(streamedFunctions, "local-a", "local-b"), completedFunctions},
		{"changed delta item", strings.Replace(streamedFunctions, `"item_id":"one"`, `"item_id":"two"`, 1), completedFunctions},
		{"changed arguments name", strings.Replace(streamedFunctions, `"item_id":"one","name":"inspect"`, `"item_id":"one","name":"different"`, 1), completedFunctions},
		{"changed live id", strings.Replace(streamedFunctions, "local-b", "alternative", 1), completedFunctions},
		{"missing final id", streamedFunctions, strings.Replace(completedFunctions, "wire-a", "", 1)},
		{"negative output index", strings.Replace(streamedFunctions, `"output_index":1`, `"output_index":-1`, 1), completedFunctions},
		{"late arguments", streamedFunctions + "data: " + `{"type":"response.function_call_arguments.delta","output_index":2,"delta":" "}` + "\n\n", completedFunctions},
		{"malformed with new id", strings.ReplaceAll(streamedFunctions, `2}`, `2!`), strings.ReplaceAll(completedFunctions, `2}`, `2!`)},
		{"missing function", streamedFunctions, `data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"reasoning","content":[{"type":"reasoning_text","text":"Checking."}]}]}}`},
		{"incomplete live call", streamedFunctions[:strings.LastIndex(streamedFunctions, `data: {"type":"response.output_item.done"`)], completedFunctions},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, tc.before, tc.after, "\n\n")
			}))
			defer srv.Close()
			m := testResponsesModel(t, config.Provider{BaseURL: srv.URL, Model: "fixture"})
			sr, err := m.Stream(t.Context(), nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = responsesReadAll(t, sr); err == nil || !strings.Contains(err.Error(), "provider: responses") || strings.Contains(err.Error(), "local-a") || strings.Contains(err.Error(), "wire-a") {
				t.Fatalf("unexpected result for an invalid call: %v", err)
			}
		})
	}
}

func TestResponsesTerminalCanStillSupplyASuffixAndANewCall(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `data: {"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","call_id":"first","name":"check","arguments":"{"}}

data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"function_call","call_id":"first","name":"check","arguments":"{}"},{"type":"function_call","call_id":"second","name":"check","arguments":"{}"}]}}

`)
	}))
	defer srv.Close()
	m := testResponsesModel(t, config.Provider{BaseURL: srv.URL, Model: "fixture"})
	sr, err := m.Stream(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	parts, err := responsesReadAll(t, sr)
	if err != nil {
		t.Fatal(err)
	}
	out, err := schema.ConcatMessages(parts)
	if err != nil || len(out.ToolCalls) != 2 || out.ToolCalls[0].ID != "first" || out.ToolCalls[1].ID != "second" ||
		out.ToolCalls[0].Function.Arguments != "{}" || out.ToolCalls[1].Function.Arguments != "{}" {
		t.Fatalf("terminal fallback: %+v, %v", out, err)
	}
}

func TestResponsesRejectedIdentityTraceRetainsOnlySafeEvidence(t *testing.T) {
	const id = "0123456789abcdef0123456789abcdef"
	for _, cause := range []error{errResponsesIdentity, errResponsesDisagreement} {
		s := &streamCompletion{streamReadTrace: streamReadTrace{requestID: id, receivedBytes: 123}}
		s.http.Store(true)
		got := s.traceError(t.Context(), fmt.Errorf("private arguments: %w", cause))
		if got.Error() != cause.Error()+" request_id="+id+" received_bytes=123" {
			t.Fatalf("unexpected diagnostic: %v", got)
		}
	}
}
