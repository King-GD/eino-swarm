package remote

import (
	"context"
	"encoding/hex"
	"sync"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/update"
	"github.com/LubyRuffy/pairlink/client"
	"github.com/LubyRuffy/pairlink/crypto"
	"github.com/LubyRuffy/pairlink/protocol"
)

// The dependency replaces its peer→Link entry without closing the old inbox.
// Host owns that missing lifecycle, including superseded links still cleaning up.
// Admission and current are protected by Host.mu; waiting never holds that lock.
type hostLinkGroup struct {
	reports chan lanFailure
	ctx     context.Context
	cancel  context.CancelFunc
	current map[string]*hostLink
	revoked map[string]struct{}
	wg      sync.WaitGroup
}

type hostLink struct {
	ctx       context.Context
	cancel    context.CancelFunc
	done      chan struct{}
	sessionID string
	deviceFP  string
	lan       *hostLAN
}

type hostStop struct {
	attempt   *hostStart
	conn      *client.Conn
	links     *hostLinkGroup
	reconnect *hostReconnect
}

func (h *Host) stopLocked() hostStop {
	previous := hostStop{attempt: h.starting, conn: h.conn, links: h.links, reconnect: h.reconnect}
	h.starting, h.conn, h.links, h.reconnect = nil, nil, nil, nil
	h.offerURI = ""
	if previous.attempt != nil {
		previous.attempt.cancel()
	}
	if previous.reconnect != nil {
		previous.reconnect.cancel()
	}
	if previous.links != nil {
		previous.links.cancel()
	}
	return previous
}

func (s hostStop) finish() {
	if s.conn != nil {
		s.conn.OnLink(nil)
		_ = s.conn.Close()
	}
	if s.attempt != nil {
		<-s.attempt.done
	}
	if s.links != nil {
		s.links.wg.Wait()
	}
	// The waiter may be inside the attempt above. Join it after that attempt
	// so Stop cannot return while a cancelled dial is still publishing.
	if s.reconnect != nil {
		<-s.reconnect.done
	}
}

func (h *Host) acceptLink(owner *hostLinkGroup, l *client.Link) {
	h.mu.Lock()
	// OnLink(nil) cannot retract a callback already captured by pairlink. An
	// old connection must not install a pump after Stop or into a new Reload.
	if h.links != owner || owner.ctx.Err() != nil {
		h.mu.Unlock()
		return
	}
	if _, revoked := owner.revoked[l.SessionID()]; revoked {
		h.mu.Unlock()
		return
	}
	peer := string(l.PeerPub)
	if old := owner.current[peer]; old != nil {
		old.cancel()
	}
	ctx, cancel := context.WithCancel(owner.ctx)
	active := &hostLink{
		ctx: ctx, cancel: cancel, done: make(chan struct{}),
		sessionID: l.SessionID(), deviceFP: crypto.Fingerprint(l.PeerPub),
		lan: newHostLAN(ctx, cancel, l.Send),
	}
	active.lan.reports = owner.reports
	active.lan.identity = lanFailure{Side: "desktop", Session: active.sessionID, Peer: hex.EncodeToString(l.PeerPub)}
	owner.current[peer] = active
	owner.wg.Add(1)
	cfg := h.cfg.Remote
	h.mu.Unlock()
	go h.serveLink(owner, peer, active, l, cfg)
}

func (h *Host) serveLink(owner *hostLinkGroup, peer string, active *hostLink, l *client.Link, cfg config.RemoteConfig) {
	defer func() {
		active.cancel()
		h.mu.Lock()
		if owner.current[peer] == active {
			delete(owner.current, peer)
		}
		h.mu.Unlock()
		close(active.done)
		owner.wg.Done()
	}()
	if active.ctx.Err() != nil {
		return
	}
	h.log.Info("remote device linked", "path", l.Path(), "session", l.SessionID())
	pump := newLinkPump(h.eng, cfg, l)
	h.mu.Lock()
	pump.search = h.search
	h.mu.Unlock()
	pump.allow = h.phoneAllows
	pump.linkContext = active.ctx
	pump.hostUpdateTrial = func() HostUpdateTrial {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.updateTrial
	}
	pump.hostUpdateAccess = func() (*update.HostService, string, bool) {
		h.mu.Lock()
		defer h.mu.Unlock()
		current := h.links == owner && owner.current[peer] == active && active.ctx.Err() == nil
		// The phone compares metadata and status with the checker's
		// canonical versions before offering or confirming an update.
		version := h.version
		if canonical := update.Canonical(version); h.hostUpdater != nil && canonical != "" {
			version = canonical
		}
		return h.hostUpdater, version, current
	}
	pump.hostUpdateRelay = active.lan.isRelay
	pump.pathFn = active.lan.path
	pump.send = active.lan.send
	defer pump.Close()
	active.lan.serve(l.Recv(), pump)
}

func (h *Host) liveLANPaths(rows []Binding) []Binding {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.links == nil {
		return rows
	}
	for i := range rows {
		row := &rows[i]
		if !row.Online {
			continue
		}
		for _, link := range h.links.current {
			if row.SessionID == link.sessionID && row.DeviceFP == link.deviceFP && link.lan.path() == protocol.PathDirect {
				row.Path = protocol.PathDirect
				break
			}
		}
	}
	return rows
}

func (h *Host) revokeLANBinding(owner *hostLinkGroup, binding client.BindingView) {
	h.mu.Lock()
	var retire []*hostLAN
	if h.links == owner {
		if binding.SessionID != "" {
			if owner.revoked == nil {
				owner.revoked = make(map[string]struct{})
			}
			owner.revoked[binding.SessionID] = struct{}{}
		}
		for _, link := range owner.current {
			matches := binding.SessionID == link.sessionID && binding.DeviceFP == link.deviceFP
			if matches || binding.ID == "" && link.lan.hasLANExposure() {
				link.cancel()
				retire = append(retire, link.lan)
			}
		}
	}
	h.mu.Unlock()
	for _, link := range retire {
		link.revoke()
	}
}
