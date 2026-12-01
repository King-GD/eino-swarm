package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/app"
	"github.com/LubyRuffy/eino-swarm/internal/remote"
	"github.com/LubyRuffy/eino-swarm/internal/server"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

const catalogRefreshPath = "/api/models/refresh"

func TestDisabledProviderKeepsSettingsAndExistingThreadThroughLogout(t *testing.T) {
	var discoveries, calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture-key" {
			http.Error(w, "wrong credential", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v1/models":
			discoveries.Add(1)
			_, _ = io.WriteString(w, `{"data":[{"id":"studio-chat"}]}`)
		case "/v1/chat/completions":
			var body struct {
				Stream bool
				Model  string
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Model != "studio-chat" {
				http.Error(w, "wrong model", http.StatusBadRequest)
				return
			}
			calls.Add(1)
			slashReply(w, body.Stream, map[string]any{"role": "assistant", "content": "Still using the stored model."}, "stop")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(upstream.Close)

	dataDir := t.TempDir()
	var id string
	if !t.Run("settings and account catalog", func(t *testing.T) {
		ah := startAccountHarness(t, true, true, app.Options{DataDir: dataDir})
		ah.waitAccount(remote.AccountReady)
		ah.json("PUT", "/api/settings", map[string]any{
			"swarm": map[string]any{"auto_title": false, "schedule_answer_check": false},
			"models": map[string]any{
				"default": "studio", "default_source": "provider",
				"bindings": map[string]any{"conversation": map[string]string{"provider_id": "studio", "model": "studio-chat"}},
				"providers": []map[string]any{{"id": "studio", "base_url": upstream.URL + "/v1", "api_key": "fixture-key",
					"model": "studio-chat", "catalog": []string{"studio-chat", "studio-saved"}, "model_context": map[string]int{"studio-saved": 16384}}},
			},
		}, http.StatusOK)
		created := ah.json("POST", "/api/threads", map[string]string{"title": "Existing local chat"}, http.StatusCreated)
		id = created["thread"].(map[string]any)["id"].(string)
		models := ah.json("GET", "/api/settings", nil, http.StatusOK)["settings"].(map[string]any)["models"].(map[string]any)
		row := models["providers"].([]any)[0].(map[string]any)
		row["enabled"] = false
		ah.json("PUT", "/api/settings", map[string]any{"models": models}, http.StatusOK)
		ah.json("PUT", "/api/settings", map[string]any{"ui": map[string]any{"locale": "en"}}, http.StatusOK)
		got := ah.json("GET", "/api/settings", nil, http.StatusOK)["settings"].(map[string]any)["models"].(map[string]any)
		saved := got["providers"].([]any)[0].(map[string]any)
		if got["default"] != "studio" || saved["enabled"] != false || saved["has_api_key"] != true ||
			saved["base_url"] != upstream.URL+"/v1" || saved["model"] != "studio-chat" || len(saved["catalog"].([]any)) != 2 {
			t.Fatalf("settings round trip lost the disabled provider or its configuration: %v", saved)
		}
		catalog := ah.json("GET", "/api/models", nil, http.StatusOK)
		rows := catalog["models"].([]any)
		if catalog["default"] != accountSourceID || !slices.ContainsFunc(rows, func(value any) bool {
			row := value.(map[string]any)
			return row["catalog_group"] == "third_party" && row["model"] == "partner-chat" && row["ready"] == true
		}) || slices.ContainsFunc(rows, func(value any) bool {
			return value.(map[string]any)["provider_id"] == "studio"
		}) {
			t.Fatalf("wrong catalog for an account with a disabled personal default: %v", catalog)
		}
		ah.json("POST", catalogRefreshPath, nil, http.StatusNoContent)
		if got := discoveries.Load(); got != 0 {
			t.Fatalf("composer refresh probed the disabled endpoint %d times", got)
		}
		ah.json("POST", "/api/models/discover", map[string]string{"provider_id": "studio"}, http.StatusOK)
		if discoveries.Load() != 1 {
			t.Fatal("manual Discover did not use the stored endpoint and API key")
		}
		ah.json("POST", "/api/remote/logout", map[string]any{}, http.StatusOK)
		empty := ah.json("GET", "/api/models", nil, http.StatusOK)
		if empty["default"] != "" || len(empty["models"].([]any)) != 0 {
			t.Fatalf("logout silently enabled a model: %v", empty)
		}
		meta := ah.json("GET", "/api/meta", nil, http.StatusOK)
		if meta["configured"] != false || meta["default_provider"] != "" {
			t.Fatalf("logout did not report the lack of a default: %v", meta)
		}
		noRoute := ah.json("POST", "/api/threads", map[string]string{"title": "New chat"}, http.StatusBadRequest)
		if !strings.Contains(noRoute["error"].(string), "enable a provider") {
			t.Fatalf("missing guidance to re-enable a provider: %v", noRoute)
		}
	}) {
		return
	}

	t.Run("restart and existing thread", func(t *testing.T) {
		a, err := app.New(app.Options{DataDir: dataDir, Mode: server.ModeWeb, NoAssets: true})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { a.Shutdown(context.Background()) })
		ts := httptest.NewServer(a.Server.Handler())
		t.Cleanup(ts.Close)
		h := &harness{t: t, app: a, srv: ts}
		row, err := a.Engine.Providers().ResolveModel("studio", "studio-chat")
		if err != nil || row.Listed() || row.Model != "studio-chat" || row.APIKey != "fixture-key" ||
			!slices.Equal(row.Catalog, []string{"studio-chat", "studio-saved"}) || row.ModelContext["studio-saved"] != 16384 {
			t.Fatalf("disabled provider did not resolve after restart: err=%v id=%q model=%q", err, row.ID, row.Model)
		}
		ah := h.json("GET", "/api/threads/"+id, nil, http.StatusOK)
		if th := ah["thread"].(map[string]any); th["provider_id"] != "studio" {
			t.Fatalf("reopened thread lost its provider: %v", th)
		}
		requested := h.json("POST", "/api/threads/"+id+"/turns", map[string]string{"text": "A short reply, please."}, http.StatusAccepted)
		turnID := requested["turn"].(map[string]any)["id"].(string)
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			turn, err := a.Store.GetTurn(turnID)
			if err != nil {
				t.Fatal(err)
			}
			if turn.Status == store.TurnDone && calls.Load() > 0 {
				return
			}
			if turn.Status == store.TurnError {
				t.Fatalf("the existing thread could not call its disabled provider: %+v", turn)
			}
		}
		last, _ := a.Store.GetTurn(turnID)
		t.Fatalf("existing thread did not complete via the disabled endpoint (calls=%d): %+v", calls.Load(), last)
	})
}

