package provider

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCallOutcomeThroughHTTPAdapters(t *testing.T) {
	const requestID = "0123456789abcdef0123456789abcdef"
	const chatTool = `{"index":0,"id":"a","type":"function","function":{"name":"read","arguments":"{}"}}`
	const responseTool = `{"id":"item","type":"function_call","call_id":"a","name":"read","arguments":"{}"}`
	for _, stream := range []bool{false, true} {
		for _, tc := range []struct {
			name                         string
			responses                    bool
			body, reason, signal, status string
			fails                        bool
		}{
			{"text", false, `{"content":"a quoted \"tool_calls\" sample"}`, "stop", "none", "", false},
			{"tool", false, `{"tool_calls":[` + chatTool + `]}`, "tool_calls", "decoded", "", false},
			{"length", false, `{"content":"truncated"}`, "length", "none", "", false},
			{"wrong envelope", false, `{"content":"other"}`, "stop", "unparsed", "", false},
			{"reason without calls", false, `{"content":"still waiting"}`, "tool_calls", "unparsed", "", false},
			{"malformed", false, `{"content":"unpublished","tool_calls":"invalid"}`, "stop", "unparsed", "", true},
			{"large frame", false, `{"content":"` + strings.Repeat("p", 9200) + `","tool_calls":[` + chatTool + `]}`, "tool_calls", "decoded", "", false},
			{"responses text", true, responsesTimeoutFixture, "stop", "none", "completed", false},
			{"responses tool", true, `{"id":"resp","status":"completed","output":[` + responseTool + `]}`, "tool_calls", "decoded", "completed", false},
			{"responses incomplete", true, `{"id":"resp","status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"output":[` + responseTool + `]}`, "max_output_tokens", "unparsed", "incomplete", true},
			{"responses malformed", true, `{"status":"completed","output":[{"type":"function_call","arguments":{}}]}`, "", "unparsed", "completed", true},
			{"responses refused", true, `{"id":"resp","status":"failed","error":{"message":"refused"}}`, "", "none", "failed", true},
			{"responses unknown", true, `{"id":"resp","status":"incomplete","incomplete_details":{"reason":"private-provider-text"}}`, "other", "none", "incomplete", true},
		} {
			t.Run(fmt.Sprintf("%s/stream=%t", tc.name, stream), func(t *testing.T) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("X-Request-ID", requestID)
					if stream {
						w.Header().Set("Content-Type", "text/event-stream")
					} else {
						w.Header().Set("Content-Type", "application/json")
					}
					switch {
					case tc.name == "wrong envelope":
						if stream {
							fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":%s,\"message\":{\"tool_calls\":[%s]},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", tc.body, chatTool)
						} else {
							fmt.Fprintf(w, `{"choices":[{"index":0,"message":%s,"delta":{"tool_calls":[%s]},"finish_reason":"stop"}]}`, tc.body, chatTool)
						}
					case tc.responses && stream:
						fmt.Fprintf(w, "data: {\"type\":\"response.%s\",\"response\":%s}\n\n", tc.status, tc.body)
					case tc.responses:
						fmt.Fprint(w, tc.body)
					case stream:
						fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":%s,\"finish_reason\":%q}]}\n\ndata: {\"choices\":[],\"usage\":{\"total_tokens\":9}}\n\ndata: [DONE]\n\n", tc.body, tc.reason)
					default:
						fmt.Fprintf(w, `{"choices":[{"index":0,"message":%s,"finish_reason":%q}]}`, tc.body, tc.reason)
					}
				}))
				defer srv.Close()
				m := singleDeadlineModel(t, srv.URL, tc.responses, 3*time.Second)
				var records sink
				m.rec = records.rec()
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				defer cancel()
				_, err := runResponsesTimeoutCall(ctx, m, stream)
				if (err != nil) != tc.fails {
					t.Fatalf("unexpected result: %v", err)
				}
				calls := records.all()
				if len(calls) != 1 {
					t.Fatalf("calls=%+v", calls)
				}
				c := calls[0]
				if c.RequestID != requestID || c.FinishReason != tc.reason || c.ResponseStatus != tc.status || c.ToolCallSignal != tc.signal || (c.Err != nil) != tc.fails {
					t.Errorf("record=%+v", c)
				}
			})
		}
	}
}

