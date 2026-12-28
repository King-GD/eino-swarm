package provider

import (
	"errors"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
)

func TestLocalAuxiliaryDefaultsAndOverrides(t *testing.T) {
	cfg := config.Default()
	cfg.Product.Mode = config.ProductModeLocal
	local := cfg.Models.Default
	cfg.Models.Providers[0].Model = "user-chat"
	bindings := map[string]config.ModelRef{"conversation": {ProviderID: local, Model: "personal"}}
	cfg.Models.Bindings = map[string]map[string]config.ModelRef{"local": bindings}
	p := New(cfg)
	src := accountSourceFor(t, "https://gateway.invalid/v1", "private", "chat")
	src.SetModelPolicy(true, map[string]string{"title": "name", "compact": "summary", "conversation": "chat"})
	p.SetAccountSource(src)
	for role, name := range map[string]string{"title": "name", "compact": "summary", config.ComposerPredictionRole: "chat"} {
		want := config.ModelRef{ProviderID: src.id, Model: name}
		if got := p.ModelPolicy().Defaults[role]; got != want {
			t.Errorf("%s default=%+v want %+v", role, got, want)
		}
		if role == "title" {
			ref, kind, fixed, err := p.ConversationTitleModel(local, "chat")
			if err != nil || ref != want || kind != "title" || fixed {
				t.Errorf("title=%+v role=%q fixed=%v err=%v", ref, kind, fixed, err)
			}
		}
		bindings[role] = config.ModelRef{ProviderID: local, Model: "override"}
		if ref, ok := p.RoleSelection(role, local, "personal"); !ok || ref != bindings[role] {
			t.Errorf("%s override=%+v", role, ref)
		}
		if role == "title" {
			ref, _, _, err := p.AutomaticTitleModel()
			if err != nil || ref != bindings[role] {
				t.Errorf("title pin=%+v err=%v", ref, err)
			}
		}
		delete(bindings, role)
	}
	bindings["title"] = config.ModelRef{FollowConversation: true}
	for _, id := range []string{local, src.id} {
		ref, kind, fixed, err := p.ConversationTitleModel(id, "chat")
		if err != nil || ref.ProviderID != id || ref.Model != "chat" || fixed || kind != "title" {
			t.Fatalf("following title: %+v %v %v %v", ref, kind, fixed, err)
		}
	}
	delete(bindings, "title")
	cfg.Swarm.TitleModel = "legacy"
	if ref, _, _, err := p.AutomaticTitleModel(); err != nil || ref.Model != "legacy" || ref.ProviderID != local {
		t.Errorf("legacy title=%+v err=%v", ref, err)
	}
	cfg.Swarm.TitleModel = ""
	src.SetCapabilities(nil)
	if _, _, _, err := p.AutomaticTitleModel(); !errors.Is(err, ErrModelPolicy) {
		t.Errorf("denied title err=%v", err)
	}
	p.SetAccountSource(nil)
	if ref, _, _, err := p.AutomaticTitleModel(); err != nil || ref.Model != "personal" {
		t.Errorf("signed out=%+v err=%v", ref, err)
	}
}

func TestLocalCompactPinPrecedence(t *testing.T) {
	cfg := config.Default()
	cfg.Product.Mode = config.ProductModeLocal
	cfg.Models.Providers[0].Model = "own"
	local := cfg.Models.Default
	p := New(cfg)
	src := accountSourceFor(t, "https://gateway.invalid/v1", "private", "chat")
	src.SetModelPolicy(true, map[string]string{"compact": "summary"})
	p.SetAccountSource(src)
	check := func(id, model string) {
		t.Helper()
		if got, ok := p.ConversationRoleSelection("compact", local, local, "heavy"); !ok || got.ProviderID != id || got.Model != model {
			t.Fatalf("compact=%+v want %s/%s", got, id, model)
		}
	}
	check(src.id, "summary")
	cfg.Swarm.CompactProvider = local
	check(local, "own")
	cfg.Swarm.CompactProvider = ""
	cfg.Swarm.CompactModel = "small"
	check(local, "small")
	cfg.Models.Bindings = map[string]map[string]config.ModelRef{"local": {"compact": {ProviderID: local, Model: "override"}}}
	check(local, "override")
}
