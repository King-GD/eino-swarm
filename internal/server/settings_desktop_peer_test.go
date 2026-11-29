package server_test

import (
	"net/http"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
)

func TestRemoteSettingsPreserveHiddenDesktopPeerPolicy(t *testing.T) {
	off, on := false, true
	for _, tc := range []struct {
		name         string
		enabled      *bool
		legacyOwner  string
		sentOverride bool
	}{
		{name: "automatic", sentOverride: false},
		{name: "explicit opt-out", enabled: &off, sentOverride: true},
		{name: "legacy scoped opt-in", enabled: &on, legacyOwner: "same-account", sentOverride: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			var boundOrigin string
			if err := h.app.Config.Update(func(next *config.Config) error {
				next.Remote.PeersEnabled = tc.enabled
				if tc.legacyOwner != "" {
					boundOrigin = next.Remote.HubURL
					next.Remote.PeerOrigin, next.Remote.PeerOwner = boundOrigin, tc.legacyOwner
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			result := h.json(http.MethodPut, "/api/settings", map[string]any{
				"remote": map[string]any{
					"display_name":  "Renamed workstation",
					"peers_enabled": tc.sentOverride,
					"peer_origin":   "https://another-gateway.example",
					"peer_owner":    "another-account",
				},
			}, http.StatusOK)
			remote := result["settings"].(map[string]any)["remote"].(map[string]any)
			if remote["display_name"] != "Renamed workstation" {
				t.Fatal("ordinary desktop settings were not saved")
			}
			for _, key := range []string{"peers_enabled", "peer_origin", "peer_owner"} {
				if _, found := remote[key]; found {
					t.Fatalf("hidden desktop peer policy was exposed in Settings: %s", key)
				}
			}
			loaded, err := config.Load(h.app.Config.DataDir())
			if err != nil {
				t.Fatal(err)
			}
			saved := loaded.Snapshot().Remote
			if (saved.PeersEnabled == nil) != (tc.enabled == nil) ||
				saved.PeersEnabled != nil && *saved.PeersEnabled != *tc.enabled ||
				saved.PeerOrigin != boundOrigin || saved.PeerOwner != tc.legacyOwner {
				t.Fatal("saving ordinary account settings changed desktop peer admission")
			}
		})
	}
}
