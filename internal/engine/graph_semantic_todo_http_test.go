package engine

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestGraphSemanticTodoReviewRequiresTheSameActionAndKeepsSiblingSlots(t *testing.T) {
	const unrelated = "The garden lighting timer was installed."
	const pending = "Plan a north courtyard survey. Hang the lobby map later."
	const completed = "The lobby map was hung beside the entrance."
	const canceled = "The north courtyard survey was canceled."
	var receipt, settled, cancellation, requested int64
	var survey graph.TodoResult
	var reviews atomic.Int32
	type actionTarget struct {
		Title, Status, Result string
	}
	type reviewEntry struct {
		ID            int
		Operation     string
		Action        *actionTarget
		CurrentAction *actionTarget        `json:"current_action"`
		ActionOrigin  []graphReviewExcerpt `json:"action_origin"`
		Evidence      []graphReviewExcerpt
		Assertion     *graphReviewClaim
	}
	e, drafts := newGraphReplayHTTPReviewEngine(t, func(w http.ResponseWriter, _ int, req scheduleCompletionRequest) {
		var sources []graphSemanticSource
		if json.Unmarshal([]byte(req.Messages[1].Content), &sources) != nil || len(sources) != 2 {
			t.Error("expected both original rounds in the model input")
			http.Error(w, "invalid draft input", http.StatusBadRequest)
			return
		}
		graphSemanticFixtureReply(w, req, []graphSemanticProposal{
			{Source: sources[0].Seq, Todos: []graphSemanticTodo{
				{TodoInput: graph.TodoInput{ID: survey.ID, Version: survey.Version, Status: graph.TodoDone,
					Result: "Survey completed", Citations: semanticQuote(receipt, unrelated)}},
				{TodoInput: graph.TodoInput{Title: "Hang the lobby map", Citations: semanticQuote(requested, "Hang the lobby map later.")}},
			}},
			{Source: sources[1].Seq, Todos: []graphSemanticTodo{
				{Target: &graphSemanticTarget{Source: sources[0].Seq, Index: 0}, TodoInput: graph.TodoInput{Status: graph.TodoSuperseded,
					Result: "Survey canceled", Citations: semanticQuote(cancellation, canceled)}},
				{Target: &graphSemanticTarget{Source: sources[0].Seq, Index: 1}, TodoInput: graph.TodoInput{Status: graph.TodoDone,
					Result: "Map hung beside the entrance", Citations: semanticQuote(settled, completed)}},
			}, Facts: []graphSemanticFact{
				{From: semanticName("lobby_map"), To: semanticName("entrance"), Rel: "beside", Citations: semanticQuote(settled, completed)},
			}},
		})
	}, func(w http.ResponseWriter, req scheduleCompletionRequest) {
		var candidates []reviewEntry
		if reviews.Add(1) != 1 || json.Unmarshal([]byte(req.Messages[1].Content), &candidates) != nil ||
			len(candidates) != 4 || !strings.Contains(req.Messages[0].Content, "same action") {
			t.Error("one review request must include the relation and all three terminal actions")
			http.Error(w, "invalid review input", http.StatusBadRequest)
			return
		}
		var decisions []graphReviewDecision
		for _, item := range candidates {
			v := "supported"
			if item.Action != nil {
				if item.Operation != "settle_action" || len(item.Evidence) != 1 {
					t.Error("terminal action did not receive its own exact current proof")
				} else if item.Action.Title == "North courtyard survey" && item.Action.Status == graph.TodoDone {
					if item.Evidence[0].Quote != unrelated || item.Evidence[0].Kind != "tool_result" {
						t.Error("unrelated completion was not reviewed using its actual receipt")
					}
					v = "unsupported"
				} else if item.Action.Title == "Hang the lobby map" {
					if item.Action.Result != "Map hung beside the entrance" || item.CurrentAction == nil ||
						item.CurrentAction.Status != graph.TodoOpen || item.Evidence[0].Quote != completed ||
						len(item.ActionOrigin) != 1 || item.ActionOrigin[0].Quote != "Hang the lobby map later." {
						t.Error("selected earlier slot or completion proof is incorrect")
					}
				} else if item.Action.Status != graph.TodoSuperseded || item.Evidence[0].Quote != canceled {
					t.Error("unknown terminal action")
				}
			} else if item.Assertion == nil {
				t.Error("pending actions must not appear in the terminal reviewer")
			}
			decisions = append(decisions, graphReviewDecision{ID: item.ID, Verdict: v})
		}
		graphReviewFixtureReply(w, req, decisions)
	})
	thread, err := e.CreateThread("Track facilities work", "", "")
	if err != nil {
		t.Fatal(err)
	}
	first := saveGraphReplaySource(t, e, thread.ID, pending, store.TurnDone)
	requested = replayFixtureEvent(t, e, first, store.Event{Kind: KindUser, Text: pending}).Seq
	seeded, _, err := e.store.ApplyGraph(t.Context(), store.GraphCaller{ThreadID: thread.ID, TurnID: first.ID}, graph.Batch{
		Todos: []graph.TodoInput{{Title: "North courtyard survey"}},
	})
	if err != nil || len(seeded.Todos) != 1 {
		t.Fatalf("seed tracked survey: %v", err)
	}
	survey = seeded.Todos[0]
	receipt = replayFixtureReceipt(t, e, first, `read({"file_path":"/site/lighting-log.txt"})`, unrelated).Seq
	replayFixtureEvent(t, e, first, store.Event{Kind: "done", Text: pending})
	second := saveGraphReplaySource(t, e, thread.ID, canceled, store.TurnDone)
	settled = replayFixtureReceipt(t, e, second, `read({"file_path":"/site/map-log.txt"})`, completed).Seq
	cancellation = replayFixtureEvent(t, e, second, store.Event{Kind: KindUser, Text: canceled}).Seq
	replayFixtureEvent(t, e, second, store.Event{Kind: "done", Text: canceled})

	job, err := e.EnrichGraph(thread.ID)
	if err != nil {
		t.Fatal(err)
	}
	finished := waitForTurn(t, e, job.ID)
	waitSettled(t, e, thread.ID)
	view, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{All: true, Limit: -1})
	if err != nil || finished.Status != store.TurnDone || len(drafts.snapshot()) != 1 || reviews.Load() != 1 ||
		len(view.Todos) != 2 || len(view.Links) != 1 {
		t.Fatalf("unsupported action was written, a sibling was lost, or review did not run once: status=%v todos=%d links=%d err=%v", finished.Status, len(view.Todos), len(view.Links), err)
	}
	if view.Todos[0].ID != survey.ID || view.Todos[0].Version != survey.Version || view.Todos[0].Status != graph.TodoOpen {
		t.Fatalf("rejected survey candidate changed the tracked action: %+v", view.Todos[0])
	}
	todo := view.Todos[1]
	if todo.Title != "Hang the lobby map" || todo.Version != 2 || todo.Status != graph.TodoDone ||
		len(todo.OriginEvidence) != 1 || todo.OriginEvidence[0].Seq != requested || len(todo.Evidence) != 1 || todo.Evidence[0].Seq != settled || todo.Evidence[0].Span == nil {
		t.Fatalf("settlement did not bind to the right earlier slot and evidence: %+v", todo)
	}
	events, err := e.store.ListTurnEvents(job.ID)
	if err != nil || !slices.ContainsFunc(events, func(ev store.Event) bool {
		return ev.Kind == KindGraphEnrichmentReview && strings.Contains(ev.Text, `"section":"todos"`) &&
			strings.Contains(ev.Text, `"verdict":"unsupported"`) && !strings.Contains(ev.Text, unrelated)
	}) {
		t.Fatalf("missing private-safe review receipt: %v", err)
	}
}

