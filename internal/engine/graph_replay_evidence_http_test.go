package engine

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestGraphSemanticReplayUsesSourceOrderWithAuthorizedDecisionModel(t *testing.T) {
	const excerpts = 13
	var decisionCalls, generations atomic.Int32
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/decisions" {
			decisionCalls.Add(1)
			http.Error(w, "unexpected decision request", http.StatusInternalServerError)
			return
		}
		var req scheduleCompletionRequest
		var sources []graphSemanticSource
		if r.URL.Path != "/v1/chat/completions" || json.NewDecoder(r.Body).Decode(&req) != nil ||
			!isGraphSemanticFixtureRequest(req) || json.Unmarshal([]byte(req.Messages[1].Content), &sources) != nil {
			t.Error("expected a tool-free semantic generation")
			http.Error(w, "invalid semantic request", http.StatusBadRequest)
			return
		}
		start := int(generations.Add(1)-1) * graphSemanticGroup
		if start >= excerpts || len(sources) != min(graphSemanticGroup, excerpts-start) {
			t.Errorf("unexpected generation starting at %d with %d sources", start, len(sources))
			http.Error(w, "unexpected batch", http.StatusForbidden)
			return
		}
		proposals := make([]graphSemanticProposal, 0, len(sources))
		for i, source := range sources {
			round := start + i + 1
			if source.Text != fmt.Sprintf("Archived finding for source %d.", round) {
				t.Errorf("generation changed the original source order at round %d", round)
			}
			proposals = append(proposals, companyGraphFixtureProposal(source.Seq, fmt.Sprintf("Buyer %d", round), fmt.Sprintf("Supplier %d", round)))
		}
		graphSemanticFixtureReply(w, req, proposals)
	}))
	t.Cleanup(endpoint.Close)
	e := newGraphReplayAccountEngine(t, endpoint.URL+"/v1")
	if !e.pool.FeatureAvailable(e.pool.AccountSourceID(), "decisions") {
		t.Fatal("fixture must offer an authorized decision model")
	}
	th, err := e.CreateThread("Graph replay in source order", "", "")
	if err != nil {
		t.Fatal(err)
	}
	original := make(map[int64]string, excerpts)
	for i := 1; i <= excerpts; i++ {
		turn := saveGraphReplaySource(t, e, th.ID, "Capture the finding.", store.TurnDone)
		event := replayFixtureEvent(t, e, turn, store.Event{Kind: "done", Text: fmt.Sprintf("Archived finding for source %d.", i)})
		original[event.Seq] = turn.ID
	}
	local, err := e.ExtractGraph(th.ID, false, "")
	if err != nil {
		t.Fatal(err)
	}
	if finished := waitForTurn(t, e, local.ID); finished.Status != store.TurnDone {
		t.Fatalf("local replay failed: %s %q", finished.Status, finished.Error)
	}
	waitSettled(t, e, th.ID)
	localCalls, err := e.store.ListLLMCalls(local.ID)
	if err != nil || len(localCalls) != 0 || decisionCalls.Load()+generations.Load() != 0 {
		t.Fatalf("local replay reached a model: trace calls=%d err=%v", len(localCalls), err)
	}
	job, err := e.EnrichGraph(th.ID)
	if err != nil {
		t.Fatal(err)
	}
	finished := waitForTurn(t, e, job.ID)
	waitSettled(t, e, th.ID)
	calls, err := e.store.ListLLMCalls(job.ID)
	if err != nil || finished.Status != store.TurnDone || decisionCalls.Load() != 0 || generations.Load() != 4 || len(calls) != 4 {
		t.Fatalf("expected four generations in source order: status=%s failure=%q decisions=%d generations=%d trace=%d err=%v",
			finished.Status, finished.Error, decisionCalls.Load(), generations.Load(), len(calls), err)
	}
	view, err := e.ReadThreadGraph(t.Context(), th.ID, store.GraphQuery{All: true, Limit: -1})
	if err != nil || len(view.Links) != excerpts {
		t.Fatalf("expected a grounded link from each excerpt: links=%d err=%v", len(view.Links), err)
	}
	for _, link := range view.Links {
		if len(link.Evidence) != 1 {
			t.Fatalf("expected one original citation: %+v", link)
		}
		ev := link.Evidence[0]
		if sourceID, ok := original[ev.Seq]; !ok || ev.ThreadID != th.ID || ev.TurnID != sourceID || ev.Unavailable {
			t.Fatalf("link did not cite a distinct original answer: %+v", ev)
		}
		delete(original, ev.Seq)
	}
}

func newGraphReplayAccountEngine(t *testing.T, base string) *Engine {
	t.Helper()
	e := newAccountEngine(t, base, "fixture-chat")
	source := accountCatalog(t, base, "fixture-chat", "fixture-decision")
	source.SetModelPolicy(true, map[string]string{"conversation": "fixture-chat", "decisions": "fixture-decision"})
	source.SetCapabilities(&provider.SourceCapabilities{Authorized: true, Available: true, Capabilities: map[string]provider.RoleCapability{
		"conversation": {Available: true, Supported: true, Endpoints: []string{"chat_completions"}},
		"decisions":    {Available: true, Supported: true, Endpoints: []string{"decisions"}},
	}})
	e.pool.SetAccountSource(source)
	return e
}