func TestCatalogRefreshMergesOnlyWhileTargetStillMatches(t *testing.T) {
	for _, scenario := range []struct {
		name        string
		edit        string
		fail        bool
		wantStatus  int
		wantCatalog string
	}{
		{"disabled during discovery", "disable", false, http.StatusNoContent, "cached"},
		{"offline error from newly disabled provider", "disable", true, http.StatusNoContent, "cached"},
		{"active offline endpoint", "", true, http.StatusBadRequest, "cached"},
		{"unrelated timeout edit", "timeout", false, http.StatusNoContent, "found"},
		{"manual catalog edit", "catalog", false, http.StatusNoContent, "manual"},
		{"unchanged catalog", "unchanged", false, http.StatusNoContent, "found"},
		{"config write fails", "storage", false, http.StatusBadRequest, "cached"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			entered, release := make(chan struct{}), make(chan struct{})
			var once sync.Once
			unblock := func() { once.Do(func() { close(release) }) }
			var hits atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/models" || hits.Add(1) != 1 {
					http.Error(w, "unexpected discovery", http.StatusBadRequest)
					return
				}
				close(entered)
				select {
				case <-release:
				case <-r.Context().Done():
					return
				}
				if scenario.fail {
					http.Error(w, "offline", http.StatusServiceUnavailable)
					return
				}
				_, _ = io.WriteString(w, `{"data":[{"id":"found","context_length":32000}]}`)
			}))
			t.Cleanup(upstream.Close)
			h := startAccountHarness(t, false, true, app.Options{}).harness
			t.Cleanup(unblock)
			row := map[string]any{"id": "studio", "base_url": upstream.URL + "/v1", "model": "studio-chat",
				"catalog": []string{"cached"}, "model_context": map[string]int{"cached": 8000}}
			if scenario.edit == "timeout" {
				row["model"] = ""
			}
			if scenario.edit == "unchanged" {
				row["catalog"], row["model_context"] = []string{"found"}, map[string]int{"found": 32000}
			}
			save := func() {
				h.json("PUT", "/api/settings", map[string]any{"models": map[string]any{"default": "studio", "providers": []map[string]any{row}}}, http.StatusOK)
			}
			save()
			now := time.Unix(1700000000, 0)
			if err := os.Chtimes(h.app.Config.Path(), now, now); err != nil {
				t.Fatal(err)
			}
			type outcome struct {
				status int
				body   string
				err    error
			}
			done := make(chan outcome, 1)
			go func() {
				resp, err := h.srv.Client().Post(h.srv.URL+catalogRefreshPath, "", nil)
				if err != nil {
					done <- outcome{err: err}
					return
				}
				body, err := io.ReadAll(resp.Body)
				resp.Body.Close()
				done <- outcome{resp.StatusCode, string(body), err}
			}()
			select {
			case <-entered:
			case result := <-done:
				t.Fatalf("refresh returned before discovery: %+v", result)
			case <-time.After(5 * time.Second):
				t.Fatal("refresh did not reach upstream")
			}
			switch scenario.edit {
			case "disable":
				row["enabled"] = false
				save()
			case "timeout":
				row["first_byte_timeout_seconds"], row["timeout_seconds"] = 43, 99
				save()
			case "catalog":
				row["catalog"] = []string{"manual"}
				save()
			case "storage":
				path := h.app.Config.Path()
				if err := os.Rename(path, path+".saved"); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(path, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			unblock()
			select {
			case r := <-done:
				if r.err != nil || r.status != scenario.wantStatus || scenario.fail && scenario.wantStatus == http.StatusBadRequest && !strings.Contains(r.body, "503") {
					t.Fatalf("refresh response: %+v", r)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("refresh did not finish")
			}
			got, ok := h.app.Config.Provider("studio")
			if hits.Load() != 1 || !ok || !slices.Equal(got.Catalog, []string{scenario.wantCatalog}) || got.Listed() == (scenario.edit == "disable") {
				t.Fatalf("refresh rewrote provider settings: %+v", got)
			}
			if scenario.edit == "timeout" && (got.FirstByteTimeoutSeconds != 43 || got.TimeoutSeconds != 99 ||
				got.Model != "found" || got.ModelContext["found"] != 32000 || got.ModelContext["cached"] != 8000) {
				t.Fatalf("discovery discarded the concurrent timeouts or context: %+v", got)
			}
			if scenario.edit == "unchanged" {
				info, err := os.Stat(h.app.Config.Path())
				if err != nil || !info.ModTime().Equal(now) {
					t.Fatalf("already current catalog triggered config rewrite: %v %v", info, err)
				}
			}
		})
	}
}

