package engine

import (
	"errors"
	"strings"
	"testing"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestGraphTerminalTodoProofRequiresCurrentOriginalEvidence(t *testing.T) {
	const attempt = "A person inspected the main panel."
	source := graphSemanticSource{Seq: 30, Text: attempt, Kind: "done", Status: store.TurnDone, turnID: "current",
		Evidence: []graphSemanticPassage{
			{Seq: 27, Kind: "tool_result", Text: `{"status":"pending","message":"Panel replacement requested"}`, whole: true, turnID: "current"},
			{Seq: 28, Kind: "tool_result", Text: "Panel inspection failed because the power was off.", Failed: true, whole: true, turnID: "current"},
			{Seq: 29, Kind: KindUser, Text: "I canceled the panel inspection.", whole: true, turnID: "current"},
			{Seq: 26, Kind: "tool_result", Text: swarm.HandoffUnknownToolResult, whole: true, turnID: "current"},
		},
		Prior: []graphSemanticPassage{{Seq: 23, Kind: KindUser, Text: attempt, turnID: "prior"}},
	}
	for _, tc := range []struct {
		name, status string
		cites        []graph.Citation
		want         string
	}{
		{"old human", graph.TodoDone, append(semanticQuote(23, attempt), semanticQuote(30, attempt)...), ""},
		{"invented quote", graph.TodoSuperseded, semanticQuote(29, "I finished the panel inspection"), ""},
		{"declared pending", graph.TodoDone, semanticQuote(27, "Panel replacement requested"), ""},
		{"failed result", graph.TodoDone, semanticQuote(28, "Panel inspection failed because the power was off."), ""},
		{"failed assistant recap", graph.TodoFailed, semanticQuote(30, attempt), ""},
		{"failed recovery placeholder", graph.TodoFailed, semanticQuote(26, strings.TrimPrefix(swarm.HandoffUnknownToolResult, `{"code":"outcome_unknown",`)), ""},
		{"exact failed result", graph.TodoFailed, semanticQuote(28, "Panel inspection failed because the power was off."), "tool_result"},
		{"explicit cancellation", graph.TodoSuperseded, semanticQuote(29, "I canceled the panel inspection."), KindUser},
	} {
		t.Run(tc.name, func(t *testing.T) {
			proof, err := source.currentTodoProof("owner", tc.status, tc.cites)
			if tc.want == "" {
				if !errors.Is(err, graph.ErrInvalid) {
					t.Fatalf("insufficient proof passed: %+v, %v", proof, err)
				}
				return
			}
			if err != nil || len(proof) != 1 || proof[0].Kind != tc.want || proof[0].Quote != tc.cites[0].Quote {
				t.Fatalf("exact proof was lost: %+v, %v", proof, err)
			}
		})
	}
}

func TestGraphTerminalTodoWriteRepairKeepsReviewedInputsAndDependentIdentity(t *testing.T) {
	p := graphSemanticProposal{Source: 5, Todos: []graphSemanticTodo{
		{TodoInput: graph.TodoInput{Title: "Verified outcome", Status: graph.TodoDone}, reviewed: true},
		{TodoInput: graph.TodoInput{Title: "Target of a later review"}, reviewBound: true},
		{TodoInput: graph.TodoInput{Title: "Open sibling"}},
		{TodoInput: graph.TodoInput{Title: "Rejected outcome", Status: graph.TodoDone}, skip: true},
	}}
	for _, tc := range []struct {
		name   string
		index  int
		change graph.TodoInput
		want   bool
	}{
		{"repair approved result", 0, graph.TodoInput{Title: "Verified outcome", Status: graph.TodoDone, Result: "New claim"}, false},
		{"change referenced identity", 1, graph.TodoInput{Title: "A different action"}, false},
		{"repair unrelated open action", 2, graph.TodoInput{Title: "Open sibling", Status: graph.TodoDoing}, true},
		{"restore rejected terminal", 3, graph.TodoInput{Title: "Restored false completion", Status: graph.TodoDone}, true},
		{"sneak in another terminal", 2, graph.TodoInput{Title: "Open sibling", Status: graph.TodoFailed}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repair := graphSemanticProposal{Source: p.Source}
			for _, a := range p.Todos {
				repair.Todos = append(repair.Todos, graphSemanticTodo{TodoInput: a.TodoInput})
			}
			repair.Todos[tc.index].TodoInput = tc.change
			if ok := p.reuseTodoReview(&repair); ok != tc.want {
				t.Fatalf("retry review acceptance = %v, want %v", ok, tc.want)
			}
			if tc.want && (!repair.Todos[0].reviewed || !repair.Todos[1].reviewBound || !repair.Todos[3].skip) {
				t.Fatal("retry lost host-owned review and skip information")
			}
		})
	}
	if p.reuseTodoReview(&graphSemanticProposal{Source: p.Source}) ||
		(graphSemanticProposal{}).reuseTodoReview(&graphSemanticProposal{Todos: p.Todos[:1]}) {
		t.Fatal("retry changed protected slot count or inserted unreviewed settlement")
	}
}

func TestGraphTerminalTodoCannotBypassReviewByOmittingStatus(t *testing.T) {
	const report = "I delivered the signed report."
	source := graphSemanticSource{Seq: 30, Text: report}
	state := &graphSemanticState{Todos: []graphSemanticKnownItem{{ID: "action", Version: 2, Status: graph.TodoDone}}}
	p := graphSemanticProposal{Source: source.Seq, Todos: []graphSemanticTodo{
		{TodoInput: graph.TodoInput{ID: "action", Version: 2, Result: "Changed disposition", Citations: semanticQuote(source.Seq, report)}},
	}}
	if _, err := graphBatchFromProposal(source, p, state, nil); !errors.Is(err, graph.ErrInvalid) {
		t.Fatalf("unreviewed correction to terminal result passed: %v", err)
	}
	p.Todos[0].reviewed = true
	if batch, err := graphBatchFromProposal(source, p, state, nil); err != nil || len(batch.Todos) != 1 {
		t.Fatalf("reviewed correction could not reach the transaction: %+v, %v", batch, err)
	}
}
