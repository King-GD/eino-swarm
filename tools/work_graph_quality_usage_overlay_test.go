//go:build ignore

package provider

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

func TestGraphQualityTransportOptsIntoUsageOnlyForStreamingChat(t *testing.T) {
	for _, tc := range []struct {
		name, path, payload, effort string
		optsIn, changes             bool
		compressed                  bool
	}{
		{"chat stream absent option", "chat/completions", `{"model":"fixture-model","stream":true,"temperature":0.25}`, "", true, true, false},
		{"chat stream preserve other options", "chat/completions", `{"model":"fixture-model","stream":true,"reasoning_effort":"low","stream_options":{"include_usage":false,"other":[1,"two"]},"messages":[{"role":"user","content":"test"}],"tools":[]}`, "low", true, true, false},
		{"chat stream already opted in", "chat/completions", `{ "model":"fixture-model", "stream":true,"stream_options":{"include_usage":true} }`, "", true, false, false},
		{"chat nonstream omits arbitrary effort", "chat/completions", `{ "model":"fixture-model", "stream":false,"reasoning_effort":"fixture-unknown","stream_options":{"include_usage":false} }`, "", false, false, false},
		{"responses stream uses its own effort field", "responses", `{ "model":"fixture-model", "stream":true,"reasoning_effort":"high","reasoning":{"effort":"none"},"stream_options":{"include_usage":false} }`, "none", false, false, false},
		{"responses cannot use chat effort field", "responses", `{"model":"fixture-model","reasoning_effort":"medium","reasoning":{"effort":42}}`, "", false, false, false},
		{"chat stream gzip uses its own effort field", "chat/completions", `{"model":"fixture-model","stream":true,"reasoning_effort":"high","reasoning":{"effort":"none"},"tools":[{"type":"synthetic_fixture"}]}`, "high", true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start := len(GraphQualityTransportReceipts())
			raw := []byte(tc.payload)
			if tc.compressed {
				var err error
				raw, err = gzipResponsesBody(raw)
				if err != nil {
					t.Fatal(err)
				}
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				var source io.Reader = req.Body
				if tc.compressed {
					decoded, err := gzip.NewReader(req.Body)
					if err != nil {
						t.Error(err)
						http.Error(w, "invalid fixture", 400)
						return
					}
					defer decoded.Close()
					source = decoded
				}
				actual, err := io.ReadAll(source)
				if err != nil || req.Header.Get("X-Local-Fixture") != "unchanged" {
					t.Error("request headers or body changed unexpectedly", err)
				}
				if tc.changes {
					var before, after map[string]any
					if json.Unmarshal([]byte(tc.payload), &before) != nil || json.Unmarshal(actual, &after) != nil {
						t.Error("request did not contain valid JSON")
					} else {
						options, ok := before["stream_options"].(map[string]any)
						if !ok {
							options = make(map[string]any)
							before["stream_options"] = options
						}
						options["include_usage"] = true
						if !reflect.DeepEqual(before, after) {
							t.Error("request changed fields outside the usage opt-in")
						}
					}
				} else if string(actual) != tc.payload {
					t.Error("unmodified request must preserve exact bytes")
				}
				fmt.Fprint(w, `{"usage":{"input_tokens":7,"output_tokens":3}}`)
			}))
			defer server.Close()
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+"/v1/"+tc.path, bytes.NewReader(raw))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("X-Local-Fixture", "unchanged")
			if tc.compressed {
				req.Header.Set("Content-Encoding", "gzip")
			}
			resp, err := chatHTTPClient(time.Second, time.Second).Do(req)
			if err != nil {
				t.Fatal(err)
			}
			_, err = io.Copy(io.Discard, resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			if err := resp.Body.Close(); err != nil {
				t.Fatal(err)
			}
			receipt := GraphQualityTransportReceipts()[start]
			optedIn := receipt.ChatStreamIncludeUsage != nil && *receipt.ChatStreamIncludeUsage
			if receipt.Model != "fixture-model" || optedIn != tc.optsIn || receipt.ReasoningEffort != tc.effort {
				t.Fatalf("unexpected request option receipt: %+v", receipt)
			}
		})
	}
}

