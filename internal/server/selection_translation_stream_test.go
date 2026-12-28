package server_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSelectionTranslationStreamsChineseBeforeExplanation(t *testing.T) {
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Stream bool
			Tools  []any
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil || !input.Stream || len(input.Tools) > 0 {
			t.Error("expected tool-free streaming request")
			http.Error(w, "private", 400)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"先保存。\",\"reasoning_content\":\"private\"}}]}\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
			return
		case <-time.After(5 * time.Second):
			t.Error("preview blocked behind final response")
			return
		}
		slashReply(w, true, map[string]any{"content": "\n\nEnglish: Save first."}, "stop")
	}))
	defer upstream.Close()
	defer unblock()
	h, _ := newRestartAskHTTPHarness(t, t.TempDir(), upstream.URL)
	h.json(http.MethodPut, "/api/settings", map[string]any{"swarm": map[string]bool{"selection_translation": true}}, http.StatusOK)
	req, _ := http.NewRequest("POST", h.srv.URL+"/api/threads/"+h.newThread()+"/translation", strings.NewReader(`{"text":"Save first.","translation_mode":"bilingual"}`))
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("expected SSE, got %d %v", res.StatusCode, res.Header)
	}
	br := bufio.NewReader(res.Body)
	var first string
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		first += line
		if line == "\n" {
			break
		}
	}
	if !strings.Contains(first, "delta") || !strings.Contains(first, "先保存。") || strings.Contains(first, "private") {
		t.Fatalf("preview %q", first)
	}
	unblock()
	rest, err := io.ReadAll(br)
	if err != nil || !strings.Contains(string(rest), "done") || !strings.Contains(string(rest), `先保存。\n\nEnglish: Save first.`) || strings.Contains(string(rest), "private") {
		t.Fatalf("terminal %q %v", rest, err)
	}
}

func TestSelectionTranslationStreamFailureAfterPreview(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		slashReply(w, true, map[string]any{"content": "只有中文译文。"}, "stop")
	}))
	defer upstream.Close()
	h, _ := newRestartAskHTTPHarness(t, t.TempDir(), upstream.URL)
	path := "/api/threads/" + h.newThread() + "/translation"
	for _, enabled := range []bool{false, true} {
		h.json(http.MethodPut, "/api/settings", map[string]any{"swarm": map[string]bool{"selection_translation": enabled}}, http.StatusOK)
		res, err := http.NewRequest("POST", h.srv.URL+path, strings.NewReader(`{"text":"A sentence.","translation_mode":"zh"}`))
		if err != nil {
			t.Fatal(err)
		}
		res.Header.Set("Accept", "text/event-stream")
		reply, err := http.DefaultClient.Do(res)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(reply.Body)
		reply.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		body := string(raw)
		if !enabled {
			if reply.StatusCode != 403 || strings.Contains(body, "event:") {
				t.Fatalf("unexpected streaming refusal %s", body)
			}
		} else if !strings.Contains(body, "event: error") || !strings.Contains(body, `"reason":"format"`) || !strings.Contains(body, `"replace":true`) || strings.Contains(body, "event: done") {
			t.Fatalf("terminal failure %s", body)
		}
	}
}
