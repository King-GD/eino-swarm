package remote

import (
	"context"
	"crypto/subtle"
	"crypto/tls"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/LubyRuffy/pairlink/protocol"
)

type lanPhase uint8

const (
	lanRelay lanPhase = iota
	lanConnecting
	lanDirect
	lanAwaitingFallback
)

type lanRequest struct {
	payload []byte
	phase   lanPhase
	epoch   uint64
}

// hostLAN moves one authenticated Pairlink peer between data paths. Relay
// control stays alive while one LinkPump continues to own all application work.
type hostLAN struct {
	reports  chan<- lanFailure
	identity lanFailure
	attempt  string
	ctx      context.Context
	cancel   context.CancelFunc
	retire   context.CancelFunc
	relay    func([]byte) error
	requests chan lanRequest
	changes  chan struct{}
	wg       sync.WaitGroup

	relayWrite  sync.Mutex
	directWrite sync.Mutex
	mu          sync.Mutex
	phase       lanPhase
	epoch       uint64
	deadline    time.Time
	lastNonce   string
	negotiated  bool
	opening     bool
	wasDirect   bool
	candidate   *lanCandidate
	direct      *tls.Conn
	receipts    lanReceipts
}

func newHostLAN(ctx context.Context, retire context.CancelFunc, relay func([]byte) error) *hostLAN {
	ctx, cancel := context.WithCancel(ctx)
	return &hostLAN{
		ctx: ctx, cancel: cancel, retire: retire, relay: relay,
		requests: make(chan lanRequest, 32), changes: make(chan struct{}, 1),
	}
}

func (r *hostLAN) serve(in <-chan []byte, pump *LinkPump) {
	r.wg.Go(func() { r.dispatch(pump) })
	r.wg.Go(r.watchAuthority)
	defer r.close()
	for {
		select {
		case <-r.ctx.Done():
			return
		case raw, ok := <-in:
			if !ok || r.ctx.Err() != nil {
				return
			}
			r.receiveRelay(raw)
		}
	}
}

func (r *hostLAN) close() {
	r.cancel()
	r.interruptPath()
	r.wg.Wait()
}

func (r *hostLAN) interruptPath() {
	r.mu.Lock()
	candidate, conn := r.candidate, r.direct
	r.candidate, r.direct = nil, nil
	r.mu.Unlock()
	if candidate != nil {
		candidate.close()
	}
	closeLANDirect(conn)
}

func (r *hostLAN) revoke() {
	r.retire()
	r.interruptPath()
}

func closeLANDirect(conn *tls.Conn) {
	if conn != nil {
		_ = conn.NetConn().Close()
	}
}

func (r *hostLAN) path() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.phase == lanDirect && r.ctx.Err() == nil && r.authorized() {
		return protocol.PathDirect
	}
	return protocol.PathRelay
}

func (r *hostLAN) isRelay() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.phase == lanRelay && r.ctx.Err() == nil
}

func (r *hostLAN) hasLANExposure() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.phase != lanRelay || r.opening || r.candidate != nil
}

// authorized is used under mu. A buffered request cannot renew the lease
// after it expired or survive cancellation of its Pairlink owner.
func (r *hostLAN) authorized() bool {
	now := time.Now()
	// Monotonic time prevents extending a lease by setting the clock back.
	// Wall time also makes a lease expire when the system resumes from sleep.
	return now.Before(r.deadline) && now.Round(0).Before(r.deadline.Round(0))
}

func (r *hostLAN) watchAuthority() {
	timer := time.NewTimer(lanAuthorization)
	timer.Stop()
	defer timer.Stop()
	for {
		r.mu.Lock()
		active, deadline := r.phase != lanRelay, r.deadline
		r.mu.Unlock()
		var wake <-chan time.Time
		if active {
			// Re-evaluate under the route lock even if an older timer woke
			// just as a fresh probe renewed the current authorization.
			if r.expireAuthority() {
				return
			}
			timer.Reset(time.Until(deadline))
			wake = timer.C
		}
		select {
		case <-r.ctx.Done():
			return
		case <-wake:
		case <-r.changes:
		}
		timer.Stop()
	}
}

func (r *hostLAN) expireAuthority() bool {
	r.mu.Lock()
	expired := r.phase != lanRelay && !r.authorized()
	if expired {
		r.report(r.attempt, "direct", "authority_expired")
	}
	r.mu.Unlock()
	if expired {
		r.revoke()
	}
	return expired
}

func (r *hostLAN) authorityChanged() {
	select {
	case r.changes <- struct{}{}:
	default:
	}
}

