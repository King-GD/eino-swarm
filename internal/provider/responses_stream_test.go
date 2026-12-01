package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/cloudwego/eino/schema"
)

func TestResponsesStreamFailuresNeverLookLikeSuccessfulCompletion(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"failed", `data: {"type":"response.failed","response":{"status":"failed","error":{"message":"upstream failed","type":"server_error"}}}` + "\n\n", "upstream failed"},
		{"incomplete", `data: {"type":"response.incomplete","response":{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"}}}` + "\n\n", "max_output_tokens"},
		{"cancelled", `data: {"type":"response.cancelled","response":{}}` + "\n\n", "cancelled"},
		{"failed overrides contradictory status", `data: {"type":"response.failed","response":{"status":"completed"}}` + "\n\n", "failed"},
		{"nested error", `data: {"type":"error","error":{"message":"rejected","code":"denied"}}` + "\n\n", "rejected"},
		{"flat error", `data: {"type":"error","message":"overloaded","code":"server_error"}` + "\n\n", "overloaded"},
		{"wrong delta type", `data: {"type":"response.output_text.delta","delta":5}` + "\n\n", "cannot unmarshal"},
		{"malformed", `data: <html>` + "\n\n", "invalid character"},
		{"truncated", `data: {"type":"response.output_text.delta","delta":"partial"}` + "\n\n", "unexpected EOF"},
		{"done without terminal", "data: [DONE]\n\n", "unexpected EOF"},
		{"empty body", "", "unexpected EOF"},
		{"arguments before call", `data: {"type":"response.function_call_arguments.delta","delta":"{}"}` + "\n\n", "before its call"},
		{"done arguments before call", `data: {"type":"response.function_call_arguments.done","arguments":"{}"}` + "\n\n", "before its call"},
		{"completed different text", `data: {"type":"response.output_text.delta","delta":"earlier"}` + "\n\n" + `data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"different"}]}]}}` + "\n\n", "disagrees"},
		{"completed different reasoning", `data: {"type":"response.reasoning_summary_text.delta","delta":"earlier"}` + "\n\n" + `data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"reasoning","summary":[{"text":"different"}]}]}}` + "\n\n", "disagrees"},
		{"completed failed", `data: {"type":"response.completed","response":{"status":"failed","error":{"message":"bad terminal"}}}` + "\n\n", "bad terminal"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, tc.body)
			}))
			defer srv.Close()
			m := testResponsesModel(t, config.Provider{BaseURL: srv.URL, Model: "fixture"})
			sr, err := m.Stream(context.Background(), nil)
			if err != nil {
				t.Fatal(err)
			}
			_, err = responsesReadAll(t, sr)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err=%v want %q", err, tc.want)
			}
		})
	}
}

func TestResponsesIncompleteGenerateRetainsOnlySupportedReasonDetails(t *testing.T) {
	for _, tc := range []struct {
		name, details, wantError string
		outputLimit              bool
	}{
		{"omitted", "", "upstream did not provide a reason", false},
		{"output limit", `,"incomplete_details":{"reason":"max_output_tokens"}`, "max_output_tokens", true},
		{"unknown", `,"incomplete_details":{"reason":"api_key=private-fixture unexpected eof"}`, "upstream provided an unrecognized reason", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprintf(w, `{"status":"incomplete","output":[{"type":"message","content":[{"type":"output_text","text":"Partial answer"}]}]%s}`, tc.details)
			}))
			defer srv.Close()
			m := testResponsesModel(t, config.Provider{BaseURL: srv.URL, Model: "fixture"})
			msg, err := m.Generate(t.Context(), nil)
			var incomplete *ResponsesIncompleteError
			if msg != nil || !errors.As(err, &incomplete) || err.Error() != "responses did not complete: "+tc.wantError ||
				errors.Is(err, swarm.ErrOutputBudget) != tc.outputLimit || isBackoffFailure(err) {
				t.Fatalf("incomplete generation: msg=%+v err=%v", msg, err)
			}
		})
	}
}

func TestResponsesIncompleteTerminalKeepsItsCauseWhenObserverCancels(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `data: {"type":"response.incomplete","response":{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"output":[{"type":"web_search_call","id":"search","status":"completed"}]}}`+"\n\n")
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	// Cancellation here occurs after the complete terminal frame was decoded.
	ctx = WithBuiltinToolObserver(ctx, func(BuiltinToolEvent) { cancel() })
	m := testResponsesModel(t, config.Provider{BaseURL: srv.URL, Model: "fixture"})
	sr, err := m.Stream(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = responsesReadAll(t, sr)
	if ctx.Err() == nil || !errors.Is(err, swarm.ErrOutputBudget) {
		t.Fatalf("cancellation overwrote the observed terminal cause: ctx=%v err=%v", ctx.Err(), err)
	}
}

