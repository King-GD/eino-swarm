package server_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/server"
)

func TestNotePolishStreamsActualStagesBeforeReturningThePreview(t *testing.T) {
	entered, startOutput, finishOutput := make(chan struct{}, 1), make(chan struct{}), make(chan struct{})
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entered <- struct{}{}
		select {
		case <-startOutput:
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		write := func(delta map[string]string, finish any) {
			raw, _ := json.Marshal(map[string]any{"id": "preview", "choices": []map[string]any{{"index": 0, "delta": delta, "finish_reason": finish}}})
			_, _ = fmt.Fprintf(w, "data: %s\n\n", raw)
			w.(http.Flusher).Flush()
		}
		write(map[string]string{"role": "assistant", "content": `{"edits":[`}, nil)
		select {
		case <-finishOutput:
			write(map[string]string{"content": `{"index":1,"text":"Publish notes only after their approval.","reason":"Makes the timing of approval explicit before publication."}]}`}, nil)
			write(nil, "stop")
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(fixture.Close)
	h := notePolishHTTPHarness(t, fixture.URL)
	path, saved := notePolishSavedFixture(t, h)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	res, err := h.srv.Client().Do(notePolishHTTPRequest(t, ctx, h.srv.URL+path+"/polish", saved["rev"].(string), true))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "text/event-stream" || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("preview stream returned %d %v", res.StatusCode, res.Header)
	}
	frames := bufio.NewScanner(res.Body)
	assertNotePolishPhase(t, frames, "reading")
	assertNotePolishPhase(t, frames, "waiting")
	waitSideChatSignal(t, entered, "waiting model request")
	close(startOutput)
	assertNotePolishPhase(t, frames, "generating")
	close(finishOutput)
	assertNotePolishPhase(t, frames, "validating")
	done := readNotePolishFrame(t, frames, "done")
	if done["rev"] != saved["rev"] || !reflect.DeepEqual(done["entries"], []any{"Publish notes only after their approval."}) ||
		!reflect.DeepEqual(done["reasons"], map[string]any{"1": "Makes the timing of approval explicit before publication."}) || frames.Scan() || frames.Err() != nil {
		t.Fatalf("preview stream did not reach a single complete result: %+v, err=%v", done, frames.Err())
	}
	assertNotePolishSourceUnchanged(t, h, path, saved)
}

func TestNotePolishTimeoutCancelsTheProviderAndReturnsARetryableError(t *testing.T) {
	entered, canceled := make(chan struct{}, 1), make(chan struct{}, 1)
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			t.Error(err)
			return
		}
		entered <- struct{}{}
		<-r.Context().Done()
		canceled <- struct{}{}
	}))
	t.Cleanup(fixture.Close)
	h := notePolishHTTPHarness(t, fixture.URL)
	path, saved := notePolishSavedFixture(t, h)
	for _, mode := range []string{"stream", "json", "close"} {
		t.Run(mode, func(t *testing.T) {
			stream := mode != "json"
			var logs strings.Builder
			srv, err := server.New(server.Options{Engine: h.app.Engine, Logger: slog.New(slog.NewTextHandler(&logs, nil))})
			if err != nil {
				t.Fatal(err)
			}
			// Inject the same cause as the feature deadline once the real provider
			// request is blocked. This tests the completed HTTP exchange without
			// spending a minute of wall time on each transport.
			ctx, cancel := context.WithCancelCause(t.Context())
			defer cancel(context.Canceled)
			req := notePolishHTTPRequest(t, ctx, path+"/polish", saved["rev"].(string), stream)
			res := &notePolishRecorder{ResponseRecorder: httptest.NewRecorder(), flushed: make(chan struct{}, 4)}
			finished := make(chan struct{})
			go func() {
				defer close(finished)
				srv.Handler().ServeHTTP(res, req)
			}()
			waitSideChatSignal(t, entered, "preview model submission")
			if stream {
				waitSideChatSignal(t, res.flushed, "reading phase flush")
				waitSideChatSignal(t, res.flushed, "waiting phase flush")
			}
			if mode == "close" {
				cancel(context.Canceled)
			} else {
				cancel(engine.ErrNotePolishTimeout)
			}
			waitSideChatSignal(t, finished, "preview response after cancellation")
			waitSideChatSignal(t, canceled, "preview model cancellation")
			var body map[string]any
			if stream {
				frames := bufio.NewScanner(res.Body)
				assertNotePolishPhase(t, frames, "reading")
				assertNotePolishPhase(t, frames, "waiting")
				if mode == "close" {
					if logs.Len() != 0 || frames.Scan() || frames.Err() != nil {
						t.Fatalf("normal close wrote a failure or a further phase: %q", logs.String())
					}
					return
				}
				body = readNotePolishFrame(t, frames, "error")
				if res.Code != http.StatusOK || body["status"] != float64(http.StatusGatewayTimeout) || frames.Scan() || frames.Err() != nil {
					t.Fatalf("stream did not terminate with a timeout: %d %v", res.Code, body)
				}
			} else if err := json.NewDecoder(res.Body).Decode(&body); err != nil || res.Code != http.StatusGatewayTimeout {
				t.Fatalf("JSON fallback did not report timeout: %d %v %v", res.Code, body, err)
			}
			if body["code"] != "note_polish_timeout" || body["error"] != "The note preview timed out. Try again." || !strings.Contains(logs.String(), "phase=") || !strings.Contains(logs.String(), "ms=") || strings.Contains(logs.String(), saved["text"].(string)) {
				t.Fatalf("timeout lost safe diagnostics or retry semantics: body=%v, logs=%q", body, logs.String())
			}
			assertNotePolishSourceUnchanged(t, h, path, saved)
		})
	}
}

