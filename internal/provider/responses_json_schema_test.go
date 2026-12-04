package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/eino-contrib/jsonschema"
	openai "github.com/meguminnnnnnnnn/go-openai"
)

const structuredResponsesFixture = `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"  {\"answer\":","annotations":[{"type":"url_citation","title":"Source","url":"https://example.test"}]},{"type":"output_text","text":"\"ready\"}  "}]}],"usage":{"input_tokens":7,"output_tokens":4,"total_tokens":11}}`
const structuredResponsesText = `  {"answer":"ready"}  `
const responsesFormatRefusalFixture = `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"{}"},{"type":"refusal","refusal":"private refusal receipt"}]}]}`

func TestResponsesJSONSchemaIsScopedAndKeepsUnadornedOutput(t *testing.T) {
	requests := make(chan map[string]any, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var body map[string]any
		if req.URL.Path != "/v1/responses" || json.NewDecoder(req.Body).Decode(&body) != nil {
			t.Error("invalid Responses request")
			http.Error(w, "invalid fixture", http.StatusBadRequest)
			return
		}
		requests <- body
		fmt.Fprint(w, structuredResponsesFixture)
	}))
	defer srv.Close()
	m := testResponsesModel(t, config.Provider{BaseURL: srv.URL + "/v1", Model: "fixture"})
	parent, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	spec := &jsonschema.Schema{Type: "object", Required: []string{"answer"}}
	formatted := WithResponseJSONSchema(parent, "fixture", spec)
	spec.Type = "array"
	spec.Required[0] = "changed_after_scope"
	cleared := WithoutResponseJSONSchema(formatted)
	newDeadline, _ := cleared.Deadline()
	deadline, _ := parent.Deadline()
	if !newDeadline.Equal(deadline) {
		t.Fatal("clearing the format changed the existing deadline")
	}
	for _, tc := range []struct {
		ctx        context.Context
		structured bool
	}{{formatted, true}, {cleared, false}, {parent, false}} {
		msg, err := m.Generate(tc.ctx, []*schema.Message{schema.UserMessage("fixture")}, model.WithMaxTokens(50))
		if err != nil {
			t.Fatal(err)
		}
		body := <-requests
		text, present := body["text"].(map[string]any)
		if present != tc.structured || body["max_output_tokens"] != float64(50) || body["model"] != "fixture" {
			t.Fatalf("format leaked or changed other request fields: %v", body)
		}
		if tc.structured {
			format, ok := text["format"].(map[string]any)
			if !ok || format["type"] != "json_schema" || format["name"] != "fixture" || format["strict"] != false {
				t.Fatalf("unexpected format: %#v", text)
			}
			spec := format["schema"].(map[string]any)
			if required, ok := spec["required"].([]any); spec["type"] != "object" || !ok || len(required) != 1 || required[0] != "answer" {
				t.Fatalf("schema did not snapshot the caller's format: %#v", spec)
			}
			if msg.Content != structuredResponsesText {
				t.Fatalf("structured bytes changed: %q", msg.Content)
			}
		} else if !strings.HasSuffix(msg.Content, "\n\n[Source](https://example.test)") {
			t.Fatalf("normal annotations disappeared: %q", msg.Content)
		}
		if msg.ResponseMeta.FinishReason != "stop" || msg.ResponseMeta.Usage.TotalTokens != 11 {
			t.Fatalf("terminal metadata changed: %+v", msg.ResponseMeta)
		}
	}
}

func TestResponsesJSONSchemaLocalFormatErrorsNeverSend(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		fmt.Fprint(w, structuredResponsesFixture)
	}))
	defer srv.Close()
	m := testResponsesModel(t, config.Provider{BaseURL: srv.URL, Model: "fixture"})
	for _, ctx := range []context.Context{
		WithResponseJSONSchema(t.Context(), "", &jsonschema.Schema{Type: "object"}),
		WithResponseJSONSchema(t.Context(), "fixture", nil),
		WithResponseJSONSchema(t.Context(), "fixture", &jsonschema.Schema{}),
		WithResponseJSONSchema(t.Context(), "fixture", &jsonschema.Schema{Type: "object", Default: func() {}}),
	} {
		if _, err := m.Generate(ctx, []*schema.Message{schema.UserMessage("fixture")}); err == nil || ResponseJSONSchemaUnsupported(err) {
			t.Fatalf("local format error must remain a local failure, got %v", err)
		}
	}
	if requests.Load() != 0 {
		t.Fatalf("invalid local schema reached the provider: %d", requests.Load())
	}
}