func TestResponsesHostedFailureKeepsItsCauseWhenObserverCancels(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `data: {"type":"response.failed","response":{"status":"failed","error":{"code":"hosted_tool_timeout","message":"hosted fixture timed out"},"output":[{"type":"web_search_call","id":"fixture","status":"completed"}]}}`+"\n\n")
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	// This observer runs only after the terminal envelope has been decoded.
	ctx = WithBuiltinToolObserver(ctx, func(BuiltinToolEvent) { cancel() })
	m := testResponsesModel(t, config.Provider{BaseURL: srv.URL, Model: "fixture"})
	sr, err := m.Stream(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = responsesReadAll(t, sr)
	if ctx.Err() == nil || !IsHostedToolTimeout(err) {
		t.Fatalf("cancellation overwrote a decoded hosted failure: ctx=%v err=%v", ctx.Err(), err)
	}
}

func TestResponsesCompletedAnswerSurvivesLateStop(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"web_search_call","id":"fixture","status":"completed"},{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Fixture answer."}]}]}}`+"\n\n")
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ctx = WithBuiltinToolObserver(ctx, func(BuiltinToolEvent) { cancel() })
	m := testResponsesModel(t, config.Provider{BaseURL: srv.URL, Model: "fixture"})
	sr, err := m.Stream(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	parts, err := responsesReadAll(t, sr)
	if ctx.Err() == nil || err != nil || len(parts) != 1 || parts[0].Content != "Fixture answer." {
		t.Fatalf("late Stop hid the completed answer: ctx=%v parts=%+v err=%v", ctx.Err(), parts, err)
	}
}

func TestResponsesHostedStreamErrorRetainsCauseAndBackoffClass(t *testing.T) {
	validReceipt := `event: aigateway.tool
data: {"type":"aigateway.tool","version":"2","request_id":"0123456789abcdef0123456789abcdef","kind":"lifecycle","call_id":"fixture","tool_name":"inventory_lookup","status":"started"}

`
	for _, tc := range []struct {
		name, receipt, terminal string
		wantText                string
		wantHosted, interrupted bool
		wantBackoff             bool
	}{
		{name: "body loss", receipt: validReceipt, wantText: "after a hosted tool started", wantHosted: true, interrupted: true, wantBackoff: true},
		{name: "invalid event", receipt: validReceipt, terminal: "data: {\"type\":true}\n\n", wantText: "after a hosted tool started", wantHosted: true, interrupted: true, wantBackoff: true},
		{name: "server terminal", receipt: validReceipt, terminal: `data: {"type":"response.failed","response":{"error":{"code":"hosted_tool_timeout","message":"fixture timed out"}}}` + "\n\n", wantText: "fixture timed out", wantHosted: true},
		{name: "foreign receipt", receipt: strings.ReplaceAll(validReceipt, "0123456789abcdef0123456789abcdef", "abcdef0123456789abcdef0123456789"), wantText: "unexpected EOF", wantBackoff: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-Request-ID", "0123456789abcdef0123456789abcdef")
				fmt.Fprint(w, tc.receipt+tc.terminal)
			}))
			defer srv.Close()
			ctx := context.WithValue(t.Context(), gatewayToolObserverKey{}, func(GatewayToolLifecycle) {})
			m := testResponsesModel(t, config.Provider{BaseURL: srv.URL, Model: "fixture"})
			var diagnostic error
			tracked := &recordingModel{inner: m, rec: func(call CallRecord) { diagnostic = call.Err }}
			sr, err := tracked.Stream(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			_, err = responsesReadAll(t, sr)
			var hosted *HostedToolStreamError
			if errors.As(err, &hosted) != tc.wantHosted || (hosted != nil && hosted.Interrupted != tc.interrupted) {
				t.Fatalf("unexpected hosted failure: %#v from %v", hosted, err)
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantText) {
				t.Fatalf("wrong diagnostic for the interrupted stream: %v", err)
			}
			if isBackoffFailure(err) != tc.wantBackoff {
				t.Fatalf("unexpected transport backoff for %v", err)
			}
			if diagnostic == nil || !strings.Contains(diagnostic.Error(), "request_id=0123456789abcdef0123456789abcdef") {
				t.Fatalf("original request identity lost in Trace: %v", diagnostic)
			}
			switch tc.name {
			case "body loss", "foreign receipt":
				if !errors.Is(err, io.ErrUnexpectedEOF) {
					t.Fatalf("original EOF lost: %v", err)
				}
			case "invalid event":
				var shape *json.UnmarshalTypeError
				if !errors.As(err, &shape) || !strings.Contains(diagnostic.Error(), "cannot unmarshal") {
					t.Fatalf("original decoder error lost: %v trace=%v", err, diagnostic)
				}
			case "server terminal":
				if !IsHostedToolTimeout(err) {
					t.Fatalf("original timeout code lost: %v", err)
				}
			}
		})
	}
}

