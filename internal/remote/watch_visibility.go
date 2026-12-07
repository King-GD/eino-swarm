package remote

import "time"

// The relay can lose a phone without closing the PC's Link inbox. The phone
// renews a visible watch every 15 seconds while its manager transcript is open.
const phoneWatchViewTTL = 45 * time.Second

type watchViewLease struct {
	release func()
	timer   *time.Timer
	expires time.Time
}

func (p *LinkPump) updateWatchVisibility(req Request) Response {
	if req.WatchID == "" || req.ThreadID == "" || req.Viewing == nil {
		return fail(req.ID, p.currentPath(), p.sessionID, "bad_request", "watch identity and visibility required")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.watchID != req.WatchID || p.watching != req.ThreadID {
		return fail(req.ID, p.currentPath(), p.sessionID, "bad_request", "watch is no longer current")
	}
	if !*req.Viewing {
		p.releaseTranscriptView()
	} else {
		p.renewTranscriptView()
	}
	return okBase(req.ID, p.currentPath(), p.sessionID)
}

func (p *LinkPump) renewTranscriptView() {
	ttl := p.watchViewTTL
	if p.watchView != nil {
		p.watchView.expires = time.Now().Add(ttl)
		return
	}
	view := &watchViewLease{release: p.eng.ObserveTranscript(p.watching), expires: time.Now().Add(ttl)}
	p.watchView = view
	view.timer = time.AfterFunc(ttl, func() { p.expireTranscriptView(view) })
}

func (p *LinkPump) expireTranscriptView(view *watchViewLease) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.watchView != view {
		return
	}
	if remaining := time.Until(view.expires); remaining > 0 {
		view.timer.Reset(remaining)
		return
	}
	p.releaseTranscriptView()
}

// Caller holds mu so a pending timeout cannot release another watch's view.
func (p *LinkPump) releaseTranscriptView() {
	if view := p.watchView; view != nil {
		p.watchView = nil
		view.timer.Stop()
		view.release()
	}
}
