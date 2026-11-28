package desktoppair

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
)

func TestDesktopCollaborationOptInStaysWithItsGatewayAccount(t *testing.T) {
	gateway := httptest.NewServer(http.NotFoundHandler())
	defer gateway.Close()
	cfg, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Update(func(next *config.Config) error {
		next.Remote.HubURL = gateway.URL
		next.Remote.AuthMode = config.RemoteAuthAccount
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	peers := New(cfg, nil)
	defer peers.Close()
	ctx := context.Background()
	if err := peers.SetEnabled(true); Code(err) != "sign_in_required" {
		t.Fatalf("enabled without account authorization: %v", err)
	}

	setPeerCredential(t, cfg, gateway.URL, "first-owner", "first-token")
	if err := peers.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	if _, state := peers.authority(); state != "" || !cfg.DesktopPeersAllowed() {
		t.Fatalf("same owner was rejected: %s", state)
	}

	setPeerCredential(t, cfg, gateway.URL, "first-owner", "rotated-token")
	if _, state := peers.authority(); state != "" || !cfg.DesktopPeersAllowed() {
		t.Fatalf("credential renewal dropped the same owner's opt-in: %s", state)
	}
	setPeerCredential(t, cfg, gateway.URL, "second-owner", "second-token")
	status, err := peers.Status(ctx)
	if err != nil || status.Enabled || status.State != "disabled" || cfg.DesktopPeersAllowed() {
		t.Fatalf("another account inherited permission: %+v, %v", status, err)
	}

	if err := peers.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	if _, state := peers.authority(); state != "" {
		t.Fatalf("explicit new opt-in refused: %s", state)
	}
	if err := peers.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	if _, state := peers.authority(); state != "disabled" {
		t.Fatalf("opt-out did not take effect: %s", state)
	}
}

func setPeerCredential(t *testing.T, cfg *config.Config, origin, owner, token string) {
	t.Helper()
	stage, err := cfg.StageRemoteToken(token, origin, "fixture-public-key")
	if err != nil {
		t.Fatal(err)
	}
	receipt := config.RemoteCredential{Token: token, Origin: origin, Authorized: true, HostID: "0123456789abcdef0123456789abcdef", UserID: owner}
	if err := cfg.ActivateRemoteToken(stage, receipt); err != nil {
		t.Fatal(err)
	}
}

func TestDesktopSendingLanesReuseOnlyTheExactAccountCredential(t *testing.T) {
	a := authority{origin: "https://gateway.invalid", token: "fixture-a", id: "source-a"}
	first, err := peerIdentity(a, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		a    authority
		lane int
		same bool
	}{
		{a, 0, true},
		{a, 1, false},
		{a, -1, false},
		{authority{origin: a.origin, token: "renewed", id: a.id}, 0, false},
	} {
		next, err := peerIdentity(tc.a, tc.lane)
		if err != nil || bytes.Equal(first.Public(), next.Public()) != tc.same {
			t.Fatalf("unexpected desktop key reuse for lane %d, err=%v", tc.lane, err)
		}
	}
}
