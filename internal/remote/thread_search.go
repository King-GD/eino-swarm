package remote

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/LubyRuffy/eino-swarm/internal/search"
)

const (
	threadSearchTimeout      = 5 * time.Second
	threadSearchMaxQuery     = 512
	threadSearchMaxTitle     = 160
	threadSearchMaxSnippet   = 320
	threadSearchMaxRequestID = 128
)

// ThreadSearchHit is a display projection of a ranked result on the PC.
type ThreadSearchHit struct {
	ThreadID string `json:"thread_id"`
	Title    string `json:"title"`
	Snippet  string `json:"snippet"`
	Source   string `json:"source"`
}

type threadSearchWork struct {
	mu       sync.Mutex
	wg       sync.WaitGroup
	closed   bool
	running  bool
	activeID string
	cancel   context.CancelFunc
	pending  *Request
}

func (p *LinkPump) startThreadSearch(req Request) {
	path := p.currentPath()
	req.Query = strings.TrimSpace(req.Query)
	switch {
	case req.V != 0 && req.V != ProtocolV:
		p.reply(fail(req.ID, path, p.sessionID, "bad_version", "unsupported protocol version"))
		return
	case req.ID == "" || len(req.ID) > threadSearchMaxRequestID:
		p.reply(fail("", path, p.sessionID, "bad_request", "request id required"))
		return
	case utf8.RuneCountInString(req.Query) > threadSearchMaxQuery:
		p.reply(fail(req.ID, path, p.sessionID, "bad_request", "search query is too long"))
		return
	case p.search == nil:
		p.reply(fail(req.ID, path, p.sessionID, "search_unavailable", "desktop conversation search is unavailable"))
		return
	}

	work := &p.searchWork
	work.mu.Lock()
	displaced := work.pending
	if work.closed || req.ID == work.activeID || (displaced != nil && req.ID == displaced.ID) {
		work.mu.Unlock()
		return
	}
	work.pending = &req
	if work.cancel != nil {
		work.cancel()
	}
	if !work.running {
		work.running = true
		work.wg.Go(p.runThreadSearch)
	}
	work.mu.Unlock()
	if displaced != nil {
		p.reply(cancelledThreadSearch(displaced.ID, path, p.sessionID))
	}
}

// One worker per link keeps model and index latency off the receive loop. It
// owns at most one active search and one replacement, even if cancellation is slow.
func (p *LinkPump) runThreadSearch() {
	parent := p.linkContext
	if parent == nil {
		parent = context.Background()
	}
	work := &p.searchWork
	for {
		work.mu.Lock()
		req := work.pending
		if req == nil {
			work.running, work.activeID, work.cancel = false, "", nil
			work.mu.Unlock()
			return
		}
		ctx, cancel := context.WithTimeout(parent, threadSearchTimeout)
		work.pending, work.activeID, work.cancel = nil, req.ID, cancel
		work.mu.Unlock()

		response := threadSearchResponse(ctx, p.search, *req, "", p.sessionID)
		cancel()
		// A direct write may fail during LAN fallback. Once ranking finishes,
		// a relay replay of the same request can queue another read.
		work.mu.Lock()
		work.activeID, work.cancel = "", nil
		work.mu.Unlock()
		if parent.Err() == nil {
			response.Path = p.currentPath()
			p.reply(response)
		}
	}
}

func (p *LinkPump) stopThreadSearch() {
	work := &p.searchWork
	work.mu.Lock()
	work.closed, work.pending = true, nil
	if work.cancel != nil {
		work.cancel()
	}
	work.mu.Unlock()
	work.wg.Wait()
}

func cancelledThreadSearch(id, path, sessionID string) Response {
	return fail(id, path, sessionID, "search_cancelled", "desktop conversation search was superseded")
}

func threadSearchResponse(ctx context.Context, index *search.Service, req Request, path, sessionID string) Response {
	result, err := index.Search(ctx, req.Query, search.DefaultLimit)
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		return cancelledThreadSearch(req.ID, path, sessionID)
	case err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded):
		return fail(req.ID, path, sessionID, "search_timeout", "desktop conversation search timed out")
	case err != nil:
		return fail(req.ID, path, sessionID, "search_failed", "could not search desktop conversations")
	}
	hits := make([]ThreadSearchHit, 0, len(result.Hits))
	for _, hit := range result.Hits {
		hits = append(hits, ThreadSearchHit{
			ThreadID: hit.ThreadID,
			Title:    truncate(hit.Title, threadSearchMaxTitle),
			Snippet:  truncate(hit.Snippet, threadSearchMaxSnippet),
			Source:   hit.Source,
		})
	}
	resp := okBase(req.ID, path, sessionID)
	resp.SearchHits = &hits
	raw, _ := json.Marshal(resp)
	if len(raw) > plaintextBudget() {
		return fail(req.ID, path, sessionID, "too_large", "search results do not fit one frame")
	}
	return resp
}
