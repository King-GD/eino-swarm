package remote

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/LubyRuffy/pairlink/client"
	"github.com/LubyRuffy/pairlink/protocol"
)

// useHermeticLAN binds Pairlink direct tests to loopback so they do not need a
// real LAN peer, macOS Local Network permission, or multi-homed hairpin routing.
func useHermeticLAN(t *testing.T) {
	t.Helper()
	originalDiscover, originalAllow := lanDiscoverSubnets, lanAllowAddr
	lanDiscoverSubnets = func() ([]netip.Prefix, error) {
		return []netip.Prefix{netip.MustParsePrefix("127.0.0.1/8")}, nil
	}
	lanAllowAddr = func(address netip.Addr) bool {
		return (address.Is4() && address.IsLoopback()) || lanLocalAddress(address)
	}
	t.Cleanup(func() {
		lanDiscoverSubnets = originalDiscover
		lanAllowAddr = originalAllow
	})
}

func sendFixtureLANControl(t *testing.T, p *hostLinkPhone, id, kind, nonce string) {
	t.Helper()
	wire := fmt.Appendf(nil, `{"v":1,"op":"lan_control","id":%q,"lan":{"type":%q,"nonce":%q}}`, id, kind, nonce)
	if err := p.link.Send(wire); err != nil {
		t.Fatal(err)
	}
}

func receiveFixtureLANControl(t *testing.T, p *hostLinkPhone, id, nonce string) lanControl {
	t.Helper()
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	for {
		select {
		case raw := <-p.link.Recv():
			var env lanEnvelope
			if err := json.Unmarshal(raw, &env); err != nil {
				t.Fatal(err)
			}
			if env.ID == id {
				if env.Version != ProtocolV || env.Op != lanControlOp || env.LAN.Nonce != nonce {
					t.Fatalf("invalid relay control reply for %q", id)
				}
				return env.LAN
			}
		case <-timer.C:
			t.Fatalf("relay control %q timed out", id)
		}
	}
}

func fixtureLANOffer(t *testing.T, p *hostLinkPhone) lanControl {
	t.Helper()
	sendFixtureLANControl(t, p, "lan-hello", "hello", "first-authority")
	offer := receiveFixtureLANControl(t, p, "lan-hello", "first-authority")
	if offer.Type != "offer" || len(offer.Endpoints) == 0 || len(offer.Token) != 43 {
		t.Fatalf("invalid LAN offer type or advertised candidates: %q (%d)", offer.Type, len(offer.Endpoints))
	}
	return offer
}

func dialFixtureLAN(offer lanControl) (*tls.Conn, error) {
	config := &tls.Config{
		MinVersion: tls.VersionTLS13,
		// The offer contains the pin from the encrypted, authenticated relay.
		InsecureSkipVerify: true,
		VerifyConnection: func(state tls.ConnectionState) error {
			if len(state.PeerCertificates) == 1 {
				digest := sha256.Sum256(state.PeerCertificates[0].Raw)
				if hex.EncodeToString(digest[:]) == offer.Pin {
					return nil
				}
			}
			return errors.New("wrong LAN certificate")
		},
	}
	dialer := &net.Dialer{Timeout: 450 * time.Millisecond}
	var errs []error
	for _, address := range offer.Endpoints {
		conn, err := tls.DialWithDialer(dialer, "tcp", net.JoinHostPort(address.Host, strconv.Itoa(address.Port)), config)
		if err == nil {
			return conn, nil
		}
		errs = append(errs, err)
	}
	if len(errs) == 0 {
		return nil, errors.New("LAN offer had no endpoints")
	}
	return nil, errors.Join(errs...)
}

func attachFixtureLAN(t *testing.T, offer lanControl) *tls.Conn {
	t.Helper()
	conn, err := dialFixtureLAN(offer)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.NetConn().Close() })
	wire := fmt.Appendf(nil, `{"v":1,"op":"lan_control","id":"lan-attach","lan":{"type":"attach","token":%q}}`, offer.Token)
	if err := writeLANFrame(conn, wire); err != nil {
		t.Fatal(err)
	}
	var ready lanEnvelope
	readFixtureLAN(t, conn, &ready)
	if ready.LAN.Type != "ready" || ready.ID != "lan-attach" {
		t.Fatalf("host did not acknowledge attached TLS: %q", ready.LAN.Type)
	}
	return conn
}

