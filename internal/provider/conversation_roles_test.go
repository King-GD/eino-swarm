package provider

import (
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
)

func TestConversationAuxiliaryRolesStayOnTheSelectedGateway(t *testing.T) {
	cfg := config.Default()
	cfg.Product.Mode = config.ProductModeLocal
	roles := []string{"speech", "transcription", "title", "compact", "translation", "embedding", "ocr", "decisions", "image"}
	makeSource := func(id, base string, missing string) *AccountSource {
		t.Helper()
		catalog := Catalog{Types: map[string]string{}}
		defaults := map[string]string{}
		capabilities := map[string]RoleCapability{}
		for _, role := range roles {
			if role == missing {
				continue
			}
			name := "same-named-" + role
			catalog.Names = append(catalog.Names, name)
			catalog.Types[name] = role
			defaults[role] = name
			capabilities[role] = RoleCapability{Supported: true, Available: true, Configurable: true, Endpoints: ImplementedEndpoints(role)}
		}
		source, err := NewAccountSource(id, id, base, "fixture-secret", catalog)
		if err != nil {
			t.Fatal(err)
		}
		source.SetModelPolicy(true, defaults)
		source.SetCapabilities(&SourceCapabilities{Authorized: true, Available: true, Configurable: true, Capabilities: capabilities})
		return source
	}
	preset := makeSource("gateway:preset", "https://gateway.invalid/client/desktop/v1", "")
	native := makeSource("gateway:native", "https://gateway.invalid/client/models/v1/gateway", "transcription")
	cfg.Models.Bindings = map[string]map[string]config.ModelRef{config.ProductModeLocal: {}}
	for _, role := range roles {
		cfg.Models.Bindings[config.ProductModeLocal][role] = config.ModelRef{ProviderID: preset.id, Model: preset.defaults[role]}
	}
	pool := New(cfg)
	pool.SetAccountSource(preset)
	pool.SetLocalAccountSources([]*AccountSource{preset, native})

	for _, source := range []*AccountSource{preset, native} {
		t.Run(source.id, func(t *testing.T) {
			for _, role := range roles {
				t.Run(role, func(t *testing.T) {
					got, err := pool.ConversationRoleProvider(role, source.id)
					name := source.defaults[role]
					if name == "" {
						if err == nil {
							t.Fatalf("unavailable role fell through to %+v", got)
						}
						return
					}
					if err != nil || got.ID != source.id || got.BaseURL != source.baseURL || got.Model != name {
						t.Fatalf("role routed to ID %q, model %q (err=%v), want %s/%s", got.ID, got.Model, err, source.id, name)
					}
				})
			}
		})
	}

	cfg.Models.Bindings[config.ProductModeLocal]["embedding"] = config.ModelRef{}
	if _, _, enabled, configured := pool.ConversationEmbedding(native.id); enabled || !configured {
		t.Fatal("an explicit embedding opt-out was ignored for the selected source")
	}
	pool.SetLocalAccountSources([]*AccountSource{preset})
	if _, err := pool.ConversationRoleProvider("speech", native.id); err == nil {
		t.Fatal("a revoked source inherited the unrelated account's speech role")
	}
}
