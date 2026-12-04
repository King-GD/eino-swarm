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

func TestGraphSemanticCannotCreateATerminalActionFromItsSubjectMatter(t *testing.T) {
	const delivery = "Boxwood Parcel delivered a cabinet to Orchard Library."
	const inspected = "I inspected the reading room humidity sensor and verified its battery."
	var deliveryRef, inspectionRef int64
	var tracked graph.TodoResult
	var reviews atomic.Int32
	e, requests := newGraphReplayHTTPReviewEngine(t, func(w http.ResponseWriter, _ int, req scheduleCompletionRequest) {
		var rounds []graphSemanticSource
		if json.Unmarshal([]byte(req.Messages[1].Content), &rounds) != nil || len(rounds) != 1 {
			t.Error("expected one source round")
			http.Error(w, "bad round input", http.StatusBadRequest)
			return
		}
		graphSemanticFixtureReply(w, req, []graphSemanticProposal{{Source: rounds[0].Seq,
			Facts: []graphSemanticFact{{From: semanticName("boxwood_parcel"), To: semanticName("orchard_library"),
				Rel: "delivered_to", Detail: "Delivered a cabinet", Citations: semanticQuote(deliveryRef, delivery)}},
			Todos: []graphSemanticTodo{
				{TodoInput: graph.TodoInput{Title: "Notify the librarian of the delivery", Status: graph.TodoDone,
					Result: "Delivery notification sent", Citations: semanticQuote(deliveryRef, delivery)}},
				{TodoInput: graph.TodoInput{ID: tracked.ID, Version: tracked.Version, Status: graph.TodoDone,
					Result: "Sensor inspected and battery verified", Citations: semanticQuote(inspectionRef, inspected)}},
			},
		}})
	}, func(w http.ResponseWriter, req scheduleCompletionRequest) {
		var candidates []graphReviewCandidate
		if reviews.Add(1) != 1 || json.Unmarshal([]byte(req.Messages[1].Content), &candidates) != nil ||
			len(candidates) != 2 || slices.ContainsFunc(candidates, func(c graphReviewCandidate) bool {
			return c.Action != nil && c.CurrentAction == nil
		}) {
			t.Error("only the observed fact and tracked action should reach independent review")
		}
		acceptGraphReviewFixture(t, w, req)
	})
	thread, err := e.CreateThread("Library operations", "", "")
	if err != nil {
		t.Fatal(err)
	}
	round := saveGraphReplaySource(t, e, thread.ID, "Check the shipment and notify the librarian", store.TurnDone)
	seed, _, err := e.store.ApplyGraph(t.Context(), store.GraphCaller{ThreadID: thread.ID, TurnID: round.ID}, graph.Batch{
		Todos: []graph.TodoInput{{Title: "Inspect the reading room humidity sensor"}},
	})
	if err != nil || len(seed.Todos) != 1 {
		t.Fatalf("seed tracked action: %v", err)
	}
	tracked = seed.Todos[0]
	deliveryRef = replayFixtureReceipt(t, e, round, `read({"file_path":"/library/shipment-log.txt"})`, delivery).Seq
	inspectionRef = replayFixtureEvent(t, e, round, store.Event{Kind: KindUser, Text: inspected}).Seq
	replayFixtureEvent(t, e, round, store.Event{Kind: "done", Text: delivery})
	job, err := e.EnrichGraph(thread.ID)
	if err != nil {
		t.Fatal(err)
	}
	finished := waitForTurn(t, e, job.ID)
	waitSettled(t, e, thread.ID)
	view, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{All: true, Limit: -1})
	if err != nil || finished.Status != store.TurnDone || len(requests.snapshot()) != 1 || reviews.Load() != 1 ||
		len(view.Links) != 1 || len(view.Todos) != 1 || view.Todos[0].ID != tracked.ID ||
		view.Todos[0].Version != tracked.Version+1 || view.Todos[0].Status != graph.TodoDone ||
		len(view.Todos[0].Evidence) != 1 || view.Todos[0].Evidence[0].Seq != inspectionRef {
		t.Fatalf("unsupported action fabricated, observed fact missing, or tracked action not settled: status=%v todos=%d links=%d err=%v",
			finished.Status, len(view.Todos), len(view.Links), err)
	}
	events, err := e.store.ListTurnEvents(job.ID)
	if err != nil || !slices.ContainsFunc(events, func(ev store.Event) bool {
		return ev.Kind == KindGraphEnrichmentReview && strings.Contains(ev.Text, `"section":"todos"`) &&
			strings.Contains(ev.Text, `"reason":"untracked_action"`) && strings.Contains(ev.Text, `"verdict":"unsupported"`) &&
			!strings.Contains(ev.Text, "librarian") && !strings.Contains(ev.Text, delivery)
	}) {
		t.Fatalf("durable redacted abstention reason missing: %v", err)
	}
}

