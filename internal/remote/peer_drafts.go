package remote

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

const (
	OpPeerDrafts  = "peer_drafts"
	OpPeerApprove = "peer_approve"
)

type PeerDraftPage struct {
	Drafts  []store.PeerDraft `json:"peer_drafts"`
	Next    string            `json:"peer_drafts_next,omitempty"`
	Receipt json.RawMessage   `json:"peer_receipt,omitempty"`
}

type PeerDraftHandler func(context.Context, Request) (PeerDraftPage, error)

// SetPeerDraftHandler adds the collaboration approval control to paired
// phones. The phone is already authorized to act on this host's conversations.
func (h *Host) SetPeerDraftHandler(handler PeerDraftHandler) {
	h.mu.Lock()
	h.peerDrafts = handler
	h.mu.Unlock()
}

func (p *LinkPump) startPeerDraftRequest(req Request) {
	if err := p.peerDraftAdmission(req); err != nil {
		p.reply(fail(req.ID, p.path, p.sessionID, err.code, err.text))
		return
	}
	select {
	case p.peerSlots <- struct{}{}:
	default:
		p.reply(fail(req.ID, p.path, p.sessionID, "busy", "A collaboration request is already in progress"))
		return
	}
	p.peerWG.Add(1)
	go func() {
		defer p.peerWG.Done()
		defer func() { <-p.peerSlots }()
		ctx, cancel := context.WithTimeout(p.peerContext, 35*time.Second)
		defer cancel()
		page, err := p.peerDrafts(ctx, req)
		if err != nil {
			var safe interface{ PeerCode() string }
			if errors.As(err, &safe) {
				p.reply(fail(req.ID, p.path, p.sessionID, safe.PeerCode(), err.Error()))
			} else {
				p.reply(mapErr(req.ID, p.path, p.sessionID, err))
			}
			return
		}
		resp := okBase(req.ID, p.path, p.sessionID)
		resp.PeerDrafts, resp.PeerDraftsNext, resp.PeerReceipt = page.Drafts, page.Next, page.Receipt
		if req.Op == OpPeerApprove {
			resp.PeerDraftID = req.PeerDraftID
		}
		p.reply(resp)
	}()
}

type peerAdmissionError struct {
	code, text string
}

func (p *LinkPump) peerDraftAdmission(req Request) *peerAdmissionError {
	switch {
	case req.V != 0 && req.V != ProtocolV:
		return &peerAdmissionError{"bad_version", "Unsupported protocol version"}
	case p.peerDrafts == nil || p.peerContext == nil || p.eng == nil || !p.eng.Config().DesktopPeersAllowed():
		return &peerAdmissionError{"unsupported", "Desktop collaboration is unavailable"}
	case req.ThreadID == "":
		return &peerAdmissionError{"bad_request", "Select a conversation"}
	case req.Op == OpPeerApprove && (!req.PeerConfirmed || req.PeerDraftID == ""):
		return &peerAdmissionError{"confirmation_required", "Confirm the desktop task before sending"}
	}
	if req.Op == OpPeerApprove {
		state, _ := p.eng.StartupStatus()
		if state == "restoring" {
			return &peerAdmissionError{"restoring", "The desktop is restoring"}
		}
	}
	return nil
}
