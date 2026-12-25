package remote

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

const sideChatIDLimit = 256

// The owning pump identifies the sealed link. A cancel must also name both
// the original request and its conversation.
type sideChatJob struct {
	id, threadID string
	cancel       context.CancelFunc
}

func (p *LinkPump) dispatchSideChat(req Request, frameBytes int) {
	if !validSideChatID(req.ID) {
		p.reply(fail("", p.currentPath(), p.sessionID, "bad_request", "valid request id required"))
		return
	}
	if req.V != 0 && req.V != ProtocolV {
		p.reply(fail(req.ID, p.currentPath(), p.sessionID, "bad_version", "unsupported protocol version"))
		return
	}
	if !validSideChatID(req.ThreadID) {
		p.reply(fail(req.ID, p.currentPath(), p.sessionID, "bad_request", "valid thread_id required"))
		return
	}
	if strings.TrimSpace(req.Op) == OpSideChatCancel {
		if !validSideChatID(req.CallID) || req.ID == req.CallID {
			p.reply(fail(req.ID, p.currentPath(), p.sessionID, "bad_request", "valid side chat call_id required"))
			return
		}
		p.cancelSideChat(req)
		return
	}
	if req.SideChat == nil || frameBytes > sealedPlaintextLimit {
		p.reply(p.sideChatFailure(req, "invalid_side_chat", "Side chat question or history is invalid."))
		return
	}
	if err := requireStartupReady(p.eng, OpSideChat); err != nil {
		p.reply(mapErr(req.ID, p.currentPath(), p.sessionID, err))
		return
	}
	p.startSideChat(req)
}

func validSideChatID(id string) bool {
	return id != "" && len(id) <= sideChatIDLimit && strings.TrimSpace(id) == id
}

func (p *LinkPump) startSideChat(req Request) {
	p.sideChatMu.Lock()
	defer p.sideChatMu.Unlock()
	if p.sideChatClosed {
		return
	}
	if p.sideChat != nil {
		// A duplicate of the pending request cannot replace its stream or
		// resolve the original wait with a new terminal reply.
		if p.sideChat.id != req.ID {
			p.reply(p.sideChatFailure(req, "side_chat_busy", "A side question is already running on this link."))
		}
		return
	}
	parent := p.linkContext
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	p.sideChat = &sideChatJob{id: req.ID, threadID: req.ThreadID, cancel: cancel}
	p.sideChatWG.Add(1)
	go p.runSideChat(ctx, cancel, req)
}

func (p *LinkPump) runSideChat(ctx context.Context, cancel context.CancelFunc, req Request) {
	defer p.sideChatWG.Done()
	defer cancel()
	var answer string
	var err error
	authorityLost := !p.sideChatAllowed()
	if !authorityLost {
		answer, err = p.eng.StreamSideChat(ctx, req.ThreadID, *req.SideChat, func(delta engine.SideChatDelta) {
			p.sideChatMu.Lock()
			defer p.sideChatMu.Unlock()
			if ctx.Err() != nil {
				return
			}
			if !p.sideChatAllowed() {
				authorityLost = true
				cancel()
				return
			}
			resp := okBase(req.ID, p.currentPath(), p.sessionID)
			resp.Op, resp.ThreadID = OpSideChatDelta, req.ThreadID
			resp.SideChatDelta, resp.SideChatReplace = delta.Text, delta.Replace
			// The engine caps each answer at 8 KiB. That cap and bounded
			// identifiers keep even fully escaped replies within one frame.
			if p.writeReply(resp) != nil {
				cancel()
			}
		})
	}
	p.sideChatMu.Lock()
	defer p.sideChatMu.Unlock()
	p.sideChat = nil
	if p.sideChatClosed || (p.linkContext != nil && p.linkContext.Err() != nil) {
		return
	}
	if authorityLost || !p.sideChatAllowed() {
		err = provider.ErrAccountLoginRequired
	} else if ctx.Err() != nil {
		err = context.Cause(ctx)
	}
	p.reply(p.sideChatResult(req, answer, err))
}

func (p *LinkPump) sideChatAllowed() bool {
	if p.allow == nil {
		return true
	}
	work, _ := p.allow()
	return work
}

func (p *LinkPump) sideChatResult(req Request, answer string, err error) Response {
	switch {
	case err == nil:
		resp := okBase(req.ID, p.currentPath(), p.sessionID)
		resp.Op, resp.ThreadID, resp.SideChatAnswer = OpSideChat, req.ThreadID, answer
		return resp
	case errors.Is(err, engine.ErrInvalidSideChat):
		return p.sideChatFailure(req, "invalid_side_chat", "Side chat question or history is invalid.")
	case errors.Is(err, engine.ErrSideChatBusy):
		return p.sideChatFailure(req, "side_chat_busy", "Too many side questions are running.")
	case errors.Is(err, store.ErrNotFound):
		return p.sideChatFailure(req, "not_found", "Task not found.")
	case errors.Is(err, provider.ErrAccountLoginRequired):
		return p.sideChatFailure(req, "login_required", "Sign in before using this install.")
	case errors.Is(err, provider.ErrModelPolicy):
		return p.sideChatFailure(req, "custom_models_disabled", "This side chat model cannot be selected.")
	case errors.Is(err, context.DeadlineExceeded):
		return p.sideChatFailure(req, "side_chat_timeout", "The side question timed out.")
	case errors.Is(err, context.Canceled):
		return p.sideChatFailure(req, "side_chat_cancelled", "The side question was cancelled.")
	default:
		return p.sideChatFailure(req, "side_chat_unavailable", "Side chat could not get an answer.")
	}
}

func (p *LinkPump) sideChatFailure(req Request, code, message string) Response {
	resp := fail(req.ID, p.currentPath(), p.sessionID, code, message)
	resp.Op, resp.ThreadID = OpSideChat, req.ThreadID
	return resp
}

func (p *LinkPump) cancelSideChat(req Request) {
	p.sideChatMu.Lock()
	defer p.sideChatMu.Unlock()
	if p.sideChatClosed {
		return
	}
	if job := p.sideChat; job != nil && req.CallID == job.id && req.ThreadID == job.threadID {
		job.cancel()
	}
	p.reply(okBase(req.ID, p.currentPath(), p.sessionID))
}

func (p *LinkPump) stopSideChat() {
	p.sideChatMu.Lock()
	p.sideChatClosed = true
	if p.sideChat != nil {
		p.sideChat.cancel()
	}
	p.sideChatMu.Unlock()
	p.sideChatWG.Wait()
}

func handleSideChatHistory(eng *engine.Engine, req Request, path, sessionID string) Response {
	if !validSideChatID(req.ThreadID) {
		return fail(req.ID, path, sessionID, "bad_request", "valid thread_id required")
	}
	exchanges, err := eng.Store().SideChatHistory(req.ThreadID)
	if err != nil {
		return mapErr(req.ID, path, sessionID, err)
	}
	resp := okBase(req.ID, path, sessionID)
	resp.Op, resp.ThreadID, resp.SideChatExchanges = OpSideChatHistory, req.ThreadID, exchanges
	return boundSideChatHistory(resp)
}

func boundSideChatHistory(resp Response) Response {
	for {
		raw, err := json.Marshal(resp)
		if err == nil && len(raw) <= maxCatalogFrame {
			return resp
		}
		if len(resp.SideChatExchanges) == 0 {
			return fail(resp.ID, resp.Path, resp.SessionID, "too_large", "side chat history does not fit one frame")
		}
		resp.SideChatExchanges = resp.SideChatExchanges[1:]
	}
}