func TestOutcomeObservesOnlyStructuredToolFieldsAndBoundedMetadata(t *testing.T) {
	for _, tc := range []struct {
		name, raw, finish, signal string
	}{
		{"empty fields", `{"choices":[{"message":{"tool_calls":[ ],"function_call":null},"finish_reason":"stop"}]}`, "stop", "none"},
		{"legacy", `{"choices":[{"delta":{"function_call":{"name":"read"}},"finish_reason":null}]}`, "", "unparsed"},
		{"ignored shape", `{"choices":[{"message":{"tool_calls":[{}]},"finish_reason":"stop"}]}`, "stop", "unparsed"},
		{"private", `{"choices":[{"delta":{"content":"tool_calls"},"finish_reason":"sensitive-text"}]}`, "other", "none"},
		{"invalid", `{"tool_calls":`, "", "unknown"},
		{"too large", strings.Repeat("x", chatObservationLimit+1), "", "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := &callOutcome{}
			reader := chatObservation{outcome: o}
			reader.feed([]byte("data: "+tc.raw), true, true)
			reader.feed([]byte("\n"), false, true)
			reader.feed([]byte(": data: ignored\n"), false, true)
			var got CallRecord
			o.apply(&got)
			if got.FinishReason != tc.finish || got.ToolCallSignal != tc.signal || reader.data != nil || reader.skipped {
				t.Fatalf("record=%+v", got)
			}
		})
	}
}

func TestOutcomeRecordsOnlyReceivedTerminalsOnBrokenStreams(t *testing.T) {
	for _, tc := range []struct {
		wire, reason, status, signal string
		responses                    bool
	}{
		{`{"choices":[{"index":0,"delta":{"role":"assistant","content":"partial"},"finish_reason":null}]}`, "", "", "none", false},
		{`{"type":"response.function_call_arguments.delta","output_index":0,"delta":"{}"}`, "", "", "unparsed", true},
		{`{"type":"error","error":{"message":"failed","code":"server_error"}}`, "", "error", "none", true},
		{`{"type":"response.output_item.added","item":{"type":"function_call","name":"read","call_id":"call1"}}`, "", "", "decoded", true},
		{`{"type":"response.completed","response":{"status":"unrecognized"}}`, "", "unknown", "none", true},
		{`{"type":"response.completed","response":{"status":"completed","output":[{"type":"message","content":42}]}}`, "", "completed", "unknown", true},
		{`{"type":"response.output_item.done","item":42}`, "", "", "unknown", true},
		{`{"type":`, "", "", "unknown", true},
	} {
		t.Run(tc.wire, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-Request-ID", "untrusted")
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "data: %s\n\n", tc.wire)
			}))
			defer srv.Close()
			m := singleDeadlineModel(t, srv.URL, tc.responses, 3*time.Second)
			var records sink
			m.rec = records.rec()
			_, err := runResponsesTimeoutCall(t.Context(), m, true)
			if err == nil {
				t.Fatal("broken stream unexpectedly succeeded")
			}
			calls := records.all()
			if len(calls) != 1 {
				t.Fatalf("calls=%+v", calls)
			}
			c := calls[0]
			if c.Err == nil || c.FinishReason != tc.reason || c.RequestID != "" || c.ToolCallSignal != tc.signal || c.ResponseStatus != tc.status {
				t.Errorf("record=%+v", c)
			}
		})
	}
}

func TestCallOutcomeCloseDuringJSONRead(t *testing.T) {
	for range 8 {
		result := &callOutcome{}
		body := &chatJSONBody{ReadCloser: io.NopCloser(strings.NewReader(`{"choices":[{"finish_reason":"stop"}]}`)), chatObservation: chatObservation{outcome: result}}
		done := make(chan struct{})
		go func() {
			defer close(done)
			_, _ = io.Copy(io.Discard, body)
		}()
		if err := body.Close(); err != nil {
			t.Fatal(err)
		}
		<-done
		var got CallRecord
		result.apply(&got)
		if got.FinishReason != "" && got.FinishReason != "stop" {
			t.Fatalf("finish=%q", got.FinishReason)
		}
	}
}

func TestCallOutcomeCloseUnblocksTransport(t *testing.T) {
	reader, writer := io.Pipe()
	defer writer.Close()
	body := &chatJSONBody{ReadCloser: reader, chatObservation: chatObservation{outcome: &callOutcome{}}}
	done := make(chan error, 1)
	go func() { _, err := io.Copy(io.Discard, body); done <- err }()
	if _, err := writer.Write([]byte("{")); err != nil {
		t.Fatal(err)
	}
	closed := make(chan error, 1)
	go func() { closed <- body.Close() }()
	select {
	case err := <-closed:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("observer blocked transport close")
	}
	select {
	case err := <-done:
		if err != io.ErrClosedPipe {
			t.Fatalf("read error=%v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("transport still blocked")
	}
}
