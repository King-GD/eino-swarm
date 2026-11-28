// Package desktoppair connects account-authorized desktop peers over a
// dedicated Pairlink relay. The desktop's engine owns the collaboration data.
package desktoppair

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/pairlink/client"
	"github.com/LubyRuffy/pairlink/crypto"
)

const (
	controlPath = "/client/desktop/peer/v1"
	relayPath   = controlPath + "/relay"
	callTimeout = 15 * time.Second
	sendLanes   = 8
)

type Device struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Pub    string `json:"pub"`
	Online bool   `json:"online"`
}

type Status struct {
	Enabled bool     `json:"enabled"`
	Online  bool     `json:"online"`
	State   string   `json:"state"`
	Devices []Device `json:"devices"`
}

// Handler dispatches a request after verifying the peer's actual device ID.
type Handler func(context.Context, string, string, json.RawMessage) (any, error)

type authority struct {
	origin, token, id, owner, name string
}

// Service owns the receiver socket and all authenticated incoming operations.
type Service struct {
	cfg    *config.Config
	handle Handler
	http   *http.Client
	mu     sync.Mutex
	active *receiver
	state  string
	wake   chan struct{}
	cancel context.CancelFunc
	done   chan struct{}
	ctx    context.Context
	lanes  chan int
	start  sync.Once
}

type receiver struct {
	authority
	conn   *client.Conn
	ctx    context.Context
	cancel context.CancelFunc
	mu     sync.Mutex
	closed bool
	wg     sync.WaitGroup
	slots  chan struct{}
}

func New(cfg *config.Config, handler Handler) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	s := &Service{
		cfg: cfg, handle: handler, ctx: ctx, cancel: cancel,
		wake: make(chan struct{}, 1), done: make(chan struct{}), lanes: make(chan int, sendLanes),
		http: &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
	}
	for i := range sendLanes {
		s.lanes <- i
	}
	return s
}

// Start permits the configured receiver after the engine's startup admission.
func (s *Service) Start() {
	if !s.cfg.Snapshot().Remote.PeersEnabled {
		return
	}
	s.start.Do(func() { go s.run(s.ctx) })
}

func (s *Service) Close() {
	s.cancel()
	s.start.Do(func() { close(s.done) })
	<-s.done
}

func (s *Service) Refresh() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Service) authority() (authority, string) {
	if s.ctx.Err() != nil {
		return authority{}, "offline"
	}
	cfg := s.cfg.Snapshot()
	if !cfg.Remote.PeersEnabled {
		return authority{}, "disabled"
	}
	auth, err := accountAuthority(cfg)
	if err != nil {
		return authority{}, Code(err)
	}
	if cfg.Remote.PeerOrigin != auth.origin || cfg.Remote.PeerOwner != auth.owner {
		return authority{}, "disabled"
	}
	return auth, ""
}

func accountAuthority(cfg *config.Config) (authority, error) {
	cred, err := cfg.ReadRemoteCredential()
	origin, originErr := config.RemoteOrigin(cfg.Remote.HubURL)
	if err != nil || originErr != nil || cfg.Remote.AuthMode != config.RemoteAuthAccount || !cred.Authorized ||
		cred.Origin != origin || cred.Token == "" || cred.HostID == "" || cred.UserID == "" {
		return authority{}, &Error{Kind: "sign_in_required", Message: "Sign in to a Gateway account before enabling desktop collaboration"}
	}
	return authority{origin: origin, token: cred.Token, id: cred.HostID, owner: cred.UserID, name: cfg.Remote.DisplayName}, nil
}

