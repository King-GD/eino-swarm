package server_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/app"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/search"
	"github.com/LubyRuffy/eino-swarm/internal/server"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestSearchUsesConfiguredGatewayEmbeddingAcrossComposerSwitch(t *testing.T) {
	const (
		chatSourceID      = "gateway:chat-catalog"
		embeddingSourceID = "gateway:search-catalog"
		chatGateway       = "/gateway-chat/v1"
		searchGateway     = "/gateway-search/v1"
		localEndpoint     = "/personal/v1"
		gatewayModel      = "gateway-chat-model"
		otherEmbedding    = "gateway-chat-embed"
		searchEmbedding   = "search-embed"
		localModel        = "personal-chat-model"
		localMessage      = "A new observation from the local conversation"
		gatewayQuery      = "abstract associations"
		localQuery        = "similar insights"
	)
	var wrongRoute, embeddedLocalText, embeddedGatewayQuery, embeddedLocalQuery atomic.Bool
	var localChats atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model  string
			Stream bool
			Input  []string
		}
		if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&body) != nil {
			t.Errorf("invalid upstream request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch r.URL.Path {
		case searchGateway + "/embeddings", chatGateway + "/embeddings", localEndpoint + "/embeddings":
			if r.URL.Path != searchGateway+"/embeddings" || body.Model != searchEmbedding ||
				r.Header.Get("Authorization") != "Bearer search-device" {
				wrongRoute.Store(true)
			} else {
				for _, input := range body.Input {
					switch {
					case input == gatewayQuery:
						embeddedGatewayQuery.Store(true)
					case input == localQuery:
						embeddedLocalQuery.Store(true)
					case strings.Contains(input, localMessage):
						embeddedLocalText.Store(true)
					}
				}
			}
			rows := make([]map[string]any, len(body.Input))
			for i := range body.Input {
				rows[i] = map[string]any{"index": i, "embedding": []float32{1, 0}}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": rows})
		case localEndpoint + "/chat/completions":
			if body.Model != localModel || r.Header.Get("Authorization") != "Bearer personal-key" {
				t.Errorf("local chat model = %q or wrong credentials", body.Model)
			}
			localChats.Add(1)
			slashReply(w, body.Stream, map[string]any{"role": "assistant", "content": "Local reply."}, "stop")
		default:
			t.Errorf("unexpected upstream route %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(upstream.Close)

	t.Setenv("OPENAI_BASE_URL", "")
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("OPENAI_MODEL", "")
	cfg, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Update(func(c *config.Config) error {
		c.Product.Mode = config.ProductModeLocal
		c.Swarm.AutoTitle = false
		c.Swarm.Graph = false
		c.Swarm.ScheduleAnswerCheck = false
		c.Memory.Enabled = false
		c.Memory.AutoReview = false
		c.Memory.AutoDream = false
		c.Models.Providers = []config.Provider{
			{ID: "personal", BaseURL: upstream.URL + localEndpoint, APIKey: "personal-key", Model: localModel},
		}
		c.Models.Default = "personal"
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	makeSource := func(id, route, credential string, defaults map[string]string) *provider.AccountSource {
		t.Helper()
		catalog := provider.Catalog{Types: map[string]string{}}
		capabilities := map[string]provider.RoleCapability{}
		for role, name := range defaults {
			kind := role
			if role == "conversation" {
				kind = "chat"
			}
			catalog.Names = append(catalog.Names, name)
			catalog.Types[name] = kind
			capabilities[role] = provider.RoleCapability{
				Supported: true, Available: true, Configurable: true, Endpoints: []string{provider.ImplementedEndpoints(role)[0]},
			}
		}
		source, err := provider.NewAccountSource(id, id, upstream.URL+route, credential, catalog)
		if err != nil {
			t.Fatal(err)
		}
		source.SetModelPolicy(true, defaults)
		source.SetCapabilities(&provider.SourceCapabilities{
			Authorized: true, Available: true, Configurable: true, Capabilities: capabilities,
		})
		return source
	}
	chatSource := makeSource(chatSourceID, chatGateway, "chat-device", map[string]string{
		"conversation": gatewayModel, "embedding": otherEmbedding,
	})
	embeddingSource := makeSource(embeddingSourceID, searchGateway, "search-device", map[string]string{
		"embedding": searchEmbedding,
	})
	pool := provider.New(cfg)
	pool.SetAccountSource(chatSource)
	pool.SetLocalAccountSources([]*provider.AccountSource{chatSource, embeddingSource})
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	e := engine.New(cfg, st, pool, log)
	t.Cleanup(e.Shutdown)
	index := search.New(st, pool, cfg, log)
	e.SetThreadIndex(index)
	index.Start()
	t.Cleanup(index.Stop)
	s, err := server.New(server.Options{Engine: e, Logger: log, Mode: server.ModeWeb})
	if err != nil {
		t.Fatal(err)
	}
	s.SetSearch(index)
	httpServer := httptest.NewServer(s.Handler())
	t.Cleanup(httpServer.Close)
	h := &harness{t: t, srv: httpServer, app: &app.App{Store: st}}

	h.json(http.MethodPut, "/api/settings", map[string]any{"models": map[string]any{
		"bindings": map[string]config.ModelRef{"embedding": {ProviderID: embeddingSourceID, Model: searchEmbedding}},
	}}, http.StatusOK)
	created := h.json(http.MethodPost, "/api/threads", map[string]string{
		"title": "Search routing fixture", "provider_id": chatSourceID,
	}, http.StatusCreated)
	id := created["thread"].(map[string]any)["id"].(string)
	path := "/api/threads/" + id
	checkSearch := func(query string) {
		t.Helper()
		result := h.json(http.MethodGet, "/api/search?q="+urlQuery(query)+"&thread_id="+id, nil, http.StatusOK)
		hits := result["hits"].([]any)
		if result["embedding"] != true || len(hits) != 1 ||
			hits[0].(map[string]any)["thread_id"] != id || hits[0].(map[string]any)["source"] != "semantic" {
			t.Errorf("search %q did not find the indexed conversation semantically: %v", query, result)
		}
	}
	index.WaitIdle()
	checkSearch(gatewayQuery)

	h.json(http.MethodPatch, path, map[string]string{"provider_id": "personal", "model": localModel}, http.StatusOK)
	h.json(http.MethodPost, path+"/turns", map[string]string{"text": localMessage}, http.StatusAccepted)
	if turn := h.waitTurnDone(id); turn.Status != store.TurnDone || turn.ProviderID != "personal" || turn.Model != localModel {
		t.Fatalf("local chat did not complete on the selected model: %+v", turn)
	}
	index.WaitIdle()
	checkSearch(localQuery)

	if wrongRoute.Load() || !embeddedGatewayQuery.Load() || !embeddedLocalQuery.Load() || !embeddedLocalText.Load() || localChats.Load() != 1 {
		t.Fatalf("Gateway embedding route evidence: wrong endpoint=%t, query before switch=%t, query after switch=%t, indexed local text=%t, local chat calls=%d",
			wrongRoute.Load(), embeddedGatewayQuery.Load(), embeddedLocalQuery.Load(), embeddedLocalText.Load(), localChats.Load())
	}
}