func (r *hostLAN) receiveRelay(raw []byte) {
	var req lanEnvelope
	if json.Unmarshal(raw, &req) == nil && strings.TrimSpace(req.Op) == lanControlOp {
		if len(raw) <= lanMaxControlBytes && req.validRequest() {
			r.handleControl(req)
		}
		return
	}
	r.mu.Lock()
	var candidate *lanCandidate
	if r.phase == lanConnecting && r.authorized() && r.ctx.Err() == nil {
		// A first relay RPC may win while the phone still has no accepted
		// TLS socket. Invalidate its one-use offer in the same admission.
		candidate, r.candidate = r.candidate, nil
		r.phase = lanRelay
		r.epoch++
	}
	work := lanRequest{payload: raw, phase: lanRelay, epoch: r.epoch}
	relay := r.phase == lanRelay
	if relay {
		r.negotiated = true
	}
	r.mu.Unlock()
	if candidate != nil {
		r.report(candidate.attempt, "connect", candidate.failure())
		candidate.close()
		r.authorityChanged()
	}
	if relay {
		r.enqueue(work)
	}
}

func (r *hostLAN) handleControl(req lanEnvelope) {
	nonce := req.LAN.Nonce
	if nonce == "" || len(nonce) > 128 {
		return
	}
	switch req.LAN.Type {
	case "hello", "retry":
		r.offer(req.ID, nonce, req.LAN.Type == "retry")
	case "probe":
		r.mu.Lock()
		fresh := r.phase != lanRelay && r.authorized() && r.lastNonce != nonce && r.ctx.Err() == nil
		if fresh {
			r.lastNonce = nonce
			r.deadline = time.Now().Add(lanAuthorization)
		}
		r.mu.Unlock()
		if fresh {
			r.authorityChanged()
			r.replyRelay(req.ID, lanControl{Type: "proof", Nonce: nonce})
		}
	case "fallback":
		r.fallback(req.ID, nonce)
	case "receipt":
		r.mu.Lock()
		allowed := r.phase == lanRelay && r.wasDirect
		receipt := r.receipts.find(nonce)
		r.mu.Unlock()
		if !allowed {
			return
		}
		control := lanControl{Type: "receipt_result", Nonce: nonce, Receipt: receipt}
		if len(receipt) == 0 {
			control.Type = "receipt_missing"
		}
		r.replyRelay(req.ID, control)
	}
}

func (r *hostLAN) replyRelay(id string, control lanControl) {
	r.relayWrite.Lock()
	defer r.relayWrite.Unlock()
	if r.ctx.Err() == nil {
		_ = r.relay(encodeLANControl(id, control))
	}
}

func (r *hostLAN) offer(id, nonce string, retry bool) {
	r.mu.Lock()
	available := r.phase == lanRelay && r.candidate == nil && (retry || !r.negotiated) && r.ctx.Err() == nil
	r.negotiated = true
	r.opening = available
	r.mu.Unlock()
	if !available {
		r.report(nonce, "connect", "offer_busy")
		r.replyRelay(id, lanControl{Type: "unavailable", Nonce: nonce})
		return
	}
	candidate, err := openLANCandidate(r.ctx)
	r.mu.Lock()
	r.opening = false
	if err != nil {
		r.report(nonce, "connect", "listener_failed")
		r.mu.Unlock()
		r.replyRelay(id, lanControl{Type: "unavailable", Nonce: nonce})
		return
	}
	if !retry {
		r.phase = lanConnecting
		r.epoch++
	}
	r.lastNonce = nonce
	r.deadline = time.Now().Add(lanAuthorization)
	r.attempt, candidate.attempt = nonce, nonce
	r.candidate = candidate
	r.mu.Unlock()
	r.authorityChanged()
	for _, listener := range candidate.listeners {
		r.wg.Go(func() {
			candidate.accept(listener, func(conn *tls.Conn, req lanEnvelope) bool {
				return r.attach(candidate, conn, req)
			})
		})
	}
	r.wg.Go(func() {
		<-candidate.ctx.Done()
		candidate.close()
		r.mu.Lock()
		if r.candidate == candidate {
			r.report(nonce, "connect", candidate.failure())
			r.candidate = nil
			if r.phase == lanConnecting {
				r.phase = lanRelay
				r.epoch++
			}
		}
		r.mu.Unlock()
		r.authorityChanged()
	})
	control := candidate.offer
	control.Nonce = nonce
	r.replyRelay(id, control)
}

func (r *hostLAN) attach(candidate *lanCandidate, conn *tls.Conn, req lanEnvelope) bool {
	r.relayWrite.Lock()
	r.directWrite.Lock()
	r.mu.Lock()
	admitted := (r.phase == lanConnecting || r.phase == lanRelay) && r.candidate == candidate && r.ctx.Err() == nil &&
		candidate.ctx.Err() == nil && r.authorized() &&
		subtle.ConstantTimeCompare([]byte(candidate.offer.Token), []byte(req.LAN.Token)) == 1
	if !admitted {
		r.mu.Unlock()
		r.directWrite.Unlock()
		r.relayWrite.Unlock()
		return false
	}
	r.candidate = nil
	r.direct = conn
	r.phase = lanDirect
	r.wasDirect = true
	r.epoch++
	epoch := r.epoch
	r.mu.Unlock()
	r.relayWrite.Unlock()
	r.authorityChanged()
	candidate.close()
	err := r.writeDirect(conn, encodeLANControl(req.ID, lanControl{Type: "ready", Nonce: req.LAN.Nonce}))
	r.directWrite.Unlock()
	if err == nil {
		r.readDirect(conn, epoch)
		r.directLost(conn, "read_failed")
	} else {
		r.directLost(conn, "ready_failed")
	}
	return true
}