func TestResponsesLiveTextArrivesBeforeCompletionAndCancellationReapsHTTP(t *testing.T) {
	ended := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(ended)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"visible before completion\"}\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m := testResponsesModel(t, config.Provider{BaseURL: srv.URL, Model: "fixture"})
	sr, err := m.Stream(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sr.Close()
	first, err := sr.Recv()
	if err != nil || first.Content != "visible before completion" {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	cancel()
	_, err = sr.Recv()
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel cause lost: %v", err)
	}
	select {
	case <-ended:
	case <-time.After(time.Second):
		t.Fatal("cancelled stream kept its HTTP request alive")
	}
}

func TestResponsesSSEFramesAndFunctionDoneFallback(t *testing.T) {
	frames := ": keepalive\r\n\r\nevent: ignored\r\ndata: {\"type\":\"response.created\"}\r\n\r\n" +
		"event: response.output_item.added\r\ndata: {\"output_index\":0,\r\ndata: \"item\":{\"type\":\"function_call\",\"id\":\"item\",\"call_id\":\"call\",\"name\":\"read\",\"arguments\":\"\"}}\r\n\r\n" +
		`data: {"type":"response.function_call_arguments.done","output_index":0,"arguments":"{}"}` + "\n\n" +
		`data: {"type":"response.output_item.done","output_index":0,"item":{"type":"function_call","call_id":"call","name":"read","arguments":"{}"}}` + "\n\n" +
		`data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"function_call","call_id":"call","name":"read","arguments":"{}"}]}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, frames) }))
	defer srv.Close()
	m := testResponsesModel(t, config.Provider{BaseURL: srv.URL, Model: "fixture"})
	sr, err := m.Stream(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	parts, err := responsesReadAll(t, sr)
	if err != nil {
		t.Fatal(err)
	}
	out, err := schema.ConcatMessages(parts)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.ToolCalls) != 1 || out.ToolCalls[0].ID != "call" || out.ToolCalls[0].Function.Arguments != "{}" {
		t.Fatalf("calls=%+v", out.ToolCalls)
	}
}

func TestResponsesFunctionIdentityAndFinalArgumentsCannotChange(t *testing.T) {
	for _, tc := range []struct {
		final string
		want  string
	}{
		{`{"type":"response.output_item.done","item":{"type":"function_call","call_id":"other","name":"read","arguments":"{}"}}`, "identity changed"},
		{`{"type":"response.output_item.done","item":{"type":"function_call","call_id":"call","name":"read","arguments":"[]"}}`, "disagrees"},
		{`{"type":"response.completed","response":{"status":"completed","output":[{"type":"function_call","call_id":"call","name":"read","arguments":"[]"}]}}`, "disagrees"},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `data: {"type":"response.output_item.added","item":{"type":"function_call","call_id":"call","name":"read","arguments":"{}"}}`+"\n\n"+"data: "+tc.final+"\n\n")
		}))
		m := testResponsesModel(t, config.Provider{BaseURL: srv.URL, Model: "fixture"})
		sr, err := m.Stream(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		_, err = responsesReadAll(t, sr)
		srv.Close()
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("err=%v", err)
		}
	}
}

func TestResponsesHTTPTruncationRetainsTransportFailure(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusServiceUnavailable} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "10000")
			w.WriteHeader(status)
			fmt.Fprint(w, "short")
		}))
		m := testResponsesModel(t, config.Provider{BaseURL: srv.URL, Model: "fixture"})
		_, err := m.Generate(context.Background(), nil)
		if !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("generate err=%v", err)
		}
		sr, err := m.Stream(context.Background(), nil)
		if err == nil {
			_, err = responsesReadAll(t, sr)
		}
		if !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("stream err=%v", err)
		}
		srv.Close()
	}
}

func TestResponsesFailureAndCitationMetadataKeepSafeDisplayBoundaries(t *testing.T) {
	for _, raw := range []string{
		`{"status":"failed","error":{"message":"denied"}}`,
		`{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"}}`,
		`{"status":"queued"}`, `{}`,
	} {
		var response responsesResponse
		if err := json.Unmarshal([]byte(raw), &response); err != nil {
			t.Fatal(err)
		}
		if _, err := response.message(); err == nil {
			t.Fatalf("nonterminal response accepted: %s", raw)
		}
	}
	var response responsesResponse
	if err := json.Unmarshal([]byte(`{"status":"completed","output":[{"type":"message","content":[{"type":"refusal","refusal":"cannot comply"}]}]}`), &response); err != nil {
		t.Fatal(err)
	}
	msg, err := response.message()
	if err != nil || msg.Content != "cannot comply" || msg.ResponseMeta.FinishReason != "stop" {
		t.Fatalf("refusal=%+v err=%v", msg, err)
	}
	got := responsesCitations([]responsesCitation{{Type: "other", URL: "https://ignored.test"}, {Type: "url_citation", URL: "javascript:alert(1)"}, {Type: "url_citation", URL: "https://bad.test/%"}, {Type: "url_citation", URL: "https://example.test/a(b)", Title: "[x]\n"}, {Type: "url_citation", URL: "https://example.test/a(b)", Title: "duplicate"}, {Type: "url_citation", URL: "http://source.test"}})
	if got != "\n\n[\\[x\\] ](https://example.test/a%28b%29) · [http://source.test](http://source.test)" {
		t.Fatalf("unsafe citations=%q", got)
	}
	if got = responsesCitations(nil); got != "" {
		t.Fatal("invented citation")
	}
}

func TestResponsesClosingAnUndrainedReaderStopsFurtherPublication(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for range 64 {
			fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"chunk\"}\n\n")
		}
	}))
	defer srv.Close()
	m := testResponsesModel(t, config.Provider{BaseURL: srv.URL, Model: "fixture"})
	closedBody := make(chan struct{})
	base := m.client.Transport
	m.client.Transport = responsesRoundTripper(func(req *http.Request) (*http.Response, error) {
		resp, err := base.RoundTrip(req)
		if err == nil {
			resp.Body = &responsesObservedBody{ReadCloser: resp.Body, closed: closedBody}
		}
		return resp, err
	})
	sr, err := m.Stream(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = sr.Recv(); err != nil {
		t.Fatal(err)
	}
	sr.Close()
	// Closing a full pipe must release its blocked sender. The transport idle
	// timeout separately bounds a reader closed while waiting on network bytes.
	select {
	case <-closedBody:
	case <-time.After(time.Second):
		t.Fatal("undrained stream retained its response body")
	}
}