func writeFixtureLAN(t *testing.T, conn *tls.Conn, req Request) {
	t.Helper()
	req.V = ProtocolV
	raw, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeLANFrame(conn, raw); err != nil {
		t.Fatal(err)
	}
}

func readFixtureLAN(t *testing.T, conn *tls.Conn, output any) int {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	raw, err := readLANFrame(conn)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, output); err != nil {
		t.Fatal(err)
	}
	return len(raw)
}

func TestHostReliableLANDeliversWholeRepliesWithoutRelay(t *testing.T) {
	useHermeticLAN(t)
	e := testEngine(t)
	thread, err := e.CreateThread("large watch reply", "", "")
	if err != nil {
		t.Fatal(err)
	}
	goal := strings.Repeat("g", 52<<10)
	if err := e.Store().UpdateThread(thread.ID, map[string]any{"goal": goal}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10; i++ {
		if err := e.Store().AppendEvent(&store.Event{ThreadID: thread.ID, Kind: "user_message", Text: strings.Repeat("x", 3600)}); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 12; i++ {
		project, err := e.CreateProject(fmt.Sprintf("项目 %02d", i), "", "", true)
		if err != nil {
			t.Fatal(err)
		}
		for j := 0; j < 5; j++ {
			title := fmt.Sprintf("任务 %02d %s", j, strings.Repeat("整理本周的任务状态", 3))
			if _, err := e.CreateThread(title, "", project.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	r := newHostLinkRelay(t, e)
	p := r.phone(t)
	offer := fixtureLANOffer(t, p)
	conn := attachFixtureLAN(t, offer)
	base := r.dataFrames(t, p)
	// The direct socket must have independent liveness from the gateway's
	// authorization controls, without a repurposed application message.
	if err := writeLANFrame(conn, []byte(`{"v":1,"op":"lan_control","id":"lan-pulse","lan":{"type":"pulse","nonce":"direct-proof"}}`)); err != nil {
		t.Fatal(err)
	}
	var pulse lanEnvelope
	readFixtureLAN(t, conn, &pulse)
	if pulse.LAN.Type != "pulsed" || pulse.LAN.Nonce != "direct-proof" {
		t.Fatal("missing direct liveness proof")
	}
	writeFixtureLAN(t, conn, Request{ID: "list", Op: OpList})
	var list Response
	listBytes := readFixtureLAN(t, conn, &list)
	if !list.OK || list.Path != protocol.PathDirect || listBytes < 16_000 || len(list.Projects) != 12 {
		t.Fatalf("large inbox was not delivered whole on direct: bytes=%d path=%q projects=%d", listBytes, list.Path, len(list.Projects))
	}
	writeFixtureLAN(t, conn, Request{ID: "watch", Op: OpWatch, ThreadID: thread.ID, IncludeDetail: true})
	var watch Response
	watchBytes := readFixtureLAN(t, conn, &watch)
	if !watch.OK || watch.Path != protocol.PathDirect || watch.Detail == nil || watch.Detail.Goal != goal || watchBytes < 60<<10 || watch.Seq != 10 {
		t.Fatalf("near-cap watch missing direct data: bytes=%d path=%q seq=%d", watchBytes, watch.Path, watch.Seq)
	}
	if err := e.SetThreadGoal(thread.ID, "new live goal"); err != nil {
		t.Fatal(err)
	}
	var delta Response
	readFixtureLAN(t, conn, &delta)
	if delta.Op != OpEvent || delta.Event == nil || delta.Event.Kind != engine.KindGoal || delta.Event.Seq <= watch.Seq {
		t.Fatalf("wrong direct watch event: op=%q", delta.Op)
	}
	if leaked := r.dataFrames(t, p) - base; leaked != 0 {
		t.Fatalf("gateway forwarded %d host frames during direct RPCs with no authorization traffic", leaked)
	}
	sendFixtureLANControl(t, p, "lan-probe", "probe", "refresh-authority")
	if proof := receiveFixtureLANControl(t, p, "lan-probe", "refresh-authority"); proof.Type != "proof" {
		t.Fatalf("missing fresh gateway proof: %q", proof.Type)
	}
	if forwarded := r.dataFrames(t, p) - base; forwarded != 1 {
		t.Fatalf("gateway should see one host authorization control, got %d", forwarded)
	}
	bindings, err := r.host.ListBindings(t.Context())
	if err != nil || len(bindings) != 1 || bindings[0].Path != protocol.PathDirect {
		t.Fatalf("PC binding should show authenticated direct traffic: %+v, %v", bindings, err)
	}
}

func TestHostReliableLANAcknowledgesFallbackBeforeResolvingAnUncertainWrite(t *testing.T) {
	useHermeticLAN(t)
	e := testEngine(t)
	r := newHostLinkRelay(t, e)
	p := r.phone(t)
	conn := attachFixtureLAN(t, fixtureLANOffer(t, p))
	sneak := Request{ID: "wrong-path", Op: OpProjectCreate, ProjectPatch: json.RawMessage(`{"name":"should not be created"}`)}
	p.send(t, sneak)
	mutation := Request{ID: "create-once", Op: OpProjectCreate, ProjectPatch: json.RawMessage(`{"name":"committed once"}`)}
	writeFixtureLAN(t, conn, mutation)
	// Receive only the length prefix and close before the application can read
	// its acknowledgment. The real dispatcher must already have committed.
	if err := conn.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	var header [4]byte
	if _, err := io.ReadFull(conn, header[:]); err != nil {
		t.Fatal(err)
	}
	projects, err := e.ListProjects()
	if err != nil || len(projects) != 1 || projects[0].Name != "committed once" {
		t.Fatalf("unexpected state at the truncated receipt: %+v, %v", projects, err)
	}
	if err := conn.NetConn().Close(); err != nil {
		t.Fatal(err)
	}
	sendFixtureLANControl(t, p, "lan-fallback", "fallback", "to-relay")
	if ack := receiveFixtureLANControl(t, p, "lan-fallback", "to-relay"); ack.Type != "fallback_ready" {
		t.Fatalf("fallback was not acknowledged: %q", ack.Type)
	}
	sendFixtureLANControl(t, p, "lan-receipt", "receipt", mutation.ID)
	control := receiveFixtureLANControl(t, p, "lan-receipt", mutation.ID)
	var recorded Response
	if control.Type != "receipt_result" || json.Unmarshal(control.Receipt, &recorded) != nil ||
		!recorded.OK || recorded.ID != mutation.ID || len(recorded.Projects) != 1 {
		t.Fatalf("did not reconcile exact write receipt: %q", control.Type)
	}
	sendFixtureLANControl(t, p, "lan-unknown-receipt", "receipt", "unknown-write")
	if got := receiveFixtureLANControl(t, p, "lan-unknown-receipt", "unknown-write"); got.Type != "receipt_missing" {
		t.Fatalf("unknown outcome became a confirmed result: %q", got.Type)
	}
	p.send(t, mutation)
	p.send(t, Request{ID: "relay-list", Op: OpList})
	got := p.receive(t, func(resp Response) bool { return resp.ID == "relay-list" })
	if !got.OK || got.Path != protocol.PathRelay || len(got.Projects) != 1 || got.Projects[0].ID != recorded.Projects[0].ID {
		t.Fatalf("wrong post-fallback task state: %+v", got.Projects)
	}
}

func TestLANReportRefusesInsecureHubAndMalformedAttempt(t *testing.T) {
	group := new(hostLinkGroup)
	group.startLANReports("http://example.invalid", "secret")
	if group.reports != nil {
		t.Fatal("unsafe reporter")
	}
	route := &hostLAN{reports: make(chan lanFailure, 1)}
	route.report(strings.Repeat("z", 32), "direct", "read_failed")
	if len(route.reports) != 0 {
		t.Fatal("invalid attempt")
	}
	for range 2 {
		route.report(strings.Repeat("1", 32), "direct", "read_failed")
	}
	if len(route.reports) != 1 {
		t.Fatal("unbounded reports")
	}
}

func TestLANReportsExpiredOfferAndDirectLoss(t *testing.T) {
	useHermeticLAN(t)
	hub := newHostLinkRelay(t, testEngine(t))
	peer := hub.phone(t)
	token, err := hub.host.cfg.HostToken()
	if err != nil {
		t.Fatal(err)
	}
	for index, reason := range []string{"no_connection", "tls_failed", "attach_failed", "read_failed"} {
		attempt := fmt.Sprintf("%032x", index+1)
		sendFixtureLANControl(t, peer, "lan-retry", "retry", attempt)
		offer := receiveFixtureLANControl(t, peer, "lan-retry", attempt)
		if offer.Type != "offer" {
			t.Fatal(offer.Type)
		}
		switch reason {
		case "tls_failed":
			endpoint := offer.Endpoints[0]
			conn, err := net.Dial("tcp", net.JoinHostPort(endpoint.Host, strconv.Itoa(endpoint.Port)))
			if err != nil {
				t.Fatal(err)
			}
			conn.Close()
		case "attach_failed":
			conn, err := dialFixtureLAN(offer)
			if err != nil {
				t.Fatal(err)
			}
			conn.Close()
		case "read_failed":
			conn := attachFixtureLAN(t, offer)
			conn.NetConn().Close()
		}
		select {
		case req := <-hub.reports:
			var body map[string]string
			if json.NewDecoder(req.Body).Decode(&body) != nil || req.Method != "POST" || req.Header.Get("Authorization") != "Bearer "+token ||
				body["side"] != "desktop" || body["peer"] != hex.EncodeToString(peer.id.Public()) || body["session"] != hex.EncodeToString(peer.session) || body["attempt"] != attempt || body["reason"] != reason || len(body) != 6 {
				t.Fatalf("unexpected report for %s: %s", reason, body["reason"])
			}
		case <-time.After(4 * time.Second):
			t.Fatal("missing", reason)
		}
	}
}

func TestHostReliableLANRecoversWithoutInterruptingRelay(t *testing.T) {
	useHermeticLAN(t)
	peer := newHostLinkRelay(t, testEngine(t)).phone(t)
	for _, round := range []string{"first", "second"} {
		sendFixtureLANControl(t, peer, "lan-retry", "retry", round)
		offer := receiveFixtureLANControl(t, peer, "lan-retry", round)
		if offer.Type != "offer" {
			t.Fatal(offer.Type)
		}
		sendFixtureLANControl(t, peer, "lan-duplicate", "retry", "other")
		if got := receiveFixtureLANControl(t, peer, "lan-duplicate", "other"); got.Type != "unavailable" {
			t.Fatal(got.Type)
		}
		peer.send(t, Request{ID: round, Op: OpList})
		if got := peer.receive(t, func(resp Response) bool { return resp.ID == round }); !got.OK || got.Path != protocol.PathRelay {
			t.Fatal("lost relay during retry")
		}
		conn := attachFixtureLAN(t, offer)
		writeFixtureLAN(t, conn, Request{ID: round + "-direct", Op: OpList})
		var reply Response
		readFixtureLAN(t, conn, &reply)
		if !reply.OK || reply.Path != protocol.PathDirect {
			t.Fatal("failed to resume LAN")
		}
		sendFixtureLANControl(t, peer, "lan-back", "fallback", round)
		if got := receiveFixtureLANControl(t, peer, "lan-back", round); got.Type != "fallback_ready" {
			t.Fatal(got.Type)
		}
	}
}

func TestHostReliableLANRejectsLateAttachAndExpiresRevokedAuthority(t *testing.T) {
	useHermeticLAN(t)
	r := newHostLinkRelay(t, testEngine(t))
	t.Run("unresolved local revocation closes background listeners but leaves plain relay alone", func(t *testing.T) {
		plain := r.phone(t)
		plainLink := currentHostLink(t, r.host, plain)
		peer := r.phone(t)
		sendFixtureLANControl(t, peer, "lan-retry", "retry", "unresolved")
		offer := receiveFixtureLANControl(t, peer, "lan-retry", "unresolved")
		if offer.Type != "offer" {
			t.Fatal(offer.Type)
		}
		link := currentHostLink(t, r.host, peer)
		r.host.mu.Lock()
		owner := r.host.links
		r.host.mu.Unlock()
		r.host.revokeLANBinding(owner, client.BindingView{})
		if plainLink.ctx.Err() != nil || link.ctx.Err() == nil {
			t.Fatal("incorrect link retired")
		}
		if conn, err := dialFixtureLAN(offer); err == nil {
			_ = conn.NetConn().Close()
			t.Fatal("unresolved revocation left retry listener open")
		}
	})
	t.Run("idle expired offer does not strand the session", func(t *testing.T) {
		peer := r.phone(t)
		first := fixtureLANOffer(t, peer)
		time.Sleep(lanCandidateWindow + 100*time.Millisecond)
		sendFixtureLANControl(t, peer, "lan-retry", "retry", "after-expiry")
		fresh := receiveFixtureLANControl(t, peer, "lan-retry", "after-expiry")
		if fresh.Type != "offer" || first.Token == fresh.Token || first.Pin == fresh.Pin {
			t.Fatal("retry reused an expired offer or lost the binding")
		}
		sendFixtureLANControl(t, peer, "lan-cancel", "fallback", "cancel")
		if got := receiveFixtureLANControl(t, peer, "lan-cancel", "cancel"); got.Type != "fallback_ready" {
			t.Fatal(got.Type)
		}
		if conn, err := dialFixtureLAN(fresh); err == nil {
			_ = conn.NetConn().Close()
			t.Fatal("cancelled retry left a listener open")
		}
	})
	t.Run("first relay RPC fences an unspent offer", func(t *testing.T) {
		p := r.phone(t)
		offer := fixtureLANOffer(t, p)
		p.send(t, Request{ID: "first-list", Op: OpList})
		if got := p.receive(t, func(resp Response) bool { return resp.ID == "first-list" }); !got.OK || got.Path != protocol.PathRelay {
			t.Fatal("the first relay request did not claim its route")
		}
		if conn, err := dialFixtureLAN(offer); err == nil {
			_ = conn.NetConn().Close()
			t.Fatal("obsolete offer was still reachable")
		}
	})
	t.Run("local revocation closes TLS before returning", func(t *testing.T) {
		p := r.phone(t)
		conn := attachFixtureLAN(t, fixtureLANOffer(t, p))
		bindings, err := r.host.ListBindings(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		var binding string
		for _, row := range bindings {
			if row.SessionID == p.link.SessionID() {
				binding = row.ID
			}
		}
		if binding == "" {
			t.Fatal("direct test binding was not found")
		}
		link := currentHostLink(t, r.host, p)
		r.host.mu.Lock()
		owner, relayConn := r.host.links, r.host.conn
		r.host.mu.Unlock()
		relayLink, err := relayConn.WaitLink(t.Context(), p.id.Public())
		if err != nil {
			t.Fatal(err)
		}
		if err := r.host.RevokeBinding(t.Context(), binding); err != nil {
			t.Fatal(err)
		}
		if link.ctx.Err() == nil {
			t.Fatal("confirmed revocation returned with a live host link")
		}
		assertFixtureLANClosed(t, conn, time.Second)
		// A dependency callback captured before revocation may arrive late.
		r.host.acceptLink(owner, relayLink)
		r.host.mu.Lock()
		replacement := owner.current[string(p.id.Public())]
		r.host.mu.Unlock()
		if replacement != nil && replacement != link {
			t.Fatal("a delayed Pairlink callback revived the revoked session")
		}
	})
	t.Run("local revocation also closes an unspent listener", func(t *testing.T) {
		p := r.phone(t)
		offer := fixtureLANOffer(t, p)
		binding, err := r.store.BindingByPeers(t.Context(), p.public, p.id.Public())
		if err != nil {
			t.Fatal(err)
		}
		if err := r.host.RevokeBinding(t.Context(), binding.ID); err != nil {
			t.Fatal(err)
		}
		if conn, err := dialFixtureLAN(offer); err == nil {
			_ = conn.NetConn().Close()
			t.Fatal("revoked device could still connect to its offered listener")
		}
	})
	t.Run("a revoked gateway binding cannot renew the direct lease", func(t *testing.T) {
		p := r.phone(t)
		conn := attachFixtureLAN(t, fixtureLANOffer(t, p))
		binding, err := r.store.BindingByPeers(context.Background(), p.public, p.id.Public())
		if err != nil {
			t.Fatal(err)
		}
		started := time.Now()
		if err := r.store.RevokeBinding(context.Background(), binding.ID); err != nil {
			t.Fatal(err)
		}
		// Leave both WebSockets physically open. The gateway refuses to
		// forward the probe after its authoritative binding was removed.
		sendFixtureLANControl(t, p, "lan-no-longer-bound", "probe", "cannot-renew")
		assertFixtureLANClosed(t, conn, lanAuthorization+500*time.Millisecond)
		if d := time.Since(started); d < lanAuthorization-time.Second {
			t.Fatalf("TLS closed at %v, before the no-proof lease expired", d)
		}
	})
}

func TestHostReliableLANRejectsAnUnpinnedCertificateAndWrongTicket(t *testing.T) {
	useHermeticLAN(t)
	r := newHostLinkRelay(t, testEngine(t))
	p := r.phone(t)
	offer := fixtureLANOffer(t, p)
	malformed, err := dialFixtureLAN(offer)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeLANFrame(malformed, []byte(`{"op":"list"}`)); err != nil {
		_ = malformed.NetConn().Close()
		t.Fatal(err)
	}
	assertFixtureLANClosed(t, malformed, time.Second)
	_ = malformed.NetConn().Close()
	unpinned := offer
	unpinned.Pin = strings.Repeat("0", 64)
	if conn, err := dialFixtureLAN(unpinned); err == nil {
		_ = conn.NetConn().Close()
		t.Fatal("phone accepted the wrong certificate")
	}
	wrongToken, err := dialFixtureLAN(offer)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = wrongToken.NetConn().Close() })
	if err := writeLANFrame(wrongToken, []byte(`{"v":1,"op":"lan_control","id":"lan-bad-token","lan":{"type":"attach","token":"wrong"}}`)); err != nil {
		t.Fatal(err)
	}
	assertFixtureLANClosed(t, wrongToken, time.Second)
	conn := attachFixtureLAN(t, offer)
	if replay, err := dialFixtureLAN(offer); err == nil {
		_ = replay.NetConn().Close()
		t.Fatal("consumed offer left a TLS listener accessible")
	}
	writeFixtureLAN(t, conn, Request{ID: "relay-only", Op: OpHostUpdateCheck})
	var refusal Response
	readFixtureLAN(t, conn, &refusal)
	if refusal.ID != "relay-only" || refusal.OK || refusal.Code != "link_required" {
		t.Fatalf("a direct request reached the relay-only update operation: %+v", refusal)
	}
	sendFixtureLANControl(t, p, "lan-second-hello", "hello", "different-nonce")
	if response := receiveFixtureLANControl(t, p, "lan-second-hello", "different-nonce"); response.Type != "unavailable" {
		t.Fatalf("a second offer could replace the active data route: %q", response.Type)
	}
}

func assertFixtureLANClosed(t *testing.T, conn *tls.Conn, budget time.Duration) {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(budget)); err != nil {
		t.Fatal(err)
	}
	_, err := readLANFrame(conn)
	var netErr net.Error
	if err == nil || errors.As(err, &netErr) && netErr.Timeout() {
		t.Fatalf("direct TLS was still live after %v: %v", budget, err)
	}
}
