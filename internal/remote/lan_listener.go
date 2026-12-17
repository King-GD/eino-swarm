package remote

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

type lanListener struct {
	conn   *net.TCPListener
	subnet netip.Prefix
}

type lanCandidate struct {
	attempt   string
	progress  atomic.Uint32
	ctx       context.Context
	cancel    context.CancelFunc
	closeOnce sync.Once
	listeners []lanListener
	tls       *tls.Config
	offer     lanControl
}

// lanDiscoverSubnets and lanAllowAddr are production defaults. Hermetic tests
// replace them with a loopback fixture so macOS Local Network permission and
// multi-homed hairpin routing cannot strand make test-go.
var (
	lanDiscoverSubnets = localLANSubnets
	lanAllowAddr       = lanLocalAddress
)

func openLANCandidate(ctx context.Context) (*lanCandidate, error) {
	subnets, err := lanDiscoverSubnets()
	if err != nil {
		return nil, err
	}
	tlsConfig, pin, err := newLANTLS()
	if err != nil {
		return nil, err
	}
	var token [32]byte
	if _, err := rand.Read(token[:]); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, lanCandidateWindow)
	candidate := &lanCandidate{
		ctx: ctx, cancel: cancel, tls: tlsConfig,
		offer: lanControl{Type: "offer", Pin: pin, Token: base64.RawURLEncoding.EncodeToString(token[:])},
	}
	for _, subnet := range subnets {
		if ctx.Err() != nil {
			break
		}
		address := subnet.Addr()
		conn, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IP(address.AsSlice())})
		if err != nil {
			continue
		}
		candidate.listeners = append(candidate.listeners, lanListener{conn: conn, subnet: subnet.Masked()})
		candidate.offer.Endpoints = append(candidate.offer.Endpoints, lanEndpoint{
			Host: address.String(), Port: conn.Addr().(*net.TCPAddr).Port,
		})
		if len(candidate.listeners) == lanMaxEndpoints {
			break
		}
	}
	if len(candidate.listeners) == 0 || ctx.Err() != nil {
		candidate.close()
		return nil, errors.New("no local LAN listener")
	}
	return candidate, nil
}

func localLANSubnets() ([]netip.Prefix, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var subnets []netip.Prefix
	seen := make(map[netip.Addr]bool)
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 {
			continue
		}
		addresses, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, address := range addresses {
			ipnet, ok := address.(*net.IPNet)
			if !ok {
				continue
			}
			addr, ok := netip.AddrFromSlice(ipnet.IP)
			addr = addr.Unmap()
			ones, bits := ipnet.Mask.Size()
			if !ok || bits != addr.BitLen() || ones == 0 || seen[addr] || !lanLocalAddress(addr) {
				continue
			}
			seen[addr] = true
			subnets = append(subnets, netip.PrefixFrom(addr, ones))
		}
	}
	slices.SortStableFunc(subnets, func(a, b netip.Prefix) int {
		if a.Addr().IsLinkLocalUnicast() == b.Addr().IsLinkLocalUnicast() {
			return 0
		}
		if a.Addr().IsLinkLocalUnicast() {
			return 1
		}
		return -1
	})
	return subnets, nil
}

func lanLocalAddress(address netip.Addr) bool {
	// IPv6 link-local addresses require interface scope, which is local to each
	// device. Advertise ULA addresses and unscoped IPv4 endpoints.
	return address.IsPrivate() || address.Is4() && address.IsLinkLocalUnicast()
}

// admitsPeer accepts a dialer that is on any of this candidate's advertised
// subnets. Same-host hairpin on a multi-homed machine may egress via another
// local interface than the listener that accepted the TCP socket.
func (c *lanCandidate) admitsPeer(peer netip.Addr) bool {
	if !lanAllowAddr(peer) {
		return false
	}
	for _, listener := range c.listeners {
		if listener.subnet.Contains(peer) {
			return true
		}
	}
	return false
}

func newLANTLS() (*tls.Config, string, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, "", err
	}
	now := time.Now()
	cert := &x509.Certificate{
		NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour),
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		return nil, "", err
	}
	pin := sha256.Sum256(der)
	return &tls.Config{
		MinVersion: tls.VersionTLS13, SessionTicketsDisabled: true,
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}},
	}, hex.EncodeToString(pin[:]), nil
}

func (c *lanCandidate) close() {
	c.closeOnce.Do(func() {
		c.cancel()
		for _, listener := range c.listeners {
			_ = listener.conn.Close()
		}
	})
}

func (c *lanCandidate) observe(step uint32) {
	for old := c.progress.Load(); old < step; old = c.progress.Load() {
		if c.progress.CompareAndSwap(old, step) {
			return
		}
	}
}

func (c *lanCandidate) failure() string {
	return [...]string{"no_connection", "peer_rejected", "tls_failed", "attach_failed"}[c.progress.Load()]
}

func (c *lanCandidate) accept(listener lanListener, attached func(*tls.Conn, lanEnvelope) bool) {
	deadline, _ := c.ctx.Deadline()
	_ = listener.conn.SetDeadline(deadline)
	for c.ctx.Err() == nil {
		raw, err := listener.conn.AcceptTCP()
		if err != nil {
			return
		}
		peer := raw.RemoteAddr().(*net.TCPAddr).AddrPort().Addr().Unmap()
		c.observe(1)
		if c.admitsPeer(peer) {
			conn := tls.Server(raw, c.tls)
			if c.readAttach(conn, deadline, attached) {
				return
			}
		}
		_ = raw.Close()
	}
}

func (c *lanCandidate) readAttach(conn *tls.Conn, deadline time.Time, attached func(*tls.Conn, lanEnvelope) bool) bool {
	c.observe(2)
	cancelRead := context.AfterFunc(c.ctx, func() { _ = conn.NetConn().Close() })
	defer cancelRead()
	if err := conn.SetDeadline(deadline); err != nil {
		return false
	}
	if err := conn.HandshakeContext(c.ctx); err != nil {
		return false
	}
	c.observe(3)
	raw, err := readBoundedLANFrame(conn, lanMaxControlBytes)
	if err != nil {
		return false
	}
	var req lanEnvelope
	if json.Unmarshal(raw, &req) != nil || !req.validRequest() || req.LAN.Type != "attach" {
		return false
	}
	if !cancelRead() || conn.SetDeadline(time.Time{}) != nil {
		return false
	}
	return attached(conn, req)
}