func TestResponsesJSONSchemaKeepsExplicitRefusalAndIncompleteDistinct(t *testing.T) {
	for _, tc := range []struct{ name, body, reason string }{
		{"explicit refusal", responsesFormatRefusalFixture, ""},
		{"incomplete output limit", `{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"output":[{"type":"message","content":[{"type":"refusal","refusal":"private refusal receipt"}]}]}`, "max_output_tokens"},
		{"incomplete filtering", `{"status":"incomplete","incomplete_details":{"reason":"content_filter"}}`, "content_filter"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				fmt.Fprint(w, tc.body)
			}))
			defer srv.Close()
			m := testResponsesModel(t, config.Provider{BaseURL: srv.URL, Model: "fixture"})
			ctx := WithResponseJSONSchema(t.Context(), "fixture", &jsonschema.Schema{Type: "object"})
			msg, err := m.Generate(ctx, []*schema.Message{schema.UserMessage("fixture")})
			var refused *ResponseJSONSchemaRefusedError
			var incomplete *ResponsesIncompleteError
			if msg != nil || err == nil || strings.Contains(err.Error(), "private refusal receipt") ||
				ResponseJSONSchemaUnsupported(err) {
				t.Fatalf("terminal outcome lost or leaked: msg=%+v err=%v", msg, err)
			}
			if tc.reason == "" {
				if !errors.As(err, &refused) {
					t.Fatalf("expected typed refusal, got %v", err)
				}
			} else if !errors.As(err, &incomplete) || incomplete.Reason != tc.reason ||
				errors.Is(err, swarm.ErrOutputBudget) != (tc.reason == "max_output_tokens") {
				t.Fatalf("expected original incomplete reason %q, got %v", tc.reason, err)
			}
		})
	}
}

func TestResponseJSONSchemaUnsupportedRequiresTypedFormatRejection(t *testing.T) {
	for _, tc := range []struct {
		name, code, param, message string
		status                     int
		want                       bool
	}{
		{"unsupported format parameter", "unsupported_value", "text.format.type", "not available", 400, true},
		{"explicit code", "unsupported_response_format", "", "", 422, true},
		{"gateway format message", "invalid_request", "", `text format "json_schema" is not supported by compatibility mode`, 400, true},
		{"upstream format message", "", "response_format", "Invalid parameter: 'response_format' of type 'json_schema' is not supported with this model.", 400, true},
		{"unrelated generic 400", "invalid_request", "", "check the schema", 400, false},
		{"bad schema shape", "invalid_json_schema", "text.format.schema", "schema missing required fields", 400, false},
		{"unrelated unsupported param", "unsupported_value", "reasoning.effort", "response format json_schema is not supported", 400, false},
		{"response stream error", "unsupported_response_format", "text.format", "", 200, false},
		{"uncertain service error", "unsupported_response_format", "text.format", "", 503, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := &openai.APIError{HTTPStatusCode: tc.status, Code: tc.code, Message: tc.message}
			if tc.param != "" {
				api.Param = &tc.param
			}
			if got := ResponseJSONSchemaUnsupported(&CallError{Cause: api}); got != tc.want {
				t.Fatalf("got %v for %v, want %v", got, api, tc.want)
			}
		})
	}
	if ResponseJSONSchemaUnsupported(&openai.RequestError{HTTPStatusCode: 400, Err: errors.New("unsupported response format: json_schema")}) {
		t.Fatal("an unstructured transport error cannot license fallback")
	}
}