func TestNotePolishStreamsMissingProjectsAndRevisionConflictsAsTerminalErrors(t *testing.T) {
	h := newHarness(t)
	path, saved := notePolishSavedFixture(t, h)
	for _, tc := range []struct {
		path, code string
		status     int
	}{
		{path + "/polish", "conflict", http.StatusConflict},
		{"/api/projects/pj_absent/memory/polish", "not_found", http.StatusNotFound},
	} {
		t.Run(tc.code, func(t *testing.T) {
			req := notePolishHTTPRequest(t, t.Context(), tc.path, "older-revision", true)
			res := httptest.NewRecorder()
			h.app.Server.Handler().ServeHTTP(res, req)
			frames := bufio.NewScanner(res.Body)
			assertNotePolishPhase(t, frames, "reading")
			body := readNotePolishFrame(t, frames, "error")
			if res.Code != http.StatusOK || body["code"] != tc.code || body["status"] != float64(tc.status) || frames.Scan() || frames.Err() != nil {
				t.Fatalf("stream lost classified preview refusal: %d %v", res.Code, body)
			}
			if tc.code == "conflict" && !reflect.DeepEqual(body["memory"], saved) {
				t.Fatalf("conflict lost current notes: %+v", body)
			}
			if tc.code == "not_found" && (body["request_id"] == "" || body["request_id"] == nil || body["record_id"] != "pj_absent") {
				t.Fatalf("missing project lost request correlation: %+v", body)
			}
		})
	}
}

type notePolishRecorder struct {
	*httptest.ResponseRecorder
	flushed chan struct{}
}

func (r *notePolishRecorder) Flush() {
	r.ResponseRecorder.Flush()
	r.flushed <- struct{}{}
}

func notePolishHTTPHarness(t *testing.T, endpoint string) *harness {
	t.Helper()
	for _, key := range []string{"OPENAI_BASE_URL", "OPENAI_API_KEY", "OPENAI_MODEL"} {
		t.Setenv(key, "")
	}
	h, _ := newRestartAskHTTPHarness(t, t.TempDir(), endpoint)
	return h
}

func notePolishSavedFixture(t *testing.T, h *harness) (string, map[string]any) {
	t.Helper()
	id := h.newProject(map[string]any{"name": "Notes with meaningful waiting"})["id"].(string)
	path := "/api/projects/" + id + "/memory"
	saved := h.json(http.MethodPut, path, map[string]any{"text": "Only publish approved notes."}, http.StatusOK)["memory"].(map[string]any)
	return path, saved
}

func assertNotePolishSourceUnchanged(t *testing.T, h *harness, path string, saved map[string]any) {
	t.Helper()
	got := h.json(http.MethodGet, path, nil, http.StatusOK)["memory"].(map[string]any)["memory"]
	if !reflect.DeepEqual(got, saved) {
		t.Fatalf("preview changed saved notes: %v", got)
	}
}

func notePolishHTTPRequest(t *testing.T, ctx context.Context, path, rev string, stream bool) *http.Request {
	t.Helper()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, path, strings.NewReader(fmt.Sprintf("{\"rev\":%q}", rev)))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	if stream {
		request.Header.Set("Accept", "text/event-stream")
	}
	return request
}

func assertNotePolishPhase(t *testing.T, frames *bufio.Scanner, phase string) {
	t.Helper()
	if body := readNotePolishFrame(t, frames, "phase"); !reflect.DeepEqual(body, map[string]any{"phase": phase}) {
		t.Fatalf("preview phase %q did not arrive on its own: %+v", phase, body)
	}
}

func readNotePolishFrame(t *testing.T, frames *bufio.Scanner, kind string) map[string]any {
	t.Helper()
	if !frames.Scan() || frames.Text() != "event: "+kind {
		t.Fatalf("wanted %s frame, got %q: %v", kind, frames.Text(), frames.Err())
	}
	var body map[string]any
	if !frames.Scan() || json.Unmarshal([]byte(strings.TrimPrefix(frames.Text(), "data: ")), &body) != nil || !frames.Scan() || frames.Text() != "" {
		t.Fatalf("malformed %s frame: %q: %v", kind, frames.Text(), frames.Err())
	}
	return body
}
