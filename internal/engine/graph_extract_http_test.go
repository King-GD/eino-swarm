package engine

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/schema"
)

func newGraphReplayHTTPEngine(t *testing.T, reply func(http.ResponseWriter, int, scheduleCompletionRequest)) (*Engine, *scheduleCompletionHTTP) {
	t.Helper()
	return newGraphReplayHTTPReviewEngine(t, reply, func(w http.ResponseWriter, request scheduleCompletionRequest) {
		acceptGraphReviewFixture(t, w, request)
	})
}

func newGraphReplayHTTPReviewEngine(t *testing.T, reply func(http.ResponseWriter, int, scheduleCompletionRequest), review func(http.ResponseWriter, scheduleCompletionRequest)) (*Engine, *scheduleCompletionHTTP) {
	t.Helper()
	requests := &scheduleCompletionHTTP{}
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request scheduleCompletionRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode offline request: %v", err)
			http.Error(w, "invalid fixture request", http.StatusBadRequest)
			return
		}
		if isGraphReviewFixtureRequest(request) {
			review(w, request)
			return
		}
		requests.mu.Lock()
		requests.requests = append(requests.requests, request)
		step := len(requests.requests)
		requests.mu.Unlock()
		if !isGraphSemanticFixtureRequest(request) {
			t.Errorf("replay exposed a non-semantic model request: tools=%s", requestToolNames(request))
		}
		reply(w, step, request)
	}))
	t.Cleanup(endpoint.Close)
	e := newTestEngine(t)
	e.cfg.Swarm.AutoTitle = false
	e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false
	e.cfg.Models.Providers[0].BaseURL = endpoint.URL
	e.cfg.Models.Providers[0].Model = "offline-graph-replay"
	e.pool = provider.New(e.cfg)
	return e, requests
}

func isGraphReviewFixtureRequest(req scheduleCompletionRequest) bool {
	return len(req.Messages) == 2 && len(req.Tools) == 0 && req.ToolChoice == "none" &&
		strings.HasPrefix(req.Messages[0].Content, graphSemanticReviewPrompt)
}

func acceptGraphReviewFixture(t *testing.T, w http.ResponseWriter, req scheduleCompletionRequest) {
	t.Helper()
	var items []graphReviewCandidate
	if !isGraphReviewFixtureRequest(req) || json.Unmarshal([]byte(req.Messages[1].Content), &items) != nil || len(items) == 0 {
		t.Error("expected candidate relations in a tool-free review request")
		http.Error(w, "invalid candidate relations", http.StatusBadRequest)
		return
	}
	decisions := make([]graphReviewDecision, len(items))
	for i, item := range items {
		decisions[i] = graphReviewDecision{ID: item.ID, Verdict: "supported"}
	}
	graphReviewFixtureReply(w, req, decisions)
}

func graphReviewFixtureReply(w http.ResponseWriter, req scheduleCompletionRequest, decisions []graphReviewDecision) {
	body, err := json.Marshal(map[string]any{"reviews": decisions})
	if err != nil {
		http.Error(w, "cannot encode review fixture", http.StatusInternalServerError)
		return
	}
	writeContextFlowReply(w, req.Stream, map[string]any{"content": string(body)}, "stop")
}

func isGraphSemanticFixtureRequest(req scheduleCompletionRequest) bool {
	return len(req.Messages) == 2 && len(req.Tools) == 0 && req.ToolChoice == "none" &&
		strings.HasPrefix(req.Messages[0].Content, graphSemanticPrompt)
}

func graphSemanticFixtureReply(w http.ResponseWriter, req scheduleCompletionRequest, proposals []graphSemanticProposal) {
	// These scripted tests check transport and identity, not model quality.
	// Attach a real offered text span rather than relying on a batch citation.
	var sources []graphSemanticSource
	if len(req.Messages) > 1 {
		_ = json.Unmarshal([]byte(req.Messages[1].Content), &sources)
	}
	for i := range proposals {
		for _, source := range sources {
			if source.Seq != proposals[i].Source || source.Text == "" {
				continue
			}
			for j := range proposals[i].Facts {
				if len(proposals[i].Facts[j].Citations) == 0 {
					proposals[i].Facts[j].Citations = []graph.Citation{{SourceRef: source.Seq, Quote: source.Text}}
				}
			}
		}
	}
	body, err := json.Marshal(map[string]any{"proposals": proposals})
	if err != nil {
		http.Error(w, "could not encode fixture", http.StatusInternalServerError)
		return
	}
	writeContextFlowReply(w, req.Stream, map[string]any{"content": string(body)}, "stop")
}

func companyGraphFixtureProposal(seq int64, from, to string) graphSemanticProposal {
	return graphSemanticProposal{Source: seq, Facts: []graphSemanticFact{{
		From: graphSemanticEntity{Kind: "company", Attrs: map[string]any{"name": from}},
		To:   graphSemanticEntity{Kind: "company", Attrs: map[string]any{"name": to}},
		Rel:  "acquired",
	}}}
}

