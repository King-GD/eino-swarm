package desktoppair

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
)

func TestDesktopPeerReceiverRegistersAfterLoginWithoutUI(t *testing.T) {
	type registration struct {
		method, path, authorization string
	}
	seen := make(chan registration, 4)
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case seen <- registration{r.Method, r.URL.Path, r.Header.Get("Authorization")}:
		default:
		}
		http.NotFound(w, r)
	}))
	defer gateway.Close()
	cfg, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Update(func(next *config.Config) error {
		next.Remote.HubURL = gateway.URL
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	peers := New(cfg, nil)
	defer peers.Close()
	peers.Start()
	status, err := peers.Status(t.Context())
	if err != nil || status.Enabled || status.State != "sign_in_required" {
		t.Fatalf("signed-out startup admitted desktop peers: %+v, %v", status, err)
	}

	// Completing the existing account flow writes a private receipt. No UI
	// call, local API poke or receiver restart is needed to pick it up.
	const token = "peer-login-fixture-token"
	setPeerCredential(t, cfg, gateway.URL, "signed-in-owner", token)
	wait := time.NewTimer(5 * time.Second)
	defer wait.Stop()
	select {
	case req := <-seen:
		if req.method != http.MethodPost || req.path != controlPath+"/register" ||
			req.authorization != "Bearer "+token {
			t.Fatal("receiver did not register with the exact account receipt")
		}
	case <-wait.C:
		t.Fatal("receiver never picked up the authorized desktop account")
	}

	if err := cfg.WriteHostToken(""); err != nil {
		t.Fatal(err)
	}
	status, err = peers.Status(t.Context())
	if err != nil || status.Enabled || status.Online || status.State != "sign_in_required" {
		t.Fatalf("logout did not close desktop peer admission: %+v, %v", status, err)
	}
}

func TestLegacyDesktopOptInAllowsRenewalOnlyForItsExactAccount(t *testing.T) {
	gateway := httptest.NewServer(http.NotFoundHandler())
	defer gateway.Close()
	cfg, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Update(func(next *config.Config) error {
		enabled := true
		next.Remote.HubURL = gateway.URL
		next.Remote.AuthMode = config.RemoteAuthAccount
		next.Remote.PeersEnabled = &enabled
		next.Remote.PeerOrigin, next.Remote.PeerOwner = gateway.URL, "first-owner"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	peers := New(cfg, nil)
	defer peers.Close()
	if _, state := peers.authority(); state != "sign_in_required" {
		t.Fatalf("old settings allowed peers without current account authorization: %s", state)
	}

	setPeerCredential(t, cfg, gateway.URL, "first-owner", "first-token")
	first, state := peers.authority()
	if state != "" || !cfg.DesktopPeersAllowed() {
		t.Fatalf("same owner was rejected: %s", state)
	}

	setPeerCredential(t, cfg, gateway.URL, "first-owner", "rotated-token")
	rotated, state := peers.authority()
	if state != "" || rotated.token == first.token || rotated.owner != first.owner {
		t.Fatalf("credential renewal did not preserve the original account: %s", state)
	}
	setPeerCredential(t, cfg, gateway.URL, "second-owner", "second-token")
	status, err := peers.Status(t.Context())
	if err != nil || status.Enabled || status.State != "disabled" || cfg.DesktopPeersAllowed() {
		t.Fatalf("another account inherited the legacy opt-in: %+v, %v", status, err)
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
