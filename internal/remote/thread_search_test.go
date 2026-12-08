package remote

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/search"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestPairedThreadSearchFindsOldBodyOutsideTheInbox(t *testing.T) {
	e := testEngine(t)
	st := e.Store()
	old := &store.Thread{Title: "Readiness review"}
	archived := &store.Thread{Title: "Archived review", Archived: true}
	for _, thread := range []*store.Thread{old, archived} {
		if err := st.CreateThread(thread); err != nil {
			t.Fatal(err)
		}
		turn := &store.Turn{ThreadID: thread.ID, Status: store.TurnDone}
		if err := st.CreateTurn(turn); err != nil {
			t.Fatal(err)
		}
		if err := st.AppendMessages(thread.ID, turn.ID, []store.Message{
			{Role: "user", Content: strings.Repeat("earlier revision\n", 15_000)},
			{Role: "user", Content: "The readiness record includes acceptance-witness and 验收."},
			{Role: "tool", Content: "private-tool-witness"},
		}); err != nil {
			t.Fatal(err)
		}
	}
	for range config.DefaultRemoteThreadLimit {
		if err := st.CreateThread(&store.Thread{Title: "Recent work"}); err != nil {
			t.Fatal(err)
		}
	}
	relay := newHostLinkRelay(t, e)
	relay.host.SetSearch(search.New(st, e.Providers(), e.Config(), nil))
	phone := relay.phone(t)
	inbox := func(req Request) Response {
		t.Helper()
		phone.send(t, req)
		return phone.receive(t, func(r Response) bool { return r.ID == req.ID })
	}
	listed := inbox(Request{ID: "inbox", Op: OpList})
	if !listed.OK || !listed.More || len(listed.Threads) != config.DefaultRemoteThreadLimit {
		t.Fatalf("fixture must have older history beyond the first page: %+v", listed)
	}
	for _, row := range listed.Threads {
		if row.ID == old.ID {
			t.Fatal("old body hit would already be in the inbox")
		}
	}
	for _, query := range []string{"acceptance-witness", "验收", "Readiness"} {
		result := inbox(Request{ID: "search-" + query, Op: OpSearchThreads, Query: query})
		if !result.OK || result.SearchHits == nil || len(*result.SearchHits) != 1 {
			t.Fatalf("the phone cannot search older desktop history for %q: %+v", query, result)
		}
		hit := (*result.SearchHits)[0]
		if hit.ThreadID != old.ID || hit.Title != old.Title || hit.Source != "fts" ||
			(query != "Readiness" && !strings.Contains(hit.Snippet, query)) {
			t.Fatalf("incorrect hit for %q: %+v", query, hit)
		}
	}
	for _, query := range []string{"", "   ", "private-tool-witness", "Archived review", "unrelated-key"} {
		result := inbox(Request{ID: "nohit-" + query, Op: OpSearchThreads, Query: query})
		if !result.OK || result.SearchHits == nil || len(*result.SearchHits) != 0 {
			t.Fatalf("search exposed unexpected content for %q: %+v", query, result)
		}
	}
	opened := inbox(Request{ID: "open-match", Op: OpOpen, ThreadID: old.ID})
	if !opened.OK || opened.Detail == nil || !strings.Contains(opened.Detail.Title, "Readiness") {
		t.Fatalf("the matching conversation must open by its stable ID: %+v", opened)
	}
}

func TestPairedThreadSearchReturnsHitsOverTheDirectLink(t *testing.T) {
	requireLANInterface(t)
	e := testEngine(t)
	st := e.Store()
	thread := &store.Thread{Title: "Existing direct conversation"}
	if err := st.CreateThread(thread); err != nil {
		t.Fatal(err)
	}
	relay := newHostLinkRelay(t, e)
	relay.host.SetSearch(search.New(st, e.Providers(), e.Config(), nil))
	phone := relay.phone(t)
	conn := attachFixtureLAN(t, fixtureLANOffer(t, phone))
	before := relay.dataFrames(t, phone)
	writeFixtureLAN(t, conn, Request{ID: "direct-search", Op: OpSearchThreads, Query: "conversation"})
	var got Response
	readFixtureLAN(t, conn, &got)
	if !got.OK || got.Path != "direct" || got.SearchHits == nil || len(*got.SearchHits) != 1 || (*got.SearchHits)[0].ThreadID != thread.ID {
		t.Fatalf("missing exact hit on the direct link: %+v", got)
	}
	if relay.dataFrames(t, phone) != before {
		t.Fatal("the successful direct search sent a reply through the relay")
	}
}

