package provider

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCompleteFixedChatUsesTheExclusiveRoute(t *testing.T) {
	var path, auth, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		auth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"译文"}}]}`))
	}))
	defer srv.Close()

	p := New(configFor(t, true))
	src := accountSourceFor(t, srv.URL, "secret-token", "conversation")
	src.SetRoles([]AccountRole{{ID: "conversation", Enabled: true}, {ID: "translation", Enabled: true, Label: "翻译"}})
	p.SetAccountSource(src)
	got, err := p.CompleteFixedChat(context.Background(), src.ID(), "translation", "system", "source", 32)
	if err != nil {
		t.Fatal(err)
	}
	if got != "译文" || path != "/translations" || auth != "Bearer secret-token" {
		t.Fatalf("result %q path %s auth %q", got, path, auth)
	}
	if strings.Contains(body, `"tools"`) || !strings.Contains(body, `"model":"translation"`) || !strings.Contains(body, `"stream":false`) || !strings.Contains(body, `"max_tokens":32`) {
		t.Fatalf("body %s", body)
	}
}

func TestCompleteFixedChatHidesTheUpstreamBody(t *testing.T) {
	const secret = "upstream-secret-body"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, secret, http.StatusBadGateway)
	}))
	defer srv.Close()

	p := New(configFor(t, true))
	src := accountSourceFor(t, srv.URL, "secret-token", "conversation")
	src.SetRoles([]AccountRole{{ID: "title", Enabled: true}})
	p.SetAccountSource(src)
	_, err := p.CompleteFixedChat(context.Background(), src.ID(), "title", "system", "source", 0)
	if HTTPStatus(err) != http.StatusBadGateway || strings.Contains(err.Error(), secret) {
		t.Fatalf("error %v", err)
	}
}

func TestStreamFixedTranslationOnlyExposesVisibleContent(t *testing.T) {
	const data = "data: "
	const done = "data: [DONE]\n\n"
	const first = `{"choices":[{"delta":{"content":"译文","reasoning_content":"private"}}]}` + "\n\n"
	for _, tc := range []struct {
		name, body string
		succeed    bool
	}{
		{"complete", ": heartbeat\n\n" + data + first + data + `{"choices":[]}` + "\n\n" + done, true},
		{"incomplete", data + first, false},
		{"tool", data + `{"choices":[{"delta":{"tool_calls":[{}]}}]}` + "\n\n" + done, false},
		{"error", data + `{"error":{"message":"private"}}` + "\n\n" + done, false},
		{"limit", data + `{"choices":[{"finish_reason":"length"}]}` + "\n\n" + done, false},
		{"callback", data + first + done, false},
		{"scanner", data + strings.Repeat("x", maxFixedChatBytes), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var visible string
			got, err := readFixedTranslation(strings.NewReader(tc.body), func(part string) error {
				if tc.name == "callback" {
					return context.Canceled
				}
				visible += part
				return nil
			})
			if (err == nil) != tc.succeed || tc.succeed && (visible != "译文" || got != visible) || strings.Contains(visible, "private") || err != nil && strings.Contains(err.Error(), "private") {
				t.Fatalf("got %q and %q, err=%v", got, visible, err)
			}
		})
	}
}

func TestStreamFixedTranslationUsesExclusivePath(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/translations" || r.Header.Get("Accept") != "text/event-stream" || r.Header.Get("Authorization") != "Bearer fixture" || !strings.Contains(string(raw), `"stream":true`) {
			t.Error("wrong translation route")
		}
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		_, _ = io.WriteString(w, `data: {"choices":[{"delta":{"content":"译"}}]}`+"\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	p := New(configFor(t, true))
	src := accountSourceFor(t, srv.URL, "fixture", "conversation")
	src.SetRoles([]AccountRole{{ID: "translation", Enabled: true}})
	p.SetAccountSource(src)
	emit := func(string) error { return nil }
	if _, err := p.StreamFixedTranslation(t.Context(), "missing", "system", "input", 80, emit); err != ErrModelPolicy {
		t.Fatal(err)
	}
	got, err := p.StreamFixedTranslation(t.Context(), src.ID(), "system", "input", 80, emit)
	if got != "译" || err != nil {
		t.Fatal(got, err)
	}
}

func TestFixedChatRefusesInvalidRoutesAndIncompleteBodies(t *testing.T) {
	cfg := configFor(t, true)
	p := New(cfg)
	if _, err := p.CompleteFixedChat(t.Context(), "", "other", "", "", 1); err == nil {
		t.Fatal("accepted unknown role")
	}
	release, ok := p.TryHoldModelPolicy()
	if !ok {
		t.Fatal("policy lock")
	}
	_, err := p.CompleteFixedChat(t.Context(), "", "translation", "", "", 1)
	release()
	if err != ErrModelPolicy {
		t.Fatal(err)
	}
	for _, id := range []string{accountTestID, "no-such-provider"} {
		if _, err := p.CompleteFixedChat(t.Context(), id, "translation", "", "", 1); err == nil {
			t.Fatal("accepted missing source")
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = io.WriteString(w, "{")
	}))
	defer srv.Close()
	for _, base := range []string{"", "://invalid", srv.URL} {
		cfg.Models.Providers[0].BaseURL = base
		p = New(cfg)
		if _, err := p.CompleteFixedChat(t.Context(), cfg.Models.Default, "translation", "", "", 1); err == nil {
			t.Fatalf("accepted %q", base)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := p.CompleteFixedChat(ctx, cfg.Models.Default, "translation", "", "", 1); err == nil {
		t.Fatal("ignored cancellation")
	}
}