func TestGraphSemanticTodoEarlierSlotCannotSubstituteAReceiptForHumanOrigin(t *testing.T) {
	const origin = "The maintenance log calls for a saltwater pump inspection."
	const completed = "I inspected the saltwater pump and verified its flow."
	const failure = "I attempted another inspection today, but the pump cover was jammed."
	var originRef, doneRef, failureRef int64
	var reviews atomic.Int32
	e, drafts := newGraphReplayHTTPReviewEngine(t, func(w http.ResponseWriter, _ int, req scheduleCompletionRequest) {
		var sources []graphSemanticSource
		if json.Unmarshal([]byte(req.Messages[1].Content), &sources) != nil || len(sources) != 3 {
			t.Error("expected the origin and both later rounds")
			http.Error(w, "bad round input", http.StatusBadRequest)
			return
		}
		graphSemanticFixtureReply(w, req, []graphSemanticProposal{
			{Source: sources[0].Seq, Todos: []graphSemanticTodo{
				{TodoInput: graph.TodoInput{Title: "Inspect the saltwater pump", Citations: semanticQuote(originRef, origin)}},
			}},
			{Source: sources[1].Seq, Todos: []graphSemanticTodo{
				{Target: &graphSemanticTarget{Source: sources[0].Seq, Index: 0}, TodoInput: graph.TodoInput{
					Status: graph.TodoDone, Result: "Pump inspected", Citations: semanticQuote(doneRef, completed)}},
			}},
			{Source: sources[2].Seq, Todos: []graphSemanticTodo{
				{Target: &graphSemanticTarget{Source: sources[1].Seq, Index: 0}, TodoInput: graph.TodoInput{
					Status: graph.TodoFailed, Result: "Pump cover jammed", Citations: semanticQuote(failureRef, failure)}},
			}},
		})
	}, func(w http.ResponseWriter, req scheduleCompletionRequest) {
		reviews.Add(1)
		acceptGraphReviewFixture(t, w, req)
	})
	thread, err := e.CreateThread("Maintenance rounds", "", "")
	if err != nil {
		t.Fatal(err)
	}
	first := saveGraphReplaySource(t, e, thread.ID, "Summarize the maintenance log", store.TurnDone)
	originRef = replayFixtureReceipt(t, e, first, `read({"file_path":"/site/maintenance.txt"})`, origin).Seq
	replayFixtureEvent(t, e, first, store.Event{Kind: "done", Text: origin})
	second := saveGraphReplaySource(t, e, thread.ID, completed, store.TurnDone)
	doneRef = replayFixtureEvent(t, e, second, store.Event{Kind: KindUser, Text: completed}).Seq
	replayFixtureEvent(t, e, second, store.Event{Kind: "done", Text: completed})
	third := saveGraphReplaySource(t, e, thread.ID, failure, store.TurnDone)
	failureRef = replayFixtureEvent(t, e, third, store.Event{Kind: KindUser, Text: failure}).Seq
	replayFixtureEvent(t, e, third, store.Event{Kind: "done", Text: failure})

	job, err := e.EnrichGraph(thread.ID)
	if err != nil {
		t.Fatal(err)
	}
	finished := waitForTurn(t, e, job.ID)
	waitSettled(t, e, thread.ID)
	view, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{All: true, Limit: -1})
	if err != nil || finished.Status != store.TurnDone || len(drafts.snapshot()) != 1 || reviews.Load() != 0 ||
		len(view.Todos) != 1 || view.Todos[0].Status != graph.TodoOpen || len(view.Todos[0].Evidence) != 0 ||
		len(view.Todos[0].OriginEvidence) != 1 || view.Todos[0].OriginEvidence[0].Seq != originRef {
		t.Fatalf("earlier origin was rewritten or used to settle the unverified action: status=%v todos=%d err=%v",
			finished.Status, len(view.Todos), err)
	}
	events, err := e.store.ListTurnEvents(job.ID)
	if err != nil || !slices.ContainsFunc(events, func(ev store.Event) bool {
		return ev.Kind == KindGraphEnrichmentReview && strings.Contains(ev.Text, `"reason":"unverified_action_origin"`) &&
			strings.Contains(ev.Text, `"reason":"unavailable_action_origin"`) && !strings.Contains(ev.Text, origin)
	}) {
		t.Fatalf("missing redacted origin or dependency abstention: %v", err)
	}
}
