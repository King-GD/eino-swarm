package desktoppair

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/pairlink/client"
	"github.com/LubyRuffy/pairlink/crypto"
	"github.com/LubyRuffy/pairlink/protocol"
	"github.com/LubyRuffy/pairlink/relay"
	pstore "github.com/LubyRuffy/pairlink/store"
)

// Only the account control replies are scripted. Both desktop sockets, the
// relay, the fresh initiating connection and the first RPC are real.
func TestDesktopFirstCallAfterEncryptedOpen(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	mem := pstore.NewMemory()
	hub := relay.New(mem)
	mux := http.NewServeMux()
	mux.Handle(relayPath+"/", http.StripPrefix(relayPath, hub.Handler()))
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	source := localDesktop(t, server.URL, mem, "0123456789abcdef0123456789abcdef", nil)
	var calls atomic.Int32
	target := localDesktop(t, server.URL, mem, "fedcba9876543210fedcba9876543210", func(_ context.Context, peer, op string, _ json.RawMessage) (any, error) {
		calls.Add(1)
		return peer + "/" + op, nil
	})
	register := func(w http.ResponseWriter, r *http.Request) {
		for _, s := range []*Service{source, target} {
			auth, _ := s.authority()
			if r.Header.Get("Authorization") == "Bearer "+auth.token {
				id, err := peerIdentity(auth, -1)
				if err != nil {
					http.Error(w, "identity", 500)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]Device{"data": {ID: auth.id, Pub: crypto.PublicBase64(id.Public())}})
				return
			}
		}
		http.Error(w, "unknown desktop", 403)
	}
	mux.HandleFunc(controlPath+"/register", register)
	for _, s := range []*Service{source, target} {
		auth, _ := s.authority()
		r, err := s.register(ctx, auth)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(r.close)
		s.active = r
	}

	uri, _, err := target.active.conn.CreateOffer(ctx)
	if err != nil {
		t.Fatal(err)
	}
	offer, err := protocol.Parse(uri)
	if err != nil {
		t.Fatal(err)
	}
	// The desktop socket can finish dialing before the relay has published it.
	for !hub.PeerOnline(offer.HostPub) {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(time.Millisecond):
		}
	}
	id, err := peerIdentity(source.active.authority, 0)
	if err != nil {
		t.Fatal(err)
	}
	ticket, pub, sid, err := client.RedeemOffer(ctx, offer, id)
	if err != nil {
		t.Fatal(err)
	}
	mux.HandleFunc(controlPath+"/connect", func(w http.ResponseWriter, r *http.Request) {
		var req map[string]string
		if json.NewDecoder(r.Body).Decode(&req) != nil || req["device_id"] != target.active.id || req["pub"] != crypto.PublicBase64(id.Public()) {
			http.Error(w, "unknown sender", http.StatusForbidden)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]string{
			"host_pub": crypto.PublicBase64(pub), "session_id": hex.EncodeToString(sid), "ticket": ticket,
		}})
	})
	mux.HandleFunc(controlPath+"/authorize", func(w http.ResponseWriter, r *http.Request) {
		var req map[string]string
		if json.NewDecoder(r.Body).Decode(&req) != nil || req["session_id"] != hex.EncodeToString(sid) || req["pub"] != crypto.PublicBase64(id.Public()) {
			http.Error(w, "unknown session", http.StatusForbidden)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]Device{"data": {ID: source.active.id}})
	})
	session, err := source.Open(ctx, target.active.id)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	var got string
	if err := session.Call(ctx, "list", nil, &got); err != nil {
		t.Fatalf("first RPC: %v (handler ran %d times)", err, calls.Load())
	}
	if got != source.active.id+"/list" || calls.Load() != 1 {
		t.Fatalf("first reply %q, calls %d", got, calls.Load())
	}
}

func localDesktop(t *testing.T, origin string, mem *pstore.Memory, device string, handle Handler) *Service {
	t.Helper()
	cfg, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg.Remote.HubURL = origin
	token, err := relay.IssueHostToken(t.Context(), mem)
	if err != nil {
		t.Fatal(err)
	}
	stage, err := cfg.StageRemoteToken(token, origin, "fixture-public-key")
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.ActivateRemoteToken(stage, config.RemoteCredential{Origin: origin, HostID: device, Authorized: true, Token: token, UserID: "owner"}); err != nil {
		t.Fatal(err)
	}
	s := New(cfg, handle)
	t.Cleanup(s.Close)
	auth, state := s.authority()
	if state != "" {
		t.Fatalf("desktop state %s", state)
	}
	identity, err := peerIdentity(auth, -1)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.RegisterHost(t.Context(), origin+relayPath, token, identity); err != nil {
		t.Fatal(err)
	}
	return s
}
