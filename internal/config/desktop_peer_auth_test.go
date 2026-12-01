package config

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestDesktopPeersDefaultFollowsAuthorizedAccount(t *testing.T) {
	cfg, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DesktopPeersAllowed() {
		t.Fatal("a new profile authorized desktop peers without login")
	}
	origin := cfg.Remote.HubURL
	setDesktopPeerCredential(t, cfg, origin, "first-owner")
	if !cfg.DesktopPeersAllowed() {
		t.Fatal("normal authorized login did not admit desktop peers")
	}
	if err := cfg.WriteHostToken(""); err != nil {
		t.Fatal(err)
	}
	if cfg.DesktopPeersAllowed() {
		t.Fatal("sign-out left desktop peers authorized")
	}
}

func TestDesktopPeerAdmissionUsesOnlyTheCurrentAuthorizedGateway(t *testing.T) {
	const configured = "https://gateway.example"
	for _, tc := range []struct {
		name       string
		mode       string
		receipt    string
		legacyBind string
		wantState  string
	}{
		{name: "automatic", mode: RemoteAuthAccount, receipt: configured},
		{name: "legacy same account", mode: RemoteAuthAccount, receipt: configured, legacyBind: "owner"},
		{name: "legacy different account", mode: RemoteAuthAccount, receipt: configured, legacyBind: "other-owner", wantState: "disabled"},
		{name: "another Gateway", mode: RemoteAuthAccount, receipt: "https://other.example", wantState: "sign_in_required"},
		{name: "independent hub", mode: RemoteAuthIndependent, receipt: configured, wantState: "sign_in_required"},
		{name: "missing account", mode: RemoteAuthAccount, wantState: "sign_in_required"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := Load(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if err := cfg.Update(func(next *Config) error {
				next.Remote.AuthMode, next.Remote.HubURL = tc.mode, configured
				next.Remote.DisplayName = "Workstation"
				if tc.legacyBind != "" {
					enabled := true
					next.Remote.PeersEnabled = &enabled
					next.Remote.PeerOwner, next.Remote.PeerOrigin = tc.legacyBind, configured
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if tc.receipt != "" {
				setDesktopPeerCredential(t, cfg, tc.receipt, "owner")
			}
			auth, state := cfg.DesktopPeerAuthority()
			if state != tc.wantState {
				t.Fatalf("desktop peer state = %q, want %q", state, tc.wantState)
			}
			if state != "" {
				if auth != (DesktopPeerAuthority{}) {
					t.Fatal("refused admission returned an authority")
				}
			} else if auth.Origin != configured || auth.HostID != "peer-host-id" || auth.OwnerID != "owner" ||
				auth.Name != "Workstation" || auth.Token == "" {
				t.Fatal("admission did not identify the exact authorized desktop")
			}
		})
	}
}

func TestExplicitDesktopPeerOptOutSurvivesSaveAndReload(t *testing.T) {
	dir := t.TempDir()
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	setDesktopPeerCredential(t, cfg, cfg.Remote.HubURL, "owner")
	off := false
	if err := cfg.Update(func(next *Config) error {
		next.Remote.PeersEnabled = &off
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// A detached snapshot or a failed config edit must never mutate live consent.
	*cfg.Snapshot().Remote.PeersEnabled = true
	failed := errors.New("config fixture refuses update")
	if err := cfg.Update(func(next *Config) error {
		*next.Remote.PeersEnabled = true
		return failed
	}); !errors.Is(err, failed) {
		t.Fatal(err)
	}
	if cfg.DesktopPeersAllowed() {
		t.Fatal("a detached edit removed the explicit opt-out")
	}
	if err := cfg.Update(func(next *Config) error {
		next.Remote.DisplayName = "Renamed desktop"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	encoded, err := os.ReadFile(cfg.Path())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), "peers_enabled: false") {
		t.Fatal("an unrelated save dropped the explicit opt-out")
	}
	loaded, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, state := loaded.DesktopPeerAuthority(); state != "disabled" {
		t.Fatalf("reloaded opt-out yielded %q", state)
	}
	settings, err := json.Marshal(loaded.Snapshot().Remote)
	if err != nil || strings.Contains(string(settings), "peers_enabled") {
		t.Fatal("desktop peer admission must stay outside the editable Settings JSON")
	}
}

func setDesktopPeerCredential(t *testing.T, cfg *Config, origin, owner string) {
	t.Helper()
	const token = "desktop-peer-fixture-token"
	staged, err := cfg.StageRemoteToken(token, origin, "fixture-public-key")
	if err != nil {
		t.Fatal(err)
	}
	receipt := RemoteCredential{
		Token: token, Origin: origin, Authorized: true, HostID: "peer-host-id", UserID: owner,
	}
	if err := cfg.ActivateRemoteToken(staged, receipt); err != nil {
		t.Fatal(err)
	}
}