func TestGraphQualityTransportObservesPhysicalJSONAndSSEUsageWithoutChangingBytes(t *testing.T) {
	ptr := func(n int) *int { return &n }
	for _, tc := range []struct {
		name, path, contentType, wire string
		input, output                 *int
	}{
		{"chat json zero", "/chat/completions", "application/json",
			`{"model":"fixture-model","choices":[],"usage":{"prompt_tokens":9,"completion_tokens":0}}`, ptr(9), ptr(0)},
		{"responses direct json", "/responses", "application/json",
			`{"object":"response","usage":{"input_tokens":12,"output_tokens":5}}`, ptr(12), ptr(5)},
		{"json preserves null separately", "/responses", "application/json",
			`{"response":{"usage":{"input_tokens":0,"output_tokens":null}}}`, ptr(0), nil},
		{"json rejects contradictory aliases", "/chat/completions", "application/json",
			`{"usage":{"input_tokens":5,"prompt_tokens":6,"completion_tokens":2}}`, nil, ptr(2)},
		{"json rejects a string without losing zero", "/chat/completions", "application/json",
			`{"usage":{"prompt_tokens":"9","completion_tokens":0}}`, nil, ptr(0)},
		{"chat SSE counts only own top-level usage", "/chat/completions", "text/event-stream; charset=utf-8",
			"data: {\"choices\":[{\"delta\":{\"content\":\"usage: prompt_tokens 40\"}}]}\r\n\r\n" +
				"data: {\"choices\":[],\"usage\":{\"prompt_tokens\":31,\r\ndata: \"completion_tokens\":0}}\r\n\r\n" +
				"data: [DONE]\r\n\r\n", ptr(31), ptr(0)},
		{"responses SSE final report", "/responses", "text/event-stream",
			"data: {\"type\":\"response.created\",\"response\":{\"status\":\"in_progress\",\"usage\":{\"input_tokens\":2,\"output_tokens\":0}}}\n\n" +
				"data: {\"type\":\"response.completed\",\"response\":{\"usage\":{\"input_tokens\":8,\"output_tokens\":7}}}\n\n", ptr(8), ptr(7)},
		{"responses SSE only nonterminal usage", "/responses", "text/event-stream",
			"data: {\"type\":\"response.created\",\"response\":{\"status\":\"in_progress\",\"usage\":{\"input_tokens\":2,\"output_tokens\":0}}}\n\n", nil, nil},
		{"responses SSE untyped report", "/responses", "text/event-stream",
			"data: {\"response\":{\"usage\":{\"input_tokens\":8,\"output_tokens\":0}}}\n\n", ptr(8), ptr(0)},
		{"malformed JSON unknown", "/responses", "application/json",
			`{"usage":{"input_tokens":12,"output_tokens":5}`, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start := len(GraphQualityTransportReceipts())
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				var input struct{ Model string }
				if req.URL.Path != "/v1"+tc.path || json.NewDecoder(req.Body).Decode(&input) != nil || input.Model != "fixture-model" {
					t.Error("transport altered the original request")
				}
				w.Header().Set("Content-Type", tc.contentType)
				fmt.Fprint(w, tc.wire)
			}))
			defer server.Close()
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+"/v1"+tc.path,
				bytes.NewReader([]byte(`{"model":"fixture-model"}`)))
			if err != nil {
				t.Fatal(err)
			}
			response, err := chatHTTPClient(time.Second, time.Second).Do(req)
			if err != nil {
				t.Fatal(err)
			}
			got := bytes.Buffer{}
			fragment := make([]byte, 3)
			for {
				n, err := response.Body.Read(fragment)
				got.Write(fragment[:n])
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := response.Body.Close(); err != nil {
				t.Fatal(err)
			}
			if got.String() != tc.wire {
				t.Fatal("usage observer modified response bytes")
			}
			receipts := GraphQualityTransportReceipts()[start:]
			if len(receipts) != 1 || receipts[0].Model != "fixture-model" || receipts[0].Status != http.StatusOK {
				t.Fatalf("expected one exact physical receipt, got %+v", receipts)
			}
			if !graphQualityEqualCount(receipts[0].InputTokens, tc.input) || !graphQualityEqualCount(receipts[0].OutputTokens, tc.output) {
				t.Fatalf("token receipt mismatch: got {%v, %v} expect {%v, %v}", receipts[0].InputTokens, receipts[0].OutputTokens, tc.input, tc.output)
			}
		})
	}
}

func graphQualityEqualCount(actual, expected *int) bool {
	if actual == nil || expected == nil {
		return actual == expected
	}
	return *actual == *expected
}

func TestGraphQualityTransportLeavesUnreadSSEUsageUnknownOnConsumerClose(t *testing.T) {
	start := len(GraphQualityTransportReceipts())
	chunk := "data: {\"choices\":[{\"delta\":{\"content\":\"first\"}}]}\n\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, chunk)
		w.(http.Flusher).Flush()
		<-req.Context().Done()
	}))
	defer server.Close()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+"/v1/chat/completions",
		bytes.NewReader([]byte(`{"model":"fixture-model"}`)))
	if err != nil {
		t.Fatal(err)
	}
	response, err := chatHTTPClient(time.Second, time.Second).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	first := make([]byte, len(chunk))
	if _, err := io.ReadFull(response.Body, first); err != nil || string(first) != chunk {
		t.Fatalf("unexpected first event %q, %v", first, err)
	}
	if err := response.Body.Close(); err != nil {
		t.Fatal(err)
	}
	receipt := GraphQualityTransportReceipts()[start]
	if receipt.InputTokens != nil || receipt.OutputTokens != nil {
		t.Fatal("unread usage must remain unknown")
	}
}