type responsesRoundTripper func(*http.Request) (*http.Response, error)

func (f responsesRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type responsesObservedBody struct {
	io.ReadCloser
	closed chan struct{}
}

func (b *responsesObservedBody) Close() error {
	err := b.ReadCloser.Close()
	close(b.closed)
	return err
}

func TestResponsesAllHostedReceiptsStayOutsideLocalToolCalls(t *testing.T) {
	var receipts []BuiltinToolEvent
	ctx := WithBuiltinToolObserver(context.Background(), func(e BuiltinToolEvent) { receipts = append(receipts, e) })
	body := `{"status":"completed","output":[{"type":"web_search_call","id":"web","status":"completed"},{"type":"web_search_call","id":"web","status":"completed"},{"type":"file_search_call","id":"file","status":"completed","queries":["knowledge"],"results":[{"file_id":"f_fixture"}]},{"type":"code_interpreter_call","id":"code","status":"completed","code":"print(2)","container_id":"cn_fixture","outputs":[{"type":"logs","logs":"2"}]},{"type":"web_search_call","status":"completed"},{"type":"file_search_call","id":"pending"}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) }))
	defer srv.Close()
	m := testResponsesModel(t, config.Provider{BaseURL: srv.URL, Model: "fixture"})
	out, err := m.Generate(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(receipts) != 3 || len(out.ToolCalls) != 0 {
		t.Fatalf("hosted receipts=%+v local=%+v", receipts, out.ToolCalls)
	}
	if !strings.Contains(string(receipts[1].Details), `"queries":["knowledge"]`) || !strings.Contains(string(receipts[2].Details), `"container_id":"cn_fixture"`) || !strings.Contains(string(receipts[2].Details), `"logs":"2"`) {
		t.Fatalf("provider execution details missing from receipts: %+v", receipts)
	}
}