func TestThreadSearchKeepsInboxResponsiveAndOnlyRunsTheNewestReplacement(t *testing.T) {
	e := testEngine(t)
	if err := e.Config().Update(func(c *config.Config) error {
		c.Search.EmbeddingModel = "test-embed"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	started, cancelled := make(chan string, 4), make(chan struct{})
	disconnected := make(chan struct{})
	release := make(chan struct{})
	defer func() { close(release) }()
	index := search.New(e.Store(), threadSearchEmbedFunc(func(ctx context.Context, _, _ string, texts []string) ([][]float32, error) {
		started <- texts[0]
		if texts[0] == "first" {
			<-ctx.Done()
			close(cancelled)
			select {
			case <-release:
			case <-t.Context().Done():
			}
			return nil, ctx.Err()
		}
		if texts[0] == "disconnect" {
			<-ctx.Done()
			close(disconnected)
			return nil, ctx.Err()
		}
		return [][]float32{{1}}, nil
	}), e.Config(), nil)
	relay := newHostLinkRelay(t, e)
	relay.host.SetSearch(index)
	phone := relay.phone(t)
	queue := func(id, query string) {
		phone.send(t, Request{ID: id, Op: OpSearchThreads, Query: query})
	}
	expectStarted := func(query string) {
		t.Helper()
		select {
		case got := <-started:
			if got != query {
				t.Fatalf("embedding started %q, want %q", got, query)
			}
		case <-time.After(time.Second):
			t.Fatalf("embedding did not start for %q", query)
		}
	}
	queue("first", "first")
	expectStarted("first")
	queue("first", "first")
	phone.send(t, Request{ID: "still-listing", Op: OpList})
	if got := phone.receive(t, func(r Response) bool { return r.ID == "still-listing" }); !got.OK {
		t.Fatalf("search blocked the inbox: %+v", got)
	}
	select {
	case <-cancelled:
		t.Fatal("replaying the same request ID must not cancel its search")
	default:
	}
	queue("middle", "middle")
	select {
	case <-cancelled:
	case <-time.After(time.Second):
		t.Fatal("replacement did not cancel the active embedding")
	}
	queue("latest", "latest")
	got := phone.receive(t, func(r Response) bool { return r.ID == "middle" })
	if got.Code != "search_cancelled" {
		t.Fatalf("obsolete queued query: %+v", got)
	}
	release <- struct{}{}
	got = phone.receive(t, func(r Response) bool { return r.ID == "first" })
	if got.Code != "search_cancelled" {
		t.Fatalf("obsolete running query: %+v", got)
	}
	expectStarted("latest")
	if got = phone.receive(t, func(r Response) bool { return r.ID == "latest" }); !got.OK || got.SearchHits == nil {
		t.Fatalf("latest query did not complete on the same link: %+v", got)
	}
	select {
	case other := <-started:
		t.Fatalf("obsolete query was sent to the model: %q", other)
	default:
	}
	queue("disconnect", "disconnect")
	expectStarted("disconnect")
	relay.host.Stop()
	select {
	case <-disconnected:
	default:
		t.Fatal("host shutdown returned before joining its active search")
	}
}

type threadSearchEmbedFunc func(context.Context, string, string, []string) ([][]float32, error)

func (f threadSearchEmbedFunc) Embed(ctx context.Context, provider, model string, texts []string) ([][]float32, error) {
	return f(ctx, provider, model, texts)
}

func TestThreadSearchRefusesInvalidEnvelopesWithoutRunningAQuery(t *testing.T) {
	var got Response
	pump := &LinkPump{send: func(raw []byte) error {
		return json.Unmarshal(raw, &got)
	}}
	for _, tc := range []struct {
		name string
		req  Request
		code string
	}{
		{"version", Request{ID: "version", V: ProtocolV + 1}, "bad_version"},
		{"no ID", Request{}, "bad_request"},
		{"long ID", Request{ID: strings.Repeat("a", threadSearchMaxRequestID+1)}, "bad_request"},
		{"long query", Request{ID: "long", Query: strings.Repeat("字", threadSearchMaxQuery+1)}, "bad_request"},
		{"missing service", Request{ID: "unavailable", Query: "body"}, "search_unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.req.Op = OpSearchThreads
			raw, err := json.Marshal(tc.req)
			if err != nil {
				t.Fatal(err)
			}
			pump.Dispatch(raw)
			if got.OK || got.Code != tc.code || got.SearchHits != nil {
				t.Fatalf("invalid request was not refused: %+v", got)
			}
		})
	}
}

func TestThreadSearchRelayRetryCanQueueWhileDirectReplyIsLost(t *testing.T) {
	e := testEngine(t)
	thread := &store.Thread{Title: "Stable search result"}
	if err := e.Store().CreateThread(thread); err != nil {
		t.Fatal(err)
	}
	directWriting, lost := make(chan struct{}), make(chan struct{})
	delivered := make(chan Response, 1)
	p := &LinkPump{search: search.New(e.Store(), e.Providers(), e.Config(), nil)}
	p.pathFn = func() string {
		select {
		case <-lost:
			return "relay"
		default:
			return "direct"
		}
	}
	p.send = func(raw []byte) error {
		var resp Response
		if err := json.Unmarshal(raw, &resp); err != nil {
			return err
		}
		if resp.Path == "direct" {
			close(directWriting)
			<-lost
			return errors.New("direct path lost its reply")
		}
		delivered <- resp
		return nil
	}
	defer p.Close()
	defer func() {
		select {
		case <-lost:
		default:
			close(lost)
		}
	}()
	raw, err := json.Marshal(Request{V: ProtocolV, ID: "same", Op: OpSearchThreads, Query: "stable"})
	if err != nil {
		t.Fatal(err)
	}
	p.Dispatch(raw)
	select {
	case <-directWriting:
	case <-time.After(time.Second):
		t.Fatal("direct search reply was not attempted")
	}
	p.Dispatch(raw)
	close(lost)
	select {
	case got := <-delivered:
		if got.Path != "relay" || got.ID != "same" || got.SearchHits == nil || len(*got.SearchHits) != 1 ||
			(*got.SearchHits)[0].ThreadID != thread.ID {
			t.Fatalf("read retry did not recover the matching result: %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("direct write swallowed the retry")
	}
}

func TestThreadSearchBoundsTheEncryptedReply(t *testing.T) {
	e := testEngine(t)
	st := e.Store()
	for range search.DefaultLimit + 1 {
		title := "needle " + strings.Repeat("\u2028", 400)
		if err := st.CreateThread(&store.Thread{Title: title}); err != nil {
			t.Fatal(err)
		}
	}
	index := search.New(st, e.Providers(), e.Config(), nil)
	resp := threadSearchResponse(t.Context(), index, Request{ID: "limit", Query: "needle"}, "relay", "session")
	if !resp.OK || resp.SearchHits == nil || len(*resp.SearchHits) != search.DefaultLimit {
		t.Fatalf("unbounded or missing hits: %s", resp.Code)
	}
	for _, hit := range *resp.SearchHits {
		if runes := []rune(hit.Title); len(runes) != threadSearchMaxTitle+1 || runes[len(runes)-1] != '…' {
			t.Fatal("title was not clipped at a Unicode character boundary")
		}
	}
	raw, err := json.Marshal(resp)
	if err != nil || len(raw) > plaintextBudget() {
		t.Fatalf("escaped replies must fit in a frame: bytes=%d, err=%v", len(raw), err)
	}

	// Imported identifiers must never be rewritten into a different identity.
	if err := st.CreateThread(&store.Thread{ID: strings.Repeat("a", MaxPushPayload), Title: "huge identity"}); err != nil {
		t.Fatal(err)
	}
	resp = threadSearchResponse(t.Context(), index, Request{ID: "huge", Query: "huge identity"}, "relay", "session")
	if resp.Code != "too_large" {
		t.Fatalf("oversize reply did not report failure: %s", resp.Code)
	}
	expired, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	resp = threadSearchResponse(expired, index, Request{ID: "timed", Query: "needle"}, "relay", "session")
	if resp.Code != "search_timeout" {
		t.Fatalf("timed-out index query became an empty success: %s", resp.Code)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	resp = threadSearchResponse(t.Context(), index, Request{ID: "failed", Query: "needle"}, "relay", "session")
	if resp.Code != "search_failed" {
		t.Fatalf("failed index became an empty success: %s", resp.Code)
	}
}
