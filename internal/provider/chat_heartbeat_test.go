package provider

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"time"

	openai "github.com/meguminnnnnnnnn/go-openai"
)

func TestChatStreamHeartbeatsDoNotExhaustTheDecoder(t *testing.T) {
	for _, tc := range []struct {
		name      string
		heartbeat string
	}{
		{name: "many standard comment frames", heartbeat: strings.Repeat(": still working\r\n\r\n", 302)},
		{name: "comment larger than one read buffer", heartbeat: ":" + strings.Repeat("x", 16<<10) + "\n\n"},
		{name: "empty data frame", heartbeat: "data:\n\n"},
		{name: "whitespace data frame", heartbeat: "data: \t \r\n\r\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				requests.Add(1)
				w.Header().Set("Content-Type", "text/event-stream")
				// Simulate a quiet hosted/model phase, then an answer and its
				// terminator on the same original request.
				_, _ = fmt.Fprint(w, tc.heartbeat, backoffChunk, "data: [DONE]\n\n")
			}))
			defer server.Close()
			pool := backoffPool(server.URL)
			build, err := pool.ModelBuilder(t.Context(), "fixture", "fixture-model", "", nil)
			if err != nil {
				t.Fatal(err)
			}
			reader, err := build("manager", "manager").Stream(t.Context(), backoffMessages())
			if err != nil {
				t.Fatal(err)
			}
			defer reader.Close()
			out, err := reader.Recv()
			if err != nil || out == nil || out.Content != "ready" {
				t.Fatalf("heartbeat interrupted the original model reply: %+v, %v", out, err)
			}
			if _, err := reader.Recv(); !errors.Is(err, io.EOF) {
				t.Fatalf("request did not reach normal completion: %v", err)
			}
			if got := requests.Load(); got != 1 {
				t.Fatalf("heartbeat caused a replay: %d requests", got)
			}
		})
	}
}

func TestChatHeartbeatsRetainRealStreamFailures(t *testing.T) {
	for _, tc := range []struct {
		name, tail  string
		wantContent bool
		wantErr     string
	}{
		{name: "malformed", tail: "data: <not JSON>\n\n", wantErr: "invalid character"},
		{name: "truncated after content", tail: backoffChunk, wantContent: true, wantErr: "unexpected EOF"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = fmt.Fprint(w, ": still working\n\ndata: \t\n\n", tc.tail)
			}))
			defer server.Close()
			pool := backoffPool(server.URL)
			build, err := pool.ModelBuilder(t.Context(), "fixture", "fixture-model", "", nil)
			if err != nil {
				t.Fatal(err)
			}
			reader, err := build("manager", "manager").Stream(t.Context(), backoffMessages())
			if err != nil {
				t.Fatal(err)
			}
			defer reader.Close()
			if tc.wantContent {
				out, err := reader.Recv()
				if err != nil || out == nil || out.Content != "ready" {
					t.Fatalf("missing content before the terminal failure: %+v, %v", out, err)
				}
			}
			if _, err := reader.Recv(); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("lost real stream failure: %v", err)
			}
		})
	}
}

func TestChatHeartbeatFilterRetainsDiagnosticAndPartialDataWithReadError(t *testing.T) {
	transportErr := errors.New("fixture transport failure")
	for _, tc := range []struct{ name, wire, want string }{
		{
			name: "comment then meaningful partial line",
			wire: ": ready\r\n\r\ndata:   \r\n\r\n" + strings.Repeat("x", 15) + ": from the payload\n" + "data: {",
			want: strings.Repeat("x", 15) + ": from the payload\n" + "data: {",
		},
		{
			name: "unterminated comment passes through the transport error",
			wire: ": " + strings.Repeat("x", 81),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := iotest.OneByteReader(io.MultiReader(strings.NewReader(tc.wire), iotest.ErrReader(transportErr)))
			prior := io.NopCloser(raw)
			body := &chatHeartbeatBody{ReadCloser: prior, reader: bufio.NewReaderSize(prior, 16)}
			if n, err := body.Read(nil); n != 0 || err != nil {
				t.Fatalf("zero-length read touched the transport: %d, %v", n, err)
			}
			got, err := io.ReadAll(iotest.OneByteReader(body))
			if !errors.Is(err, transportErr) || string(got) != tc.want {
				t.Fatalf("changed meaningful bytes or error: %q, %v", got, err)
			}
		})
	}
}

func TestChatHeartbeatFilterKeepsAnErrorFrameBoundaryBeforeSocketClose(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, ": active\n\ndata: {\"error\":{\"code\":\"fixture_error\",\"message\":\"fixture refused the answer\"}}\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	pool := backoffPool(server.URL)
	build, err := pool.ModelBuilder(ctx, "fixture", "fixture-model", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := build("manager", "manager").Stream(ctx, backoffMessages())
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	_, err = reader.Recv()
	var api *openai.APIError
	if ctx.Err() != nil || !errors.As(err, &api) || api.Code != "fixture_error" {
		t.Fatalf("explicit error did not arrive before socket closure: %v", err)
	}
}
