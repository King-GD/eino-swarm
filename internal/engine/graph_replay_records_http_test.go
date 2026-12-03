package engine

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestGraphSemanticReplayRetriesMalformedExcerptAfterBatchSplit(t *testing.T) {
	answers := []string{"First saved finding.", "Second saved finding."}
	var reviewCount atomic.Int32
	e, requests := newGraphReplayHTTPReviewEngine(t, func(w http.ResponseWriter, step int, req scheduleCompletionRequest) {
		var sources []graphSemanticSource
		if !isGraphSemanticFixtureRequest(req) || json.Unmarshal([]byte(req.Messages[1].Content), &sources) != nil {
			t.Error("expected semantic generation")
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		if !strings.Contains(req.Messages[0].Content, "verified full path") ||
			!strings.Contains(req.Messages[0].Content, "only when the evidence is about the directory") {
			t.Error("semantic generation did not receive the file and directory graph guidance")
		}
		if step == 1 && len(sources) == 2 && sources[0].Text == answers[0] && sources[1].Text == answers[1] {
			writeContextFlowReply(w, req.Stream, map[string]any{"content": `{"proposals":[`}, "stop")
			return
		}
		if step == 2 && len(sources) == 1 && sources[0].Text == answers[0] {
			graphSemanticFixtureReply(w, req, []graphSemanticProposal{companyGraphFixtureProposal(sources[0].Seq, "Birch Labs", "Elm Labs")})
			return
		}
		if step == 3 && len(sources) == 1 && sources[0].Text == answers[1] {
			// Splitting leaves this excerpt on its own. Give it the same format failure as the batch.
			writeContextFlowReply(w, req.Stream, map[string]any{"content": `{"proposals":[`}, "stop")
			return
		}
		if step == 4 && len(sources) == 1 && sources[0].Text == answers[1] &&
			strings.Contains(req.Messages[0].Content, "previous response could not be parsed") &&
			len(req.Tools) == 0 && req.MaxTokens == graphSemanticTokens {
			graphSemanticFixtureReply(w, req, []graphSemanticProposal{companyGraphFixtureProposal(sources[0].Seq, "Cedar Labs", "Fir Labs")})
			return
		}
		t.Errorf("unexpected generation step %d with %d excerpts", step, len(sources))
		http.Error(w, "unexpected request", http.StatusForbidden)
	}, func(w http.ResponseWriter, req scheduleCompletionRequest) {
		reviewCount.Add(1)
		acceptGraphReviewFixture(t, w, req)
	})
	th, err := e.CreateThread("Malformed graph response", "", "")
	if err != nil {
		t.Fatal(err)
	}
	var seqs []int64
	for _, answer := range answers {
		source := saveGraphReplaySource(t, e, th.ID, "Record the finding.", store.TurnDone)
		seqs = append(seqs, replayFixtureEvent(t, e, source, store.Event{Kind: "done", Text: answer}).Seq)
	}
	job, err := e.EnrichGraph(th.ID)
	if err != nil {
		t.Fatal(err)
	}
	finished := waitForTurn(t, e, job.ID)
	waitSettled(t, e, th.ID)
	view, err := e.ReadThreadGraph(t.Context(), th.ID, store.GraphQuery{All: true, Limit: -1})
	if err != nil || finished.Status != store.TurnDone || view.Revision != 2 || len(view.Links) != 2 || len(requests.snapshot()) != 4 || reviewCount.Load() != 1 {
		t.Fatalf("malformed output did not recover with one review of both halves: status=%s error=%q revision=%d links=%d requests=%d reviews=%d err=%v",
			finished.Status, finished.Error, view.Revision, len(view.Links), len(requests.snapshot()), reviewCount.Load(), err)
	}
	var cited []int64
	for _, link := range view.Links {
		if len(link.Evidence) != 1 || link.Evidence[0].ThreadID != th.ID || link.Evidence[0].Unavailable {
			t.Fatalf("link lacks its original evidence: %+v", link)
		}
		cited = append(cited, link.Evidence[0].Seq)
	}
	slices.Sort(cited)
	if !slices.Equal(cited, seqs) {
		t.Fatalf("committed evidence = %v, want %v", cited, seqs)
	}
	notices := graphSemanticRetryTrace(t, e, job.ID)
	if len(notices) != 2 || notices[0].Action != "split_batch" || notices[0].Reason != "malformed_json" ||
		!slices.Equal(notices[0].SourceSeqs, seqs) || notices[1].Action != "retry_source" ||
		notices[1].Reason != "malformed_json" || !slices.Equal(notices[1].SourceSeqs, seqs[1:]) ||
		notices[1].Tokens != graphSemanticTokens {
		t.Fatalf("expected a split followed by one format retry for the failed source: %+v", notices)
	}
}

func TestGraphSemanticReplayStopCancelsRepairAndKeepsCommittedRecords(t *testing.T) {
	entered, cancelled := make(chan struct{}), make(chan struct{})
	var requests atomic.Int32
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req scheduleCompletionRequest
		var sources []graphSemanticSource
		if json.NewDecoder(r.Body).Decode(&req) != nil {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		if isGraphReviewFixtureRequest(req) {
			acceptGraphReviewFixture(t, w, req)
			return
		}
		if !isGraphSemanticFixtureRequest(req) || json.Unmarshal([]byte(req.Messages[1].Content), &sources) != nil {
			t.Error("expected a tool-free generation request")
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		switch step := requests.Add(1); {
		case step == 1 && len(sources) == 3:
			graphSemanticFixtureReply(w, req, []graphSemanticProposal{
				companyGraphFixtureProposal(sources[0].Seq, "Pine Labs", "Fir Labs"),
				{Source: sources[1].Seq, Todos: []graphSemanticTodo{{TodoInput: graph.TodoInput{
					Title: "Review the delivery", Status: graph.TodoOpen, Before: "missing-action",
					Citations: semanticQuote(sources[1].Seq, sources[1].Text),
				}}}},
				companyGraphFixtureProposal(sources[2].Seq, "Birch Labs", "Oak Labs"),
			})
		case step == 2 && len(sources) == 1 && sources[0].Text == "A review is pending.":
			close(entered)
			select {
			case <-r.Context().Done():
				close(cancelled)
			case <-time.After(4 * time.Second):
				t.Error("the repair request outlived Stop")
			}
		default:
			t.Errorf("unexpected request %d with %d excerpts", step, len(sources))
			http.Error(w, "unexpected replay request", http.StatusForbidden)
		}
	}))
	t.Cleanup(endpoint.Close)
	e := newGraphReplayAccountEngine(t, endpoint.URL+"/v1")
	th, err := e.CreateThread("Stop semantic repair", "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, answer := range []string{"Pine Labs acquired Fir Labs.", "A review is pending.", "A report is pending."} {
		source := saveGraphReplaySource(t, e, th.ID, "Record the result.", store.TurnDone)
		replayFixtureEvent(t, e, source, store.Event{Kind: "done", Text: answer})
	}
	job, err := e.EnrichGraph(th.ID)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(4 * time.Second):
		t.Fatal("the repair request did not reach the provider")
	}
	if err := e.Interrupt(th.ID); err != nil {
		t.Fatal(err)
	}
	finished := waitForTurn(t, e, job.ID)
	waitSettled(t, e, th.ID)
	select {
	case <-cancelled:
	case <-time.After(4 * time.Second):
		t.Fatal("provider did not observe cancellation")
	}
	view, err := e.ReadThreadGraph(t.Context(), th.ID, store.GraphQuery{All: true, Limit: -1})
	if err != nil || finished.Status != store.TurnCancelled || requests.Load() != 2 || view.Revision != 1 || len(view.Links) != 1 {
		t.Fatalf("Stop must keep the completed source and skip subsequent repairs: status=%s requests=%d revision=%d links=%d err=%v",
			finished.Status, requests.Load(), view.Revision, len(view.Links), err)
	}
}

type graphRetryNotice struct {
	Action     string  `json:"action"`
	Reason     string  `json:"reason"`
	SourceSeqs []int64 `json:"source_seqs"`
	Tokens     int     `json:"max_output_tokens"`
}

func graphSemanticRetryTrace(t *testing.T, e *Engine, turnID string) []graphRetryNotice {
	t.Helper()
	events, err := e.store.ListTurnEvents(turnID)
	if err != nil {
		t.Fatal(err)
	}
	var notices []graphRetryNotice
	for _, event := range events {
		if event.Kind != KindGraphEnrichmentRetry {
			continue
		}
		var notice graphRetryNotice
		if err := json.Unmarshal([]byte(event.Text), &notice); err != nil {
			t.Fatalf("invalid graph retry trace: %v", err)
		}
		notices = append(notices, notice)
	}
	return notices
}
