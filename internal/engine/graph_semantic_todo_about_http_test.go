package engine

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestGraphSemanticNewTodosKeepEvidenceWhenOptionalAboutIsUnresolved(t *testing.T) {
	const existingName = "Greenhouse Crew"
	const delivery = "Oriole Workshop delivered the tool cabinet."
	const labels = "Refresh the storage labels."
	const hinges = "Check the tool cabinet hinges."
	const latch = "Check the north door latch."
	const schedule = "Review the Greenhouse Crew schedule."
	const paint = "Inventory the spare paint."
	var citedUser, supplied int64
	var offeredID, foreignID string
	e, requests := newGraphReplayHTTPEngine(t, func(w http.ResponseWriter, step int, req scheduleCompletionRequest) {
		var rounds []graphSemanticSource
		if step != 1 || json.Unmarshal([]byte(req.Messages[1].Content), &rounds) != nil || len(rounds) != 1 ||
			rounds[0].Existing == nil || !slices.ContainsFunc(rounds[0].Existing.Subjects, func(item graphSemanticKnownItem) bool {
			return item.ID == offeredID && item.Label == existingName
		}) {
			t.Error("draft should receive the same-owner subject and require no retry")
			http.Error(w, "unexpected replay input", http.StatusBadRequest)
			return
		}
		items := []graph.TodoInput{
			{Title: labels, Status: graph.TodoOpen, About: existingName, Citations: semanticQuote(citedUser, labels)},
			{Title: hinges, Status: graph.TodoDoing, About: "fact0to", Citations: semanticQuote(citedUser, hinges)},
			{Title: latch, About: "sj_retired_fixture", Citations: semanticQuote(citedUser, latch)},
			{Title: schedule, Status: graph.TodoOpen, About: offeredID, Citations: semanticQuote(citedUser, schedule)},
			{Title: paint, Status: graph.TodoOpen, About: foreignID, Citations: semanticQuote(citedUser, paint)},
		}
		todos := make([]graphSemanticTodo, 0, len(items))
		for _, item := range items {
			todos = append(todos, graphSemanticTodo{TodoInput: item})
		}
		graphSemanticFixtureReply(w, req, []graphSemanticProposal{{Source: rounds[0].Seq, Todos: todos,
			Facts: []graphSemanticFact{{From: semanticName("oriole_workshop"), To: semanticName("tool_cabinet"),
				Rel: "delivered", Citations: semanticQuote(supplied, delivery)}},
		}})
	})
	thread, err := e.CreateThread("Prepare the community workspace", "", "")
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := e.CreateThread("Independent workspace", "", "")
	if err != nil {
		t.Fatal(err)
	}
	round := saveGraphReplaySource(t, e, thread.ID, "List the remaining workspace actions", store.TurnDone)
	foreignRound := saveGraphReplaySource(t, e, foreign.ID, "Record the other workspace", store.TurnDone)
	seed := func(turn *store.Turn, name string) string {
		t.Helper()
		r, _, err := e.store.ApplyGraph(t.Context(), store.GraphCaller{ThreadID: turn.ThreadID, TurnID: turn.ID}, graph.Batch{
			Subjects: []graph.SubjectInput{{Kind: "company", Attrs: map[string]any{"name": name}}},
		})
		if err != nil || len(r.Subjects) != 1 {
			t.Fatalf("seed subject: %v", err)
		}
		return r.Subjects[0].ID
	}
	offeredID, foreignID = seed(round, existingName), seed(foreignRound, "Unrelated Studio")
	citedUser = replayFixtureEvent(t, e, round, store.Event{Kind: KindUser,
		Text: labels + " " + hinges + " " + latch + " " + schedule + " " + paint}).Seq
	supplied = replayFixtureReceipt(t, e, round, `read({"file_path":"/workspace/delivery.txt"})`, delivery).Seq
	replayFixtureEvent(t, e, round, store.Event{Kind: "done", Text: delivery})

	job, err := e.EnrichGraph(thread.ID)
	if err != nil {
		t.Fatal(err)
	}
	finished := waitForTurn(t, e, job.ID)
	waitSettled(t, e, thread.ID)
	view, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{All: true, Limit: -1})
	if err != nil || finished.Status != store.TurnDone || len(requests.snapshot()) != 1 ||
		len(view.Todos) != 5 || len(view.Links) != 1 || len(view.Subjects) != 3 {
		t.Fatalf("optional reference blocked cited actions or created graph rows: status=%v todos=%d links=%d subjects=%d err=%v",
			finished.Status, len(view.Todos), len(view.Links), len(view.Subjects), err)
	}
	expected := map[string]struct{ about, status string }{
		labels: {"", graph.TodoOpen}, hinges: {view.Links[0].ToID, graph.TodoDoing},
		latch: {"", graph.TodoOpen}, schedule: {offeredID, graph.TodoOpen}, paint: {"", graph.TodoOpen},
	}
	for _, todo := range view.Todos {
		want, ok := expected[todo.Title]
		if !ok || todo.Status != want.status || todo.About != want.about || len(todo.OriginEvidence) != 1 ||
			todo.OriginEvidence[0].Seq != citedUser || todo.OriginEvidence[0].Span == nil {
			t.Fatalf("unexpected action binding or evidence: %q %q %q", todo.Title, todo.Status, todo.About)
		}
		delete(expected, todo.Title)
	}
	if len(expected) != 0 {
		t.Fatalf("omitted actions: %d", len(expected))
	}
}

func TestGraphSemanticTodoAboutDoesNotRewriteTrackedActions(t *testing.T) {
	const request = "Inspect the intake filter."
	source := graphSemanticSource{Seq: 17, Text: request}
	state := &graphSemanticState{Todos: []graphSemanticKnownItem{{ID: "td_filter", Version: 2, Status: graph.TodoOpen}}}
	previous := map[int64]graph.Result{13: {Todos: []graph.TodoResult{
		{ID: "td_prior", Version: 1, Status: graph.TodoOpen},
	}}}
	p := graphSemanticProposal{Source: source.Seq, Todos: []graphSemanticTodo{
		{TodoInput: graph.TodoInput{ID: "td_filter", Version: 2, Status: graph.TodoDoing, About: "existing resolution",
			Citations: semanticQuote(source.Seq, request)}},
		{Target: &graphSemanticTarget{Source: 13, Index: 0}, reviewed: true, TodoInput: graph.TodoInput{
			Status: graph.TodoDone, About: "tracked resolution", Citations: semanticQuote(source.Seq, request)}},
		{TodoInput: graph.TodoInput{Title: request, Citations: semanticQuote(source.Seq, request)}},
	}}
	batch, err := graphBatchFromProposal(source, p, state, previous)
	if err != nil || len(batch.Todos) != 3 || batch.Todos[0].About != "existing resolution" ||
		batch.Todos[1].About != "tracked resolution" || batch.Todos[2].About != "" {
		t.Fatalf("new-todo admission modified tracked action bindings: %+v %v", batch.Todos, err)
	}
}