func (s *Service) receiver() (*receiver, string) {
	auth, unavailable := s.authority()
	if unavailable != "" {
		return nil, unavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.active
	if r != nil && auth == r.authority && r.ctx.Err() == nil && r.conn.Connected() {
		return r, "online"
	}
	if s.state == "" || s.state == "online" {
		return nil, "connecting"
	}
	return nil, s.state
}

func (s *Service) Status(ctx context.Context) (Status, error) {
	r, state := s.receiver()
	result := Status{Enabled: s.cfg.DesktopPeersAllowed(), State: state, Devices: []Device{}}
	if r == nil {
		return result, nil
	}
	var data struct {
		Devices []Device `json:"devices"`
	}
	if err := s.control(ctx, r.authority, http.MethodGet, "/devices", nil, &data); err != nil {
		s.Refresh()
		result.State = Code(err)
		return result, nil
	}
	if current, _ := s.receiver(); current != r {
		result.State = "connecting"
		return result, nil
	}
	result.Online = true
	if data.Devices != nil {
		result.Devices = data.Devices
	}
	return result, nil
}

func (s *Service) SetEnabled(enabled bool) error {
	if err := s.cfg.Update(func(next *config.Config) error {
		if enabled {
			auth, err := accountAuthority(next)
			if err != nil {
				return err
			}
			next.Remote.PeerOrigin, next.Remote.PeerOwner = auth.origin, auth.owner
		} else {
			next.Remote.PeerOrigin, next.Remote.PeerOwner = "", ""
		}
		next.Remote.PeersEnabled = enabled
		return nil
	}); err != nil {
		return err
	}
	if enabled {
		s.Start()
	} else {
		s.mu.Lock()
		if s.active != nil {
			s.active.cancel()
		}
		s.mu.Unlock()
	}
	s.Refresh()
	return nil
}

func (s *Service) run(ctx context.Context) {
	defer close(s.done)
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	var active *receiver
	defer func() {
		if active != nil {
			active.close()
		}
	}()
	for {
		auth, state := s.authority()
		if active != nil && (active.authority != auth || active.ctx.Err() != nil || !active.conn.Connected()) {
			prior := active.authority
			active.close()
			active = nil
			if prior != auth {
				revoke, cancel := context.WithTimeout(ctx, 2*time.Second)
				_ = s.control(revoke, prior, http.MethodDelete, "/register", nil, nil)
				cancel()
			}
		}
		if active == nil && state == "" {
			var err error
			active, err = s.register(ctx, auth)
			if err != nil {
				state = Code(err)
			}
		}
		if active != nil {
			state = "online"
		}
		s.mu.Lock()
		s.active, s.state = active, state
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-s.wake:
		}
	}
}

// Reuse a fixed set of keys for one device credential. Pairlink retains peer
// key slots for the lifetime of a receiver connection. Each ticket and Noise
// handshake still creates a fresh encrypted session.
func peerIdentity(auth authority, lane int) (*crypto.Identity, error) {
	hash := hmac.New(sha256.New, []byte(auth.token))
	hash.Write([]byte("zwai/desktop-peer/v1/" + auth.origin + "/" + auth.id + "/" + strconv.Itoa(lane)))
	return crypto.FromPrivate(hash.Sum(nil))
}

func (s *Service) register(ctx context.Context, auth authority) (*receiver, error) {
	identity, err := peerIdentity(auth, -1)
	if err != nil {
		return nil, err
	}
	attempt, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var own Device
	pub := crypto.PublicBase64(identity.Public())
	body := map[string]string{"pub": pub, "name": auth.name}
	if err := s.control(attempt, auth, http.MethodPost, "/register", body, &own); err != nil {
		return nil, err
	}
	if own.ID != auth.id || own.Pub != pub {
		return nil, &Error{Kind: "authority_changed", Message: "Gateway returned a different desktop identity"}
	}
	generation, stop := context.WithCancel(ctx)
	conn, err := client.Dial(attempt, client.Config{
		HubURL: auth.origin + relayPath, Identity: identity, Token: auth.token,
		DisableUDP: true, HTTPClient: s.http, Name: auth.name,
	})
	if err != nil {
		stop()
		return nil, &Error{Kind: "offline", Message: "Could not connect to the desktop relay"}
	}
	r := &receiver{authority: auth, conn: conn, ctx: generation, cancel: stop, slots: make(chan struct{}, 32)}
	conn.OnLink(func(link *client.Link) { r.accept(s, link) })
	return r, nil
}

func (r *receiver) accept(s *Service, link *client.Link) {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	select {
	case r.slots <- struct{}{}:
	default:
		r.mu.Unlock()
		return
	}
	r.wg.Add(1)
	r.mu.Unlock()
	go func() {
		defer r.wg.Done()
		defer func() { <-r.slots }()
		r.serve(s, link)
	}()
}

func (r *receiver) close() {
	r.mu.Lock()
	r.closed = true
	r.mu.Unlock()
	r.cancel()
	_ = r.conn.Close()
	r.wg.Wait()
}

func validDeviceID(id string) bool {
	decoded, err := hex.DecodeString(id)
	return err == nil && len(decoded) == 16
}

var errInvalidResponse = errors.New("invalid desktop collaboration response")