func (r *hostLAN) readDirect(conn *tls.Conn, epoch uint64) {
	for r.ctx.Err() == nil {
		raw, err := readLANFrame(conn)
		if err != nil {
			return
		}
		var req lanEnvelope
		if json.Unmarshal(raw, &req) == nil && strings.TrimSpace(req.Op) == lanControlOp {
			if len(raw) <= lanMaxControlBytes && req.validRequest() && req.LAN.Type == "pulse" && req.LAN.Nonce != "" && len(req.LAN.Nonce) <= 128 {
				if err := r.sendDirect(conn, encodeLANControl(req.ID, lanControl{Type: "pulsed", Nonce: req.LAN.Nonce})); err != nil {
					return
				}
			}
			continue
		}
		if !r.enqueue(lanRequest{payload: raw, phase: lanDirect, epoch: epoch}) {
			return
		}
	}
}

func (r *hostLAN) enqueue(req lanRequest) bool {
	select {
	case <-r.ctx.Done():
		return false
	case r.requests <- req:
		return true
	default:
		// A saturated direct stream must visibly reconnect, so durable
		// events and read-only requests can recover through their owners.
		if req.phase == lanRelay {
			r.retire()
		}
		return false
	}
}

func (r *hostLAN) dispatch(pump *LinkPump) {
	for {
		select {
		case <-r.ctx.Done():
			return
		case req := <-r.requests:
			var identity struct {
				ID string `json:"id"`
				Op string `json:"op"`
			}
			_ = json.Unmarshal(req.payload, &identity)
			r.mu.Lock()
			admitted := r.ctx.Err() == nil && req.epoch == r.epoch && req.phase == r.phase &&
				(req.phase == lanRelay || r.authorized())
			if admitted && identity.ID != "" && lanReceiptOp(identity.Op) {
				admitted = !r.receipts.has(identity.ID)
				if admitted && req.phase == lanDirect {
					r.receipts.expect(identity.ID)
				}
			}
			r.mu.Unlock()
			if admitted {
				switch strings.TrimSpace(identity.Op) {
				case OpHostUpdateCheck, OpHostUpdateStart, OpHostUpdateStatus:
					if req.phase == lanDirect {
						pump.reply(fail(identity.ID, protocol.PathDirect, pump.sessionID, "link_required", "host updates require the authenticated relay"))
						continue
					}
				}
				pump.Dispatch(req.payload)
			}
		}
	}
}

func (r *hostLAN) directLost(conn *tls.Conn, reason string) {
	r.mu.Lock()
	if r.direct == conn {
		if r.ctx.Err() == nil {
			r.report(r.attempt, "direct", reason)
		}
		r.direct = nil
		r.phase = lanAwaitingFallback
		r.epoch++
	}
	r.mu.Unlock()
	closeLANDirect(conn)
}

func (r *hostLAN) fallback(id, nonce string) {
	r.relayWrite.Lock()
	defer r.relayWrite.Unlock()
	r.mu.Lock()
	if r.ctx.Err() != nil || (r.phase != lanRelay && !r.authorized()) {
		r.mu.Unlock()
		return
	}
	candidate, conn := r.candidate, r.direct
	r.candidate, r.direct = nil, nil
	if r.phase != lanRelay {
		r.phase = lanRelay
		r.epoch++
	}
	r.mu.Unlock()
	if candidate != nil {
		r.report(candidate.attempt, "attach", "cancelled_before_attach")
		candidate.close()
	}
	closeLANDirect(conn)
	r.authorityChanged()
	_ = r.relay(encodeLANControl(id, lanControl{Type: "fallback_ready", Nonce: nonce}))
}

func (r *hostLAN) send(raw []byte) error {
	r.relayWrite.Lock()
	r.mu.Lock()
	if r.wasDirect {
		r.receipts.record(raw)
	}
	phase, conn := r.phase, r.direct
	r.mu.Unlock()
	if phase == lanRelay && r.ctx.Err() == nil {
		defer r.relayWrite.Unlock()
		return r.relay(raw)
	}
	r.relayWrite.Unlock()
	if phase == lanDirect {
		return r.sendDirect(conn, raw)
	}
	return errors.New("no current Pairlink data path")
}

func (r *hostLAN) sendDirect(conn *tls.Conn, raw []byte) error {
	r.directWrite.Lock()
	defer r.directWrite.Unlock()
	r.mu.Lock()
	current := r.ctx.Err() == nil && r.phase == lanDirect && r.direct == conn && r.authorized()
	r.mu.Unlock()
	if !current {
		return errors.New("local Pairlink data path is no longer active")
	}
	if err := r.writeDirect(conn, raw); err != nil {
		r.directLost(conn, "write_failed")
		return err
	}
	return nil
}

func (r *hostLAN) writeDirect(conn *tls.Conn, raw []byte) error {
	if err := conn.SetWriteDeadline(time.Now().Add(lanWriteTimeout)); err != nil {
		return err
	}
	return writeLANFrame(conn, raw)
}