// One discovery failure refuses the whole refresh. A sibling that already
// returned a fresh catalog must not be written while the client sees an error.
func TestCatalogRefreshRefusesPartialApplyOnDiscoveryFailure(t *testing.T) {
	var hits atomic.Int32
	okUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		hits.Add(1)
		_, _ = io.WriteString(w, `{"data":[{"id":"fresh-a","context_length":16000}]}`)
	}))
	t.Cleanup(okUpstream.Close)
	failUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		hits.Add(1)
		http.Error(w, "offline", http.StatusServiceUnavailable)
	}))
	t.Cleanup(failUpstream.Close)

	h := startAccountHarness(t, false, true, app.Options{}).harness
	h.json("PUT", "/api/settings", map[string]any{"models": map[string]any{
		"default": "alpha",
		"providers": []map[string]any{
			{"id": "alpha", "base_url": okUpstream.URL + "/v1", "api_key": "fixture-key",
				"model": "cached-a", "catalog": []string{"cached-a"}, "model_context": map[string]int{"cached-a": 8000}},
			{"id": "beta", "base_url": failUpstream.URL + "/v1", "api_key": "fixture-key",
				"model": "cached-b", "catalog": []string{"cached-b"}, "model_context": map[string]int{"cached-b": 8000}},
		},
	}}, http.StatusOK)

	resp := h.json("POST", catalogRefreshPath, nil, http.StatusBadRequest)
	if !strings.Contains(fmt.Sprint(resp["error"]), "503") && !strings.Contains(fmt.Sprint(resp), "503") {
		t.Fatalf("expected discovery failure: %v", resp)
	}
	alpha, okA := h.app.Config.Provider("alpha")
	beta, okB := h.app.Config.Provider("beta")
	if hits.Load() < 2 || !okA || !okB ||
		!slices.Equal(alpha.Catalog, []string{"cached-a"}) || alpha.Model != "cached-a" ||
		!slices.Equal(beta.Catalog, []string{"cached-b"}) || beta.Model != "cached-b" {
		t.Fatalf("partial catalog apply after failure: alpha=%+v beta=%+v hits=%d", alpha, beta, hits.Load())
	}
}

func TestCatalogRefreshCancelsUpstreamWithoutWriting(t *testing.T) {
	entered, stopped := make(chan struct{}), make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-r.Context().Done()
		close(stopped)
	}))
	t.Cleanup(upstream.Close)
	h := startAccountHarness(t, false, true, app.Options{}).harness
	h.json("PUT", "/api/settings", map[string]any{"models": map[string]any{
		"default": "studio", "providers": []map[string]any{{
			"id": "studio", "base_url": upstream.URL, "model": "cached",
		}},
	}}, http.StatusOK)
	before, err := os.ReadFile(h.app.Config.Path())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, catalogRefreshPath, nil)
		h.app.Server.Handler().ServeHTTP(httptest.NewRecorder(), req)
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("refresh did not reach upstream")
	}
	cancel()
	for _, release := range []<-chan struct{}{stopped, finished} {
		select {
		case <-release:
		case <-time.After(5 * time.Second):
			t.Fatal("cancelling refresh left an upstream request or handler alive")
		}
	}
	after, err := os.ReadFile(h.app.Config.Path())
	if err != nil || string(before) != string(after) {
		t.Fatal("cancelled refresh changed the saved catalog")
	}
}