func TestResponsesJSONSchemaRejectionKeepsEffortWhenOnlyFormatIsCleared(t *testing.T) {
	for _, tc := range []struct {
		name        string
		formatError bool
	}{{"unsupported format", true}, {"unsupported reasoning", false}} {
		t.Run(tc.name, func(t *testing.T) {
			requests := make(chan map[string]any, 4)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				if json.NewDecoder(r.Body).Decode(&body) != nil {
					http.Error(w, "fixture request type", http.StatusBadRequest)
					return
				}
				requests <- body
				if tc.formatError && body["text"] != nil {
					w.WriteHeader(http.StatusBadRequest)
					fmt.Fprint(w, `{"error":{"message":"response format json_schema is not supported","type":"invalid_request_error","code":"unsupported_response_format","param":"text.format"}}`)
					return
				}
				if !tc.formatError && body["reasoning"] != nil {
					w.WriteHeader(http.StatusBadRequest)
					fmt.Fprint(w, `{"error":{"message":"unknown parameter: reasoning","type":"invalid_request_error","param":"reasoning"}}`)
					return
				}
				fmt.Fprint(w, structuredResponsesFixture)
			}))
			defer srv.Close()
			cfg := config.Default()
			cfg.Models.Default = "fixture"
			cfg.Models.Providers = []config.Provider{{ID: "fixture", BaseURL: srv.URL, Model: "fixture-model", APIMode: config.APIModeResponses}}
			var traced sink
			builder, err := New(cfg).AuxiliaryModelBuilder(t.Context(), "fixture", "fixture-model", config.ReasoningLow, traced.rec())
			if err != nil {
				t.Fatal(err)
			}
			m := builder("manager", "manager")
			ctx := WithResponseJSONSchema(t.Context(), "fixture", &jsonschema.Schema{Type: "object"})
			input := []*schema.Message{schema.UserMessage("fixture")}
			if _, err := m.Generate(ctx, input); tc.formatError {
				if !ResponseJSONSchemaUnsupported(err) || len(requests) != 1 || len(traced.all()) != 1 {
					t.Fatalf("format rejection was retried or lost: %v, %d requests", err, len(requests))
				}
				if _, err := m.Generate(WithoutResponseJSONSchema(ctx), input); err != nil {
					t.Fatal(err)
				}
			} else if err != nil {
				t.Fatalf("ordinary auxiliary effort fallback broke: %v", err)
			}
			if len(requests) != 2 || len(traced.all()) != 2 {
				t.Fatalf("expected exactly two real HTTP requests and receipts, got %d / %d", len(requests), len(traced.all()))
			}
			first, second := <-requests, <-requests
			if first["text"] == nil || first["reasoning"] == nil ||
				(second["text"] == nil) != tc.formatError || (second["reasoning"] != nil) != tc.formatError ||
				first["model"] != second["model"] {
				t.Fatalf("fallback changed extra options or model: first=%+v second=%+v", first, second)
			}
		})
	}
}

func TestResponsesJSONSchemaStreamOptInKeepsExactTextAndDoesNotEmitRefusal(t *testing.T) {
	for _, tc := range []struct{ name, events string }{
		{"raw text", "data: " + `{"type":"response.output_text.delta","delta":"  {\"answer\":"}` + "\n\n" +
			"data: {\"type\":\"response.completed\",\"response\":" + structuredResponsesFixture + "}\n\n"},
		{"refusal",
			"data: {\"type\":\"response.refusal.delta\",\"delta\":\"private refusal receipt\"}\n\n" +
				"data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\"}}\n\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				if json.NewDecoder(r.Body).Decode(&body) != nil || body["stream"] != true || body["text"] == nil {
					t.Error("request missing explicit streaming format")
				}
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, tc.events)
			}))
			defer srv.Close()
			m := testResponsesModel(t, config.Provider{BaseURL: srv.URL, Model: "fixture"})
			ctx := WithResponseJSONSchema(t.Context(), "fixture", &jsonschema.Schema{Type: "object"})
			stream, err := m.Stream(ctx, []*schema.Message{schema.UserMessage("fixture")})
			if err != nil {
				t.Fatal(err)
			}
			if tc.name == "refusal" {
				defer stream.Close()
				event, err := stream.Recv()
				var refused *ResponseJSONSchemaRefusedError
				if event != nil || !errors.As(err, &refused) {
					t.Fatalf("refusal was emitted as text: event=%+v err=%v", event, err)
				}
				return
			}
			chunks, err := responsesReadAll(t, stream)
			if err != nil {
				t.Fatal(err)
			}
			msg, err := schema.ConcatMessages(chunks)
			if err != nil || msg.Content != structuredResponsesText || msg.ResponseMeta.Usage.TotalTokens != 11 {
				t.Fatalf("structured stream changed: msg=%+v err=%v", msg, err)
			}
		})
	}
}
