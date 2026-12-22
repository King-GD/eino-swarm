package provider

import (
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
)

// Old fixed-role servers used an off translation switch to keep conversation
// translation. A negotiated denial is a permission boundary and cannot do that.
func TestLegacyTranslationFallbackDoesNotBypassNegotiatedDenial(t *testing.T) {
	for _, negotiated := range []bool{false, true} {
		p := New(config.Default())
		src := accountSourceFor(t, "https://gateway.invalid/v1", "private")
		src.SetRoles([]AccountRole{{ID: "conversation", Enabled: true}, {ID: "translation", Enabled: false}})
		if negotiated {
			src.SetCapabilities(roleManifest("conversation", "chat_completions", false))
		}
		p.SetAccountSource(src)
		ref, configured := p.RoleSelection("translation", src.id, "conversation")
		if !configured || negotiated && ref != (config.ModelRef{}) || !negotiated && (ref.ProviderID != src.id || ref.Model != "conversation") {
			t.Fatalf("negotiated=%v: selection=%+v configured=%v", negotiated, ref, configured)
		}
		if p.FeatureAvailable(src.id, "translation") == negotiated {
			t.Fatalf("negotiated=%v: translation grant did not remain independent", negotiated)
		}
	}
}

func TestLocalTranslationFollowsGatewayOnlyUntilPinned(t *testing.T) {
	cfg := config.Default()
	cfg.Product.Mode = config.ProductModeLocal
	local := config.ModelRef{ProviderID: cfg.Models.Default, Model: "local-chat"}
	p := New(cfg)
	check := func(want config.ModelRef, configured bool) {
		t.Helper()
		got, ok := p.ConversationRoleSelection("translation", local.ProviderID, local.ProviderID, local.Model)
		if got != want || ok != configured {
			t.Fatalf("translation got %+v/%t want %+v/%t", got, ok, want, configured)
		}
	}
	check(local, false)
	preset := accountSourceFor(t, "https://gateway.invalid/preset", "private", "conversation")
	preset.SetRoles([]AccountRole{{ID: "translation", Enabled: true}})
	preset.SetModelPolicy(false, nil)
	preset.SetCapabilities(roleManifest("translation", "chat_completions", false))
	p.SetAccountSource(preset)
	check(config.ModelRef{ProviderID: preset.id, Model: "translation"}, true)
	disabled := accountSourceFor(t, "https://gateway.invalid/preset", "private", "conversation")
	disabled.SetRoles([]AccountRole{{ID: "translation", Enabled: false}})
	p.SetAccountSource(disabled)
	check(config.ModelRef{}, true)
	p.SetAccountSource(preset)
	setGateway := func(name string, grant bool) {
		t.Helper()
		src, err := NewAccountSource("gateway:original", "Direct", "https://gateway.invalid/direct", "private", Catalog{Names: []string{"chat"}})
		if err != nil {
			t.Fatal(err)
		}
		src.SetCatalogGroup("original")
		src.SetModelPolicy(true, map[string]string{"translation": name})
		caps := roleManifest("translation", "responses", true)
		caps.Authorized = grant
		src.SetCapabilities(caps)
		p.SetLocalAccountSources([]*AccountSource{preset, src})
	}
	setGateway("first", true)
	check(config.ModelRef{ProviderID: "gateway:original", Model: "first"}, true)
	cfg.Models.Bindings = map[string]map[string]config.ModelRef{config.ProductModeLocal: {"translation": local}}
	setGateway("second", true)
	check(local, true)
	if got := p.ModelPolicy().Defaults["translation"]; got.Model != "second" {
		t.Fatalf("default overwritten by pin: %+v", got)
	}
	delete(cfg.Models.Bindings[config.ProductModeLocal], "translation")
	check(config.ModelRef{ProviderID: "gateway:original", Model: "second"}, true)
	setGateway("second", false)
	check(config.ModelRef{}, true)
	setGateway("", true)
	check(config.ModelRef{}, true)
	p.SetAccountSource(nil)
	check(local, false)
}
