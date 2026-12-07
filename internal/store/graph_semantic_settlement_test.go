package store

import (
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
)

func TestGraphSemanticHumanSettlementRequiresTheHostSelectedOriginalRound(t *testing.T) {
	f := newGraphFixture(t, false)
	prior := f.citationEvent(f.turn, "user_message", "", "I delivered the original proof yesterday.")
	if err := f.s.FinishTurn(f.turn.ID, TurnDone, "", ""); err != nil {
		t.Fatal(err)
	}
	current := &Turn{ThreadID: f.owner}
	if err := f.s.CreateTurn(current); err != nil {
		t.Fatal(err)
	}
	human := f.citationEvent(current, "steer", "", "I delivered the revised proof this morning.")
	assistant := f.citationEvent(current, "done", "", "The revised proof was delivered this morning.")
	if err := f.s.FinishTurn(current.ID, TurnDone, assistant.Text, ""); err != nil {
		t.Fatal(err)
	}
	job := &Turn{ThreadID: f.owner, GraphReplay: true, GraphReplayMode: "semantic", GraphTools: true}
	if err := f.s.CreateTurn(job); err != nil {
		t.Fatal(err)
	}
	caller := GraphCaller{ThreadID: f.owner, TurnID: job.ID, CitationSources: make(map[int64]GraphCitationSource)}
	for _, event := range []Event{prior, human, assistant} {
		caller.CitationSources[event.Seq] = GraphCitationSource{ThreadID: f.owner, TurnID: event.TurnID, Seq: event.Seq, Text: event.Text}
	}
	batch := func(event Event) graph.Batch {
		return graph.Batch{StrictEvidence: true, Todos: []graph.TodoInput{{Title: "Deliver the revised proof",
			Status: graph.TodoDone, Citations: []graph.Citation{{SourceRef: event.Seq, Quote: event.Text}}}}}
	}
	f.citedApply(caller, batch(human), graph.ErrInvalid)
	caller.SemanticSettlementTurnID = current.ID
	f.citedApply(caller, batch(prior), graph.ErrInvalid)
	f.citedApply(caller, batch(assistant), graph.ErrInvalid)
	f.citedApply(caller, batch(human), nil)
	todos := f.read(GraphQuery{Todos: true}).Todos
	if len(todos) != 1 || todos[0].Status != graph.TodoDone {
		t.Fatalf("only the verified current explicit confirmation should settle: %+v", todos)
	}
	assertGraphPassage(t, todos[0].Evidence, human.Seq, human.Text, human.Text)
}
