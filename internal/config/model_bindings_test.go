package config

import "testing"

func TestFunctionalBindingsAreValidatedAndDetached(t *testing.T) {
	if Default().ProductSnapshot().Resolved() != ProductModeFOFA {
		t.Fatal("default execution mode")
	}
	for _, tc := range []struct {
		scope, role, provider, model string
		valid                        bool
	}{
		{"local", "embedding", "", "", true}, {"gateway:scope", "embedding", "", "", true},
		{"local", "embedding", "own", "", false}, {"local", "embedding", "", "embed", false},
		{"local", "title", "", "", false},
		{"local", "title", "own", "small", true}, {"gateway:scope", "speech", "gateway:account", "voice", true},
		{"bad", "title", "own", "small", false}, {"local", "unknown", "own", "small", false},
		{"local", "title", "", "small", false}, {"local", "title", "own", "", false},
		{"local", "title", "gateway:account", "small", true},
		{"local", "realtime", "own", "voice", false}, {"gateway:scope", "realtime", "gateway:account", "voice", false},
	} {
		t.Run(tc.scope+tc.role+tc.provider+tc.model, func(t *testing.T) {
			cfg := Default()
			cfg.Models.Bindings = map[string]map[string]ModelRef{tc.scope: {tc.role: {ProviderID: tc.provider, Model: tc.model}}}
			if err := cfg.validateModelBindings(); (err == nil) != tc.valid {
				t.Fatalf("validation=%v", err)
			}
			snap := cfg.ModelsSnapshot()
			snap.Bindings[tc.scope][tc.role] = ModelRef{Model: "changed"}
			if cfg.Models.Bindings[tc.scope][tc.role].Model != tc.model {
				t.Fatal("snapshot mutated live bindings")
			}
			copy := cfg.Snapshot()
			delete(copy.Models.Bindings, tc.scope)
			if len(cfg.Models.Bindings) != 1 {
				t.Fatal("clone mutated live scopes")
			}
		})
	}
	if err := Default().validateModelBindings(); err != nil {
		t.Fatal(err)
	}
	if KnownModelRole("unknown") || !KnownModelRole("realtime") || len(ModelRoles()) != 11 {
		t.Fatal("role validation")
	}
}

func TestFollowConversationModelBinding(t *testing.T) {
	for _, tc := range []struct {
		scope, role, id, model string
		valid                  bool
	}{
		{"local", "translation", "", "", true}, {"gateway:scope", "compact", "", "", true},
		{"local", "title", "", "", true}, {"gateway:scope", "title", "", "", false},
		{"local", "image", "", "", false}, {"local", "translation", "own", "", false}, {"local", "compact", "", "pin", false},
	} {
		cfg := Default()
		cfg.Models.Bindings = map[string]map[string]ModelRef{tc.scope: {tc.role: {FollowConversation: true, ProviderID: tc.id, Model: tc.model}}}
		if err := cfg.validateModelBindings(); (err == nil) != tc.valid {
			t.Errorf("%+v: %v", tc, err)
		}
	}
}
