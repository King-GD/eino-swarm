package engine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestGraphSemanticCorrectionsRequireOfferedTargetsAndCurrentEvidence(t *testing.T) {
	source := graphSemanticSource{Seq: 23, Text: "Current observation", Prior: []graphSemanticPassage{{Seq: 11}}}
	citations := semanticQuote(source.Seq, source.Text)
	state := &graphSemanticState{
		Subjects: []graphSemanticKnownItem{{ID: "subject", Kind: "other", Version: 4}},
		Links:    []graphSemanticKnownLink{{ID: "assertion", Version: 5}},
		Todos:    []graphSemanticKnownItem{{ID: "action", Version: 6}},
	}
	for _, tc := range []struct {
		name     string
		proposal graphSemanticProposal
	}{
		{"oversized proposal", graphSemanticProposal{Facts: make([]graphSemanticFact, 9)}},
		{"uncited fact", graphSemanticProposal{Facts: []graphSemanticFact{{ID: "assertion"}}}},
		{"unoffered link", graphSemanticProposal{Facts: []graphSemanticFact{{ID: "unknown", Version: 5, Citations: citations}}}},
		{"forward link target", graphSemanticProposal{Facts: []graphSemanticFact{{Target: &graphSemanticTarget{Source: 24}, Citations: citations}}}},
		{"link endpoint overwrite", graphSemanticProposal{Facts: []graphSemanticFact{{ID: "assertion", Version: 5, To: semanticName("new endpoint"), Citations: citations}}}},
		{"forward action target", graphSemanticProposal{Todos: []graphSemanticTodo{{
			Target: &graphSemanticTarget{Source: 23}, TodoInput: graph.TodoInput{Citations: citations},
		}}}},
		{"action with stale version", graphSemanticProposal{Todos: []graphSemanticTodo{{
			TodoInput: graph.TodoInput{ID: "action", Version: 5, Citations: citations},
		}}}},
		{"action with earlier evidence only", graphSemanticProposal{Todos: []graphSemanticTodo{{
			TodoInput: graph.TodoInput{ID: "action", Version: 6, Citations: semanticQuote(11, "Old observation")},
		}}}},
		{"subject with an unoffered citation", graphSemanticProposal{Subjects: []graph.SubjectInput{{ID: "subject", Version: 4, Citations: semanticQuote(17, "Out of scope")}}}},
		{"subject with a blank citation", graphSemanticProposal{Subjects: []graph.SubjectInput{{ID: "subject", Version: 4, Citations: semanticQuote(23, " \n")}}}},
		{"subject with an invented reference", graphSemanticProposal{Subjects: []graph.SubjectInput{{ID: "subject", Ref: "new", Version: 4, Citations: citations}}}},
		{"standalone subject with a version", graphSemanticProposal{Subjects: []graph.SubjectInput{{Kind: "file", Version: 4, Citations: citations}}}},
		{"standalone subject with a reference", graphSemanticProposal{Subjects: []graph.SubjectInput{{Kind: "file", Ref: "new", Citations: citations}}}},
		{"unreviewed standalone subject promoted to confirmed", graphSemanticProposal{Subjects: []graph.SubjectInput{{Kind: "file", Status: graph.StatusConfirmed, Citations: citations}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			batch, err := graphBatchFromProposal(source, tc.proposal, state, nil)
			if !errors.Is(err, graph.ErrInvalid) || batch.StrictEvidence || len(batch.Subjects)+len(batch.Links)+len(batch.Todos) != 0 {
				t.Fatalf("invalid correction produced a writable batch: %+v, %v", batch, err)
			}
		})
	}
	batch, err := graphBatchFromProposal(source, graphSemanticProposal{Subjects: []graph.SubjectInput{{
		ID: "subject", Version: 4, Kind: "file", Attrs: map[string]any{"name": "verified label"},
		Citations: append(semanticQuote(11, "Old observation"), citations...),
	}}}, state, nil)
	if err != nil || !batch.StrictEvidence || len(batch.Subjects) != 1 {
		t.Fatalf("valid versioned correction did not compile: %+v, %v", batch, err)
	}
	subject := batch.Subjects[0]
	if subject.Kind != "other" || subject.Attrs["name"] != "verified label" || len(subject.Attrs) != 1 || len(subject.Citations) != 2 {
		t.Fatalf("correction lost its original identity or supporting evidence: %+v", subject)
	}
}

func TestGraphSemanticFileIdentityRejectsAmbiguousAliases(t *testing.T) {
	source := graphSemanticSource{Evidence: []graphSemanticPassage{
		{Seq: 1, FilePath: "/first/report.txt", fileArg: "report.txt"},
		{Seq: 2, FilePath: "/second/report.txt", fileArg: "report.txt"},
	}}
	attrs := map[string]any{"path": "report.txt"}
	source.resolveFileCitation("file", attrs, []graph.Citation{{SourceRef: 1}, {SourceRef: 2}})
	if attrs["path"] != "report.txt" {
		t.Fatalf("ambiguous cited aliases were merged into %q", attrs["path"])
	}
	source.resolveFileCitation("file", attrs, []graph.Citation{{SourceRef: 2}})
	if attrs["path"] != "/second/report.txt" {
		t.Fatalf("uniquely cited file lost its verified identity: %q", attrs["path"])
	}
}

func TestGraphSemanticCommitDoesNotWriteAnEmptyOrCancelledProposal(t *testing.T) {
	engine := newTestEngineAt(t, t.TempDir())
	thread, err := engine.CreateThread("Review a delivery", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := saveGraphReplaySource(t, engine, thread.ID, "Check the completed delivery", store.TurnDone)
	event := replayFixtureEvent(t, engine, turn, store.Event{Kind: "done", Text: "The work reached the shared archive."})
	source := graphSemanticSource{id: event.ID, turnID: turn.ID, Seq: event.Seq, Text: event.Text}
	if _, changed, err := engine.applySemanticSource(t.Context(), turn, source, graphSemanticProposal{}, &graphSemanticState{}, nil); err != nil || changed {
		t.Fatalf("empty proposal produced a graph change: changed=%v err=%v", changed, err)
	}
	proposal := graphSemanticProposal{Source: source.Seq, Facts: []graphSemanticFact{{
		From: semanticName("work"), To: semanticName("shared_archive"), Rel: "delivered_to", Citations: semanticQuote(source.Seq, source.Text),
	}}}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, changed, err := engine.applySemanticSource(ctx, turn, source, proposal, &graphSemanticState{}, nil); !errors.Is(err, context.Canceled) || changed {
		t.Fatalf("cancelled proposal reached the graph writer: changed=%v err=%v", changed, err)
	}
	view, err := engine.store.ReadGraph(t.Context(), thread.ID, store.GraphQuery{All: true, Limit: -1})
	if err != nil || view.Revision != 0 || len(view.Subjects)+len(view.Links)+len(view.Todos) > 0 {
		t.Fatalf("an empty or cancelled proposal left graph data: %+v, %v", view, err)
	}
}

func TestGraphSemanticProviderDeadlineCanSplitButRefusalCannot(t *testing.T) {
	if got := graphGenerationRetryReason(context.DeadlineExceeded); got != "request_timeout" {
		t.Fatalf("provider deadline must qualify for a smaller retry: %q", got)
	}
	if got := graphGenerationRetryReason(errors.New("provider refused the request")); got != "" {
		t.Fatalf("provider refusal incorrectly qualified for a smaller retry: %q", got)
	}
}

func TestGraphSemanticReviewKeepsFactSlotsStableThroughAbstentionAndRepair(t *testing.T) {
	first := graphSemanticFact{From: semanticName("archive"), To: semanticName("pilot_report"), Rel: "received"}
	second := graphSemanticFact{From: semanticName("archive"), To: semanticName("final_report"), Rel: "received"}
	proposal := graphSemanticProposal{Source: 10, Facts: []graphSemanticFact{first, second}}
	later := map[int64]graphSemanticProposal{11: {Source: 11, LinkEdits: []graphSemanticLinkEdit{{Target: &graphSemanticTarget{Source: 10, Index: 1}}}}}
	if proposal.keepsReferencedFactSlots(graphSemanticProposal{Facts: []graphSemanticFact{second, first}}, later) ||
		proposal.keepsReferencedFactSlots(graphSemanticProposal{Facts: []graphSemanticFact{second}}, later) {
		t.Fatal("a source repair silently moved a later edit to another assertion")
	}
	second.Detail = "Reviewed qualifier"
	if !proposal.keepsReferencedFactSlots(graphSemanticProposal{Facts: []graphSemanticFact{first, second}}, later) {
		t.Fatal("repair of the same assertion was treated as a moved reference")
	}
	proposal.Facts[0].skip = true
	stable := proposal.mapFactResults([]graph.LinkResult{{ID: "second", Version: 4}})
	if len(stable) != 2 || stable[0].ID != "" || stable[1].ID != "second" || stable[1].Version != 4 {
		t.Fatalf("abstention shifted another reviewed fact's slot: %+v", stable)
	}
	edit := later[11]
	edit.LinkEdits[0].Target.Index = 0
	edit.skipUnsupportedTargets(map[int64]graph.Result{10: {Links: stable}})
	if !edit.LinkEdits[0].skip {
		t.Fatal("an edit could target a rejected relation")
	}
}

func TestGraphSemanticReviewerVerifiesExactOccurrenceBeforeBuildingContext(t *testing.T) {
	quote := "Pilot only"
	body := "Draft: " + quote + ". Final: " + quote + "."
	source := graphSemanticSource{turnID: "turn", Seq: 20, Kind: "done", Status: store.TurnDone, Text: body}
	window := source.citationSources("owner")[20]
	passages := store.GraphCitationPassages(window, 20)
	if len(passages) != 2 {
		t.Fatalf("expected two offered passages: %+v", passages)
	}
	for _, cite := range []graph.Citation{{SourceRef: 20, Quote: quote}, {SourceRef: 20, Quote: quote, Passage: "invented"},
		{SourceRef: 20, Quote: "broader scope", Passage: passages[1].ID}, {SourceRef: 21, Quote: quote, Passage: passages[1].ID}} {
		if evidence, err := source.graphReviewExcerpts("owner", []graph.Citation{cite}); !errors.Is(err, graph.ErrInvalid) || len(evidence) != 0 {
			t.Fatalf("unsupported citation %v entered review: %+v, %v", cite, evidence, err)
		}
	}
	evidence, err := source.graphReviewExcerpts("owner", []graph.Citation{{SourceRef: 20, Quote: quote, Passage: passages[1].ID}})
	if err != nil || len(evidence) != 1 || evidence[0].Context != "Final: Pilot only." || evidence[0].Quote != quote {
		t.Fatalf("review accepted context outside the selected occurrence: %+v, %v", evidence, err)
	}
	unicode := strings.Repeat("界", 80) + "a" + quote + "b" + strings.Repeat("界", 80)
	start := strings.Index(unicode, quote)
	context := reviewQuoteContext(unicode, start, start+len(quote))
	if !utf8.ValidString(context) || !strings.Contains(context, quote) || len(context) > len(quote)+240 {
		t.Fatalf("bounded review context damaged Unicode: %q", context)
	}
}

func TestGraphSemanticReviewDoesNotReuseAVerdictForAChangedClaim(t *testing.T) {
	approved := graphSemanticProposal{Facts: []graphSemanticFact{{From: semanticName("committee"), To: semanticName("map"), Rel: "approved", Detail: "Pilot"}},
		LinkEdits: []graphSemanticLinkEdit{{ID: "previous", Version: 1, Status: graph.LinkSuperseded, skip: true}}}
	unchanged := graphSemanticProposal{Facts: append([]graphSemanticFact(nil), approved.Facts...),
		LinkEdits: []graphSemanticLinkEdit{{ID: "previous", Version: 1, Status: graph.LinkSuperseded}}}
	if !approved.reuseRelationshipReview(&unchanged) || !unchanged.LinkEdits[0].skip {
		t.Fatal("a store repair changed the accepted and rejected relation decisions")
	}
	unchanged.Facts[0].Detail = "All deployments"
	if approved.reuseRelationshipReview(&unchanged) || approved.reuseRelationshipReview(&graphSemanticProposal{}) {
		t.Fatal("a changed claim acquired the original review")
	}
	legacy := graphSemanticProposal{Facts: []graphSemanticFact{
		{ID: "previous", Version: 1, Status: graph.LinkSuperseded}, {From: semanticName("committee"), To: semanticName("map"), Rel: "approved", skip: true},
	}}
	legacy.keepLegacyReplacementAtomic()
	if !legacy.Facts[0].skip {
		t.Fatal("an unverified legacy replacement left its withdrawal eligible for writing")
	}
}

func TestGraphSemanticOversizedReviewDoesNotReachTheProvider(t *testing.T) {
	items := []graphReviewCandidate{{ID: 1, Assertion: &graphReviewClaim{Detail: strings.Repeat("context ", 12000)}}}
	if result, err := generateGraphRelationshipReviews(t.Context(), nil, items); !errors.Is(err, graph.ErrInvalid) || result != nil {
		t.Fatalf("unbounded relationship review was accepted: %+v, %v", result, err)
	}
}
