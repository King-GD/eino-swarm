package engine

import (
	"errors"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
)

func TestGraphStandaloneRepairPreservesExistingCatalogIdentity(t *testing.T) {
	source := graphSemanticSource{}
	for _, tc := range []struct {
		name, kind, field, original, replacement, quote string
		want                                            bool
	}{
		{"remove unrelated unknown attribute", "company", "name", "Harborlight Research", "Harborlight Research", "Harborlight Research maintains the archive.", true},
		{"cannot shorten a valid different name", "company", "name", "Harborlight Research", "Harborlight", "Harborlight Research maintains the archive.", false},
		{"cannot change the case of a file path", "file", "path", "/archive/Report.md", "/archive/report.md", "The receipt records /archive/Report.md.", false},
		{"repair a phrase when it identifies no catalog row", "other", "name", "Harborlight is the exhibit", "Harborlight", "Harborlight is the exhibit.", true},
		{"repair may not choose a phrase fragment absent from evidence", "other", "name", "Harborlight is the exhibit", "exhibit", "Harborlight is the name.", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			citations := semanticQuote(1, tc.quote)
			before := graph.SubjectInput{Kind: tc.kind, Attrs: map[string]any{tc.field: tc.original, "bad_field": true}, Citations: citations}
			after := graph.SubjectInput{Kind: tc.kind, Attrs: map[string]any{tc.field: tc.replacement}, Citations: citations}
			proposal := graphSemanticProposal{Subjects: []graph.SubjectInput{before}}
			reply := graphSemanticProposal{Subjects: []graph.SubjectInput{after}}
			got, ok := source.mergeStandaloneSubjectRepair(proposal, reply, 0)
			if ok != tc.want || proposal.Subjects[0].Attrs[tc.field] != tc.original || (ok && got.Subjects[0].Attrs[tc.field] != tc.replacement) {
				t.Fatalf("wrong repair admission %v, result %+v", ok, got)
			}
		})
	}
}

func TestGraphStandalonePreflightRejectsUnrecognizableCatalogIdentities(t *testing.T) {
	source := graphSemanticSource{Seq: 1, Text: "The receipt identifies Harborlight."}
	for _, input := range []graph.SubjectInput{
		{Kind: "unknown-kind", Attrs: map[string]any{"name": "Harborlight"}},
		{Kind: "other"},
		{Kind: "other", Attrs: map[string]any{"name": "Harborlight"}, Ref: "not-a-standalone"},
		{Kind: "other", Attrs: map[string]any{"name": "Harborlight"}, Citations: semanticQuote(2, "Harborlight")},
	} {
		if err := source.reviewNewStandaloneSubject("fixture-owner", input); !errors.Is(err, graph.ErrInvalid) {
			t.Fatalf("invalid standalone subject passed preflight: %+v, %v", input, err)
		}
	}
}

func TestGraphStandaloneKeepsOnlyTheExactNamedEntityFromItsEvidence(t *testing.T) {
	const text = "The catalogue names Lantern Hall as a venue. The registration is still pending."
	source := graphSemanticSource{Seq: 1, Text: text, turnID: "round"}
	for _, tc := range []struct {
		name, quote, want string
	}{
		{name: "Lantern Hall", quote: text, want: "lantern_hall"},
		{name: "Lantern Hall", quote: "The registration is still pending."},
		{name: "registration is still pending", quote: text},
	} {
		input := graph.SubjectInput{Kind: "other", Attrs: map[string]any{"name": tc.name}, Citations: semanticQuote(1, tc.quote)}
		err := source.reviewNewStandaloneSubject("fixture-owner", input)
		if tc.want == "" {
			if !errors.Is(err, graph.ErrInvalid) {
				t.Fatalf("accepted a description or an unquoted name: %+v, %v", input, err)
			}
			continue
		}
		proposal := graphSemanticProposal{Subjects: []graph.SubjectInput{input}}
		batch, batchErr := graphBatchFromProposal(source, proposal, &graphSemanticState{}, nil)
		if err != nil || batchErr != nil || len(batch.Subjects) != 1 || batch.Subjects[0].Attrs["name"] != tc.want || input.Attrs["name"] != tc.name {
			t.Fatalf("changed an unowned draft or lost its exact identity: %+v, review %v, batch %v", batch, err, batchErr)
		}
	}
}

func TestGraphStandaloneRepairCannotSwitchToAnotherEntityNamedInTheSameQuote(t *testing.T) {
	for _, tc := range []struct {
		before graph.SubjectInput
		after  graph.SubjectInput
		quote  string
	}{
		{
			before: graph.SubjectInput{Kind: "person", Attrs: map[string]any{"name": "Mora Lane", "unknown": true}},
			after:  graph.SubjectInput{Kind: "person", Attrs: map[string]any{"name": "Tyne Field", "email": []string{"tyne@example.test"}}},
			quote:  "Mora Lane and Tyne Field (tyne@example.test) signed the roster.",
		},
		{
			before: graph.SubjectInput{Kind: "file", Attrs: map[string]any{"path": "/archive/Report.md", "unknown": true}},
			after:  graph.SubjectInput{Kind: "other", Attrs: map[string]any{"name": "/archive/report.md"}},
			quote:  "The two files /archive/Report.md and /archive/report.md are different.",
		},
	} {
		tc.before.Citations, tc.after.Citations = semanticQuote(1, tc.quote), semanticQuote(1, tc.quote)
		proposal := graphSemanticProposal{Subjects: []graph.SubjectInput{tc.before}}
		reply := graphSemanticProposal{Subjects: []graph.SubjectInput{tc.after}}
		if _, merged := (graphSemanticSource{}).mergeStandaloneSubjectRepair(proposal, reply, 0); merged {
			t.Fatal("a repair cannot replace an existing identity with another cited entity")
		}
	}
}

func TestGraphStandaloneRepairDoesNotFillAnEmptyQuoteFromPriorContext(t *testing.T) {
	const current = "The current exhibit is Harborlight."
	const prior = "The earlier draft also mentioned Harborlight."
	source := graphSemanticSource{Seq: 2, Text: current, Prior: []graphSemanticPassage{{Seq: 1, Text: prior}}}
	before := graph.SubjectInput{Kind: "other", Attrs: map[string]any{"name": "Harborlight"},
		Citations: []graph.Citation{{SourceRef: 1}, {SourceRef: 2, Quote: current}}}
	after := before
	after.Citations = []graph.Citation{{SourceRef: 1, Quote: prior}, {SourceRef: 2, Quote: current}}
	proposal := graphSemanticProposal{Subjects: []graph.SubjectInput{before}}
	reply := graphSemanticProposal{Subjects: []graph.SubjectInput{after}}
	if _, merged := source.mergeStandaloneSubjectRepair(proposal, reply, 0); merged {
		t.Fatal("an offered earlier context is not a current repair source")
	}
}
