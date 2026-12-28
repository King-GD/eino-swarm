package engine

import (
	"errors"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/schema"
)

func TestPersonalAuxiliaryRequestsUseGatewayUntilPinned(t *testing.T) {
	var mu sync.Mutex
	var gateway, personal []string
	server := httptest.NewServer(recordCompletion(&mu, &gateway))
	defer server.Close()
	local := httptest.NewServer(recordCompletion(&mu, &personal))
	defer local.Close()
	e := newAccountEngine(t, server.URL, "gateway-chat")
	e.composerPredictionsInTest.Store(true)
	var id string
	if err := e.cfg.Update(func(c *config.Config) error {
		c.Product.Mode = config.ProductModeLocal
		c.Swarm.ComposerPredictions = true
		c.Swarm.CompactKeepMessages = 2
		row := &c.Models.Providers[0]
		row.BaseURL, row.Model, row.APIMode = local.URL, "personal-chat", config.APIModeChatCompletions
		id = row.ID
		c.Models.Bindings = map[string]map[string]config.ModelRef{"local": {"conversation": {ProviderID: id, Model: row.Model}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	publish := func(allowed bool) {
		src := accountCatalog(t, server.URL, "unrelated", "gateway-chat")
		src.SetModelPolicy(true, map[string]string{"title": "gateway-title", "compact": "gateway-compact", "conversation": "gateway-chat"})
		caps := &provider.SourceCapabilities{Authorized: true, Available: true, Configurable: true, Capabilities: map[string]provider.RoleCapability{}}
		for _, role := range []string{"conversation", "title", "compact"} {
			caps.Capabilities[role] = provider.RoleCapability{Supported: true, Available: allowed, Configurable: true, Endpoints: []string{config.APIModeChatCompletions}}
		}
		src.SetCapabilities(caps)
		e.pool.SetAccountSource(src)
	}
	publish(true)
	run := func(source, model string, denied bool) {
		t.Helper()
		th, err := e.CreateThreadWithSelection("fixture", "", store.ComposerSelection{ProviderID: source, Model: model})
		if err != nil {
			t.Fatal(err)
		}
		turn := &store.Turn{ThreadID: th.ID, Status: store.TurnDone, ProviderID: source, Model: th.Model}
		if err := e.store.CreateTurn(turn); err != nil {
			t.Fatal(err)
		}
		if err := e.store.AppendMessages(th.ID, turn.ID, []store.Message{
			{Role: "user", Content: "long enough for a short briefing"},
			{Role: "assistant", Content: "answer"},
			{Role: "user", Content: "follow up"},
			{Role: "assistant", Content: "latest"},
		}); err != nil {
			t.Fatal(err)
		}
		check := func(err error) {
			t.Helper()
			if denied && !errors.Is(err, provider.ErrModelPolicy) || !denied && err != nil {
				t.Fatalf("denied=%v err=%v", denied, err)
			}
		}
		_, err = e.generateAutomaticTitle(th.ID, turn.ID, source, th.Model, "system", "input")
		check(err)
		gen, ok := e.predictions.begin(th.ID)
		if !ok {
			t.Fatal("prediction unavailable")
		}
		e.runComposerPrediction(th.ID, turn.ID, source, th.Model, "user", "final", gen)
		e.predictions.done()
		ac := e.newAutoCompact(th.ID, turn.ID, th)
		m, err := ac.summarizer(t.Context())
		if err == nil {
			_, err = m.Generate(t.Context(), []*schema.Message{schema.UserMessage("summarize")})
		}
		check(err)
		_, err = e.CompactThread(th.ID)
		check(err)
		// Auto-compact first refreshes the rolling session briefing. A
		// successful refresh bypasses the separate summarizer above.
		e.record(store.Event{ThreadID: th.ID, TurnID: turn.ID, Kind: KindUser, Text: "additional context for the next briefing"})
		check(e.syncSessionMemory(t.Context(), th.ID, turn.ID, true))
	}
	run(id, "personal-chat", false)
	publish(false)
	run(id, "personal-chat", true)
	if err := e.cfg.Update(func(c *config.Config) error {
		for _, role := range []string{"title", "compact", config.ComposerPredictionRole} {
			c.Models.Bindings["local"][role] = config.ModelRef{ProviderID: id, Model: "own-" + role}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	run(id, "personal-chat", false)
	// A conversation already on the Gateway must not cross billing sources.
	publish(true)
	run(accountCatalogID, "gateway-chat", false)
	if err := e.cfg.Update(func(c *config.Config) error {
		for _, role := range []string{"title", "compact"} {
			c.Models.Bindings["local"][role] = config.ModelRef{FollowConversation: true}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	run(id, "personal-chat", false)
	run(accountCatalogID, "gateway-chat", false)
	cycle := []string{"gateway-title", "gateway-chat", "gateway-compact", "gateway-compact", "gateway-compact"}
	if got := snapshotModels(&mu, &gateway); !slices.Equal(got, slices.Concat(cycle, cycle, []string{"gateway-chat", "gateway-chat", "gateway-chat", "gateway-chat", "gateway-chat"})) {
		t.Errorf("gateway requests=%v", got)
	}
	if got := snapshotModels(&mu, &personal); !slices.Equal(got, []string{"own-title", "own-composer_prediction", "own-compact", "own-compact", "own-compact", "personal-chat", "own-composer_prediction", "personal-chat", "personal-chat", "personal-chat"}) {
		t.Errorf("personal requests=%v", got)
	}
}