func saveGraphReplaySource(t *testing.T, e *Engine, threadID, userText, status string, messages ...store.Message) *store.Turn {
	t.Helper()
	turn := &store.Turn{ThreadID: threadID, UserText: userText}
	if err := e.store.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	if err := e.store.AppendMessages(threadID, turn.ID, messages); err != nil {
		t.Fatal(err)
	}
	if status != store.TurnRunning {
		if err := e.store.FinishTurn(turn.ID, status, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	return turn
}

func TestExtractGraphWhileWaitingForHumanLeavesTheQuestionAndGraphIntact(t *testing.T) {
	const callID = "human-question"
	const questionID = "decision"
	args := restartReplayAskArguments(t, questionID)
	e, _ := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, request scheduleCompletionRequest) {
		if step == 1 {
			graphToolCall(w, request, callID, ToolAskUser, args)
			return
		}
		if receipt := scriptedToolReceipt(request, callID); !strings.Contains(receipt, `"one"`) || strings.Contains(receipt, GraphExtractText()) {
			t.Errorf("ask received a reply other than the actual human choice: %s", receipt)
		}
		writeContextFlowReply(w, request.Stream, map[string]any{"content": "Received your choice."}, "stop")
	})
	e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false
	thread, err := e.CreateThread("Replay admission fixture", "", "")
	if err != nil {
		t.Fatal(err)
	}
	source := saveGraphReplaySource(t, e, thread.ID, "Inspect the report", store.TurnDone, store.Message{Role: string(schema.Assistant), Content: "An inspection already finished"})
	if _, _, err := e.store.ApplyGraph(t.Context(), store.GraphCaller{ThreadID: thread.ID, TurnID: source.ID, AgentID: "manager"}, graph.Batch{
		Todos: []graph.TodoInput{{Title: "Retain this review"}},
	}); err != nil {
		t.Fatal(err)
	}
	turn, err := e.StartTurn(thread.ID, "Ask me which way to proceed")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if e.Status(thread.ID).Running {
			_ = e.Interrupt(thread.ID)
			waitSettled(t, e, thread.ID)
		}
	}()
	waitAskArmed(t, e, thread.ID)
	if extracted, err := e.ExtractGraph(thread.ID, true, thread.ID); !errors.Is(err, ErrBusy) || extracted != nil {
		t.Fatalf("extraction must refuse the active question: turn=%+v err=%v", extracted, err)
	}
	if !e.Status(thread.ID).AwaitingAnswer {
		t.Fatal("the original ask was consumed by extraction")
	}
	view, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{All: true, Limit: -1})
	if err != nil || view.Revision != 1 || len(view.Todos) != 1 || view.Todos[0].Title != "Retain this review" {
		t.Fatalf("the refused replay changed the existing graph: %+v err=%v", view, err)
	}
	if err := e.AnswerTurn(thread.ID, callID, AskAnswers{questionID: {Answers: []string{"one"}}}); err != nil {
		t.Fatal(err)
	}
	got := waitForTurn(t, e, turn.ID)
	waitSettled(t, e, thread.ID)
	if got.Status != store.TurnDone {
		t.Fatalf("the answered original turn did not complete: %+v", got)
	}
}

func TestExtractGraphRefusesPlanningBeforeClearingOrCallingTheModel(t *testing.T) {
	e, requests := newGraphReplayHTTPEngine(t, func(w http.ResponseWriter, step int, request scheduleCompletionRequest) {
		if step == 1 {
			graphToolCall(w, request, "unexpected-write", ToolUpdateGraph, `{"todos":[{"title":"Record a historical result"}]}`)
			return
		}
		writeContextFlowReply(w, request.Stream, map[string]any{"content": "Tried to record history."}, "stop")
	})
	thread, err := e.CreateThread("Planning replay fixture", "", "")
	if err != nil {
		t.Fatal(err)
	}
	source := saveGraphReplaySource(t, e, thread.ID, "Inspect the report", store.TurnDone, store.Message{Role: string(schema.Assistant), Content: "The inspection already finished"})
	if _, _, err := e.store.ApplyGraph(t.Context(), store.GraphCaller{ThreadID: thread.ID, TurnID: source.ID, AgentID: "manager"}, graph.Batch{
		Todos: []graph.TodoInput{{Title: "Retain the earlier review"}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := e.SetPlanMode(thread.ID, true); err != nil {
		t.Fatal(err)
	}
	turn, err := e.ExtractGraph(thread.ID, true, thread.ID)
	if turn != nil {
		waitForTurn(t, e, turn.ID)
		waitSettled(t, e, thread.ID)
	}
	if !errors.Is(err, graph.ErrInvalid) || turn != nil || len(requests.snapshot()) != 0 {
		t.Errorf("planning admitted replay: turn=%+v err=%v requests=%d", turn, err, len(requests.snapshot()))
	}
	view, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{All: true, Limit: -1})
	if err != nil || view.Revision != 1 || len(view.Todos) != 1 || view.Todos[0].Title != "Retain the earlier review" {
		t.Fatalf("planning lost the existing graph: %+v err=%v", view, err)
	}
}