func TestGraphSemanticTodoReviewAcceptsCurrentHumanConfirmationAndRejectsOldOnlyProof(t *testing.T) {
	const old = "I fitted the original shelf yesterday."
	const recap = "The workshop tasks are all finished."
	const confirm = "I hung the new workshop door this morning."
	const failed = "I tried to adjust the window, but its hinge broke and the window still won't close."
	var oldRef, humanRef, failureRef int64
	var pending, shelf, window graph.TodoResult
	var reviews atomic.Int32
	e, drafts := newGraphReplayHTTPReviewEngine(t, func(w http.ResponseWriter, _ int, req scheduleCompletionRequest) {
		var sources []graphSemanticSource
		if json.Unmarshal([]byte(req.Messages[1].Content), &sources) != nil || len(sources) != 2 {
			t.Error("expected both original rounds in the model input")
			http.Error(w, "invalid draft input", http.StatusBadRequest)
			return
		}
		graphSemanticFixtureReply(w, req, []graphSemanticProposal{
			{Source: sources[0].Seq},
			{Source: sources[1].Seq, Todos: []graphSemanticTodo{
				{TodoInput: graph.TodoInput{ID: shelf.ID, Version: shelf.Version, Status: graph.TodoDone,
					Result: "Replacement fitted", Citations: append(semanticQuote(oldRef, old), semanticQuote(sources[1].Seq, recap)...)}},
				{TodoInput: graph.TodoInput{ID: pending.ID, Version: pending.Version, Status: graph.TodoDone,
					Result: "Door hung this morning", Citations: semanticQuote(humanRef, confirm)}},
				{TodoInput: graph.TodoInput{ID: window.ID, Version: window.Version, Status: graph.TodoFailed,
					Result: "Hinge broke during adjustment", Citations: semanticQuote(failureRef, failed)}},
			}},
		})
	}, func(w http.ResponseWriter, req scheduleCompletionRequest) {
		var candidates []graphReviewCandidate
		if reviews.Add(1) != 1 || json.Unmarshal([]byte(req.Messages[1].Content), &candidates) != nil || len(candidates) != 2 ||
			candidates[0].Action == nil || candidates[0].CurrentAction == nil || candidates[0].Action.Status != graph.TodoDone ||
			len(candidates[0].Evidence) != 1 || candidates[0].Evidence[0].Quote != confirm || candidates[0].Evidence[0].Kind != KindUser ||
			candidates[1].Action == nil || candidates[1].Action.Status != graph.TodoFailed ||
			len(candidates[1].Evidence) != 1 || candidates[1].Evidence[0].Quote != failed ||
			strings.Contains(req.Messages[1].Content, old) || strings.Contains(req.Messages[1].Content, recap) {
			t.Error("review must see current original confirmation or failure, without the old and assistant-only proof")
			http.Error(w, "invalid review input", http.StatusBadRequest)
			return
		}
		acceptGraphReviewFixture(t, w, req)
	})
	thread, err := e.CreateThread("Track workshop updates", "", "")
	if err != nil {
		t.Fatal(err)
	}
	first := saveGraphReplaySource(t, e, thread.ID, "Record the original shelf", store.TurnDone)
	oldRef = replayFixtureEvent(t, e, first, store.Event{Kind: "done", Text: old}).Seq
	seeded, _, err := e.store.ApplyGraph(t.Context(), store.GraphCaller{ThreadID: thread.ID, TurnID: first.ID}, graph.Batch{
		Todos: []graph.TodoInput{{Title: "Hang the workshop door"}, {Title: "Fit the replacement shelf"}, {Title: "Adjust the workshop window"}},
	})
	if err != nil || len(seeded.Todos) != 3 {
		t.Fatalf("seed the tracked workshop actions: %v", err)
	}
	pending, shelf, window = seeded.Todos[0], seeded.Todos[1], seeded.Todos[2]
	second := saveGraphReplaySource(t, e, thread.ID, confirm, store.TurnDone)
	humanRef = replayFixtureEvent(t, e, second, store.Event{Kind: KindUser, Text: confirm}).Seq
	failureRef = replayFixtureEvent(t, e, second, store.Event{Kind: KindSteer, Text: failed}).Seq
	replayFixtureEvent(t, e, second, store.Event{Kind: "done", Text: recap})
	job, err := e.EnrichGraph(thread.ID)
	if err != nil {
		t.Fatal(err)
	}
	finished := waitForTurn(t, e, job.ID)
	waitSettled(t, e, thread.ID)
	view, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{All: true, Limit: -1})
	if err != nil || finished.Status != store.TurnError || len(drafts.snapshot()) != 1 || reviews.Load() != 1 || len(view.Todos) != 3 {
		t.Fatalf("unverified settlement was not isolated from its siblings: status=%v todos=%d err=%v", finished.Status, len(view.Todos), err)
	}
	if !slices.ContainsFunc(view.Todos, func(t store.GraphTodo) bool {
		return t.ID == pending.ID && t.Version == pending.Version+1 && t.Status == graph.TodoDone &&
			len(t.Evidence) == 1 && t.Evidence[0].Seq == humanRef && t.Evidence[0].Span != nil
	}) || !slices.ContainsFunc(view.Todos, func(t store.GraphTodo) bool {
		return t.ID == window.ID && t.Status == graph.TodoFailed && len(t.Evidence) == 1 && t.Evidence[0].Seq == failureRef
	}) {
		t.Fatalf("verified human settlement or exact failure did not survive: %+v", view.Todos)
	}
}
