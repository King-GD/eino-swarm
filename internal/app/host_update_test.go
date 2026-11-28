package app

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/update"
	"github.com/gorilla/websocket"
)

func TestHostUpdateKeepsTheActualWildcardBindAddress(t *testing.T) {
	a, err := New(Options{DataDir: t.TempDir(), Addr: "0.0.0.0:0", Mock: true, NoAssets: true})
	if err != nil {
		t.Fatal(err)
	}
	shutdown := sync.OnceFunc(func() { a.Shutdown(t.Context()) })
	t.Cleanup(shutdown)
	clientURL, err := a.Listen()
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan error, 1)
	go func() { served <- a.Serve() }()
	target, err := url.Parse(clientURL)
	if err != nil {
		t.Fatal(err)
	}
	bindAddr := a.listener.Addr().String()
	bindHost, bindPort, err := net.SplitHostPort(bindAddr)
	if err != nil || !net.ParseIP(bindHost).IsUnspecified() || bindPort == "0" ||
		bindPort != target.Port() || !net.ParseIP(target.Hostname()).IsLoopback() {
		t.Fatalf("replacement bind must retain wildcard and allocated port: bind=%q client=%q err=%v", bindAddr, clientURL, err)
	}
	a.ConfigureHostUpdate(t.Context(), "1.0.0", update.HostUpdateOptions{Eligible: func() bool { return true }})
	if !a.hostUpdate.Supported() {
		t.Fatal("portable updater was not configured after the listener bound")
	}
	done := make(chan struct{})
	go func() { shutdown(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown did not join the host updater")
	}
	if a.hostUpdate.Supported() {
		t.Fatal("host accepted an update after application shutdown")
	}
	if err := <-served; err != nil {
		t.Fatal(err)
	}
}

func TestCandidateUsesTheInheritedListenerAndRefusesWorkUntilPromotion(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	a, err := New(Options{
		DataDir: t.TempDir(), Mock: true, NoAssets: true, DeferRestore: true,
		HostUpdateTrial: true, HostListener: listener,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Shutdown(t.Context()) })
	raw, err := a.Listen()
	if err != nil || raw != "http://"+listener.Addr().String() {
		t.Fatalf("inherited socket: %q, %v", raw, err)
	}
	served := make(chan error, 1)
	go func() { served <- a.Serve() }()
	resp, err := http.Get(raw + "/api/meta")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("candidate identity probe was blocked with HTTP %d", resp.StatusCode)
	}
	resp, err = http.Post(raw+"/api/settings", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("candidate write reached the application with HTTP %d", resp.StatusCode)
	}
	a.EndHostUpdateTrial()
	resp, err = http.Get(raw + "/api/settings")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("promoted read failed with HTTP %d", resp.StatusCode)
	}
	a.Shutdown(t.Context())
	if err := <-served; err != nil {
		t.Fatal(err)
	}
}

func TestConfiguredDesktopPeerRegistersOnlyAfterHostUpdatePromotion(t *testing.T) {
	const (
		base   = "/client/desktop/peer/v1"
		hostID = "6ac42852b48fa6d0479b417d288da095"
		owner  = "local-peer-test-owner"
		token  = "synthetic-desktop-peer-trial-token"
	)
	registered := make(chan struct{}, 4)
	upgrader := websocket.Upgrader{}
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, "invalid fixture authority", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case base + "/register":
			var body struct {
				Pub string `json:"pub"`
			}
			if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&body) != nil || body.Pub == "" {
				http.Error(w, "invalid fixture registration", http.StatusBadRequest)
				return
			}
			select {
			case registered <- struct{}{}:
			default:
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]string{"id": hostID, "pub": body.Pub}})
		case base + "/relay/pairlink/v1/ws":
			conn, err := upgrader.Upgrade(w, r, nil)
			if err != nil {
				return
			}
			defer conn.Close()
			for {
				if _, _, err := conn.ReadMessage(); err != nil {
					return
				}
			}
		case base + "/devices":
			_, _ = w.Write([]byte(`{"data":{"devices":[]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(gateway.Close)

	cfg, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Update(func(next *config.Config) error {
		next.Remote.HubURL, next.Remote.AuthMode = gateway.URL, config.RemoteAuthAccount
		next.Remote.Enabled = false
		next.Remote.PeersEnabled, next.Remote.PeerOrigin, next.Remote.PeerOwner = true, gateway.URL, owner
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	staged, err := cfg.StageRemoteToken(token, gateway.URL, "synthetic-trial-device-public-key")
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.ActivateRemoteToken(staged, config.RemoteCredential{
		Token: token, Origin: gateway.URL, Authorized: true, HostID: hostID, UserID: owner,
	}); err != nil {
		t.Fatal(err)
	}
	a, err := New(Options{
		DataDir: cfg.DataDir(), Mock: true, NoAssets: true,
		HostUpdateTrial: true, DeferRestore: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Shutdown(context.Background()) })

	if status, err := a.Peers.Status(t.Context()); err != nil || !status.Enabled || status.Online {
		t.Fatalf("trial did not retain an enabled but inactive peer: %+v %v", status, err)
	}
	select {
	case <-registered:
		t.Fatal("unpromoted update trial attempted desktop peer registration")
	case <-time.After(250 * time.Millisecond):
	}
	a.StartPromotedHostAccounts()
	select {
	case <-registered:
	case <-time.After(5 * time.Second):
		t.Fatal("promoted owner did not register desktop collaboration")
	}
	awaitPeer(t, func() bool {
		status, err := a.Peers.Status(t.Context())
		return err == nil && status.Enabled && status.Online
	})
}
