package store

import (
	"context"
	"errors"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
)

func TestRecentGraphAnswerIdentifiesItsOriginalSubjectReceipt(t *testing.T) {
	f := newGraphFixture(t, false)
	event, source := basicGraphStageSource(t, f, "Harbor Transit (called Harbor) supplies Alder.")
	caller, replay := basicGraphStageCaller(t, f)
	_, rejected, written, err := f.s.ApplyGraphSemanticStage(t.Context(), caller, event.ID, source, GraphSemanticSubjects,
		[]graph.Batch{basicGraphStageSubject(source, "Harbor Transit", source.Text)}, true)
	if err != nil || rejected != 0 || !written {
		t.Fatalf("write subject receipt: written=%v rejected=%d err=%v", written, rejected, err)
	}

	prior, err := f.s.GraphSemanticRecent(t.Context(), f.owner, "manager", replay.Seq, 200)
	if err != nil || len(prior) != 1 || prior[0].ID != event.ID || prior[0].Seq != event.Seq || prior[0].TurnID != event.TurnID {
		t.Fatalf("prior context must identify the exact answer event: %+v, %v", prior, err)
	}
	receipt, found, err := f.s.GraphSemanticStageResult(t.Context(), f.owner, prior[0].ID, GraphSemanticSubjects)
	if err != nil || !found || len(receipt.Subjects) != 1 || receipt.Subjects[0].Name != "Harbor Transit" {
		t.Fatalf("answer event did not resolve to its committed subjects: %+v, %v", receipt, err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := f.s.GraphSemanticRecent(ctx, f.owner, "manager", replay.Seq, 200); !errors.Is(err, context.Canceled) {
		t.Fatalf("a cancelled context must remain detectable: %v", err)
	}
}

func TestBasicGraphEmptyStagesKeepIndependentCompletionReceipts(t *testing.T) {
	f := newGraphFixture(t, false)
	event, source := basicGraphStageSource(t, f, "The work log contains no named findings.")
	caller, replay := basicGraphStageCaller(t, f)

	if _, _, written, err := f.s.ApplyGraphSemanticStage(t.Context(), caller, event.ID, source, GraphSemanticRelationships, nil, true); !errors.Is(err, graph.ErrConflict) || written {
		t.Fatalf("relationship completion without a subject checkpoint = written %t, %v", written, err)
	}
	if view := f.read(GraphQuery{All: true}); view.Revision != 0 {
		t.Fatalf("a refused empty relationship stage changed the graph: %+v", view)
	}
	if _, found, err := f.s.GraphSemanticStageResult(t.Context(), f.owner, event.ID, GraphSemanticRelationships); err != nil || found {
		t.Fatalf("a refused relationship checkpoint was visible: found %t, %v", found, err)
	}

	for _, stage := range []GraphSemanticStage{GraphSemanticSubjects, GraphSemanticRelationships} {
		result, rejected, written, err := f.s.ApplyGraphSemanticStage(t.Context(), caller, event.ID, source, stage, nil, true)
		if err != nil || rejected != 0 || written || result.Revision == 0 || len(result.Subjects)+len(result.Links) != 0 {
			t.Fatalf("completed empty %s = %+v, rejected %d, written %t, %v", stage, result, rejected, written, err)
		}
		saved, found, err := f.s.GraphSemanticStageResult(t.Context(), f.owner, event.ID, stage)
		if err != nil || !found || saved.Revision != result.Revision {
			t.Fatalf("saved empty %s = %+v, found %t, %v", stage, saved, found, err)
		}
		again, _, written, err := f.s.ApplyGraphSemanticStage(t.Context(), caller, event.ID, source, stage, nil, true)
		if err != nil || written || again.Revision != result.Revision {
			t.Fatalf("retry changed the empty %s checkpoint: %+v, written %t, %v", stage, again, written, err)
		}
	}

	view := f.read(GraphQuery{All: true})
	if view.Revision != 2 || len(view.Subjects)+len(view.Links) != 0 {
		t.Fatalf("independent empty checkpoints should leave an empty picture: %+v", view)
	}
	basic, err := f.s.GraphSemanticBasicRounds(t.Context(), replay, "manager", 0, 5, 100)
	if err != nil || len(basic) != 0 {
		t.Fatalf("completed basic source kept being offered: %+v, %v", basic, err)
	}
	advanced, err := f.s.GraphSemanticRounds(t.Context(), replay, "manager", 0, 5, 100)
	if err != nil || len(advanced) != 1 || advanced[0].ID != event.ID {
		t.Fatalf("basic checkpoints consumed the independent advanced source: %+v, %v", advanced, err)
	}
}

func TestBasicGraphRelationshipEndpointsBelongToItsSource(t *testing.T) {
	f := newGraphFixture(t, false)
	const actual = "Harbor Transit hires Alder Supplies."
	const external = "Cedar Dispatch reviewed Harbor Transit."
	event, source := basicGraphStageSource(t, f, actual+" "+external)
	other, otherSource := basicGraphStageSource(t, f, "Cedar Dispatch finished its review.")
	caller, _ := basicGraphStageCaller(t, f)

	// The outside subject can be valid and even appear in the current source.
	// It still cannot substitute for a subject checkpoint owned by this source.
	current, rejected, written, err := f.s.ApplyGraphSemanticStage(t.Context(), caller, event.ID, source, GraphSemanticSubjects,
		[]graph.Batch{basicGraphStageSubject(source, "Harbor Transit", actual), basicGraphStageSubject(source, "Alder Supplies", "Alder Supplies")}, false)
	if err != nil || rejected != 0 || !written || len(current.Subjects) != 2 {
		t.Fatalf("partial subject checkpoints = %+v, rejected %d, written %t, %v", current, rejected, written, err)
	}
	outside, rejected, written, err := f.s.ApplyGraphSemanticStage(t.Context(), caller, other.ID, otherSource, GraphSemanticSubjects,
		[]graph.Batch{basicGraphStageSubject(otherSource, "Cedar Dispatch", "Cedar Dispatch")}, true)
	if err != nil || rejected != 0 || !written || len(outside.Subjects) != 1 {
		t.Fatalf("other source's subjects = %+v, rejected %d, written %t, %v", outside, rejected, written, err)
	}
	harbor, alder := current.Subjects[0].ID, current.Subjects[1].ID
	both := []graph.Batch{
		basicGraphStageLink(source, outside.Subjects[0].ID, harbor, "reviewed", external),
		basicGraphStageLink(source, harbor, alder, "hires", actual),
	}
	links, rejected, written, err := f.s.ApplyGraphSemanticStage(t.Context(), caller, event.ID, source, GraphSemanticRelationships, both, false)
	if err != nil || rejected != 1 || !written || len(links.Links) != 1 {
		t.Fatalf("partial relationship scope = %+v, rejected %d, written %t, %v", links, rejected, written, err)
	}
	if _, found, err := f.s.GraphSemanticStageResult(t.Context(), f.owner, event.ID, GraphSemanticRelationships); err != nil || found {
		t.Fatalf("a partial relationship stage got a completion receipt: found %t, %v", found, err)
	}

	_, rejected, written, err = f.s.ApplyGraphSemanticStage(t.Context(), caller, event.ID, source, GraphSemanticSubjects,
		[]graph.Batch{basicGraphStageSubject(source, "Harbor Transit", actual), basicGraphStageSubject(source, "Alder Supplies", "Alder Supplies")}, true)
	if err != nil || rejected != 0 || written {
		t.Fatalf("completing the subject stage duplicated accepted items: rejected %d, written %t, %v", rejected, written, err)
	}
	links, rejected, written, err = f.s.ApplyGraphSemanticStage(t.Context(), caller, event.ID, source, GraphSemanticRelationships, both, true)
	if err != nil || rejected != 1 || written || len(links.Links) != 1 {
		t.Fatalf("completed subject scope accepted a foreign endpoint: %+v, rejected %d, written %t, %v", links, rejected, written, err)
	}
	links, rejected, written, err = f.s.ApplyGraphSemanticStage(t.Context(), caller, event.ID, source, GraphSemanticRelationships, both[1:], true)
	if err != nil || rejected != 0 || written || len(links.Links) != 1 || links.Revision == 0 {
		t.Fatalf("retry should complete only the accepted relationship: %+v, rejected %d, written %t, %v", links, rejected, written, err)
	}
	view := f.read(GraphQuery{All: true})
	if len(view.Subjects) != 3 || len(view.Links) != 1 || view.Links[0].FromID != harbor || view.Links[0].ToID != alder {
		t.Fatalf("cross-source proposal changed the visible relationship: %+v", view)
	}
	assertGraphPassage(t, view.Links[0].Evidence, event.Seq, event.Text, actual)
}

func basicGraphStageSource(t *testing.T, f *graphFixture, text string) (Event, GraphCitationSource) {
	t.Helper()
	turn := &Turn{ThreadID: f.owner, Status: TurnDone, GraphTools: true}
	if err := f.s.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	event := f.citationEvent(turn, "done", "", text)
	return event, GraphCitationSource{ThreadID: f.owner, TurnID: turn.ID, Seq: event.Seq, Text: text}
}

func basicGraphStageCaller(t *testing.T, f *graphFixture) (GraphCaller, *Turn) {
	t.Helper()
	turn := &Turn{ThreadID: f.owner, Status: TurnRunning, GraphTools: true, GraphReplay: true, GraphReplayMode: GraphSemanticBasicMode}
	if err := f.s.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	return f.caller(f.thread, turn, "manager"), turn
}

func basicGraphStageSubject(source GraphCitationSource, name, quote string) graph.Batch {
	return graph.Batch{StrictEvidence: true, Subjects: []graph.SubjectInput{
		{Kind: "company", Attrs: map[string]any{"name": name}, Citations: []graph.Citation{{SourceRef: source.Seq, Quote: quote}}},
	}}
}

func basicGraphStageLink(source GraphCitationSource, from, to, rel, quote string) graph.Batch {
	return graph.Batch{StrictEvidence: true, Links: []graph.LinkInput{
		{From: from, To: to, Rel: rel, Citations: []graph.Citation{{SourceRef: source.Seq, Quote: quote}}},
	}}
}
