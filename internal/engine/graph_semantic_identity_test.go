package engine

import (
	"reflect"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
)

func TestGraphSemanticEndpointRepairsOnlyAnExactNamedLabel(t *testing.T) {
	for _, tc := range []struct {
		name, kind, label, quote string
		existing, slug           string
	}{
		{"same quoted label", "other", "Lantern Hall", "The sign says Lantern Hall.", "", "lantern_hall"},
		{"quoted location", "address", "Lantern Hall", "The sign says Lantern Hall.", "", "Lantern Hall"},
		{"already identified location", "address", "Lantern Hall", "The sign says Lantern Hall.", "North Hall", ""},
		{"embedded suffix", "other", "Lantern Hall", "Design Lantern Hallway.", "", ""},
		{"next exact mention", "other", "Lantern Hall", "The Lantern Hallway leads to Lantern Hall.", "", "lantern_hall"},
		{"embedded prefix", "other", "Lantern Hall", "MainLantern Hall is a different label.", "", ""},
		{"no literal evidence", "other", "Lantern Hall", "The hall was found.", "", ""},
		{"lowercase explanation", "other", "no booking", "There is no booking.", "", ""},
		{"syntactic explanation", "other", "The (Late) Report", "The (Late) Report was reviewed.", "", ""},
		{"not a spaced label", "other", "hall", "Check the hall.", "", ""},
		{"unrelated kind", "file", "Lantern Hall", "The sign says Lantern Hall.", "", ""},
		{"repeated whitespace", "other", "Lantern  Hall", "The sign says Lantern  Hall.", "", ""},
		{"over budget", "other", "The Office For District Morning Lantern Administration Building", "The Office For District Morning Lantern Administration Building", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			attrs := map[string]any{"name": tc.label}
			if tc.existing != "" {
				attrs["address"] = tc.existing
			}
			fact := graphSemanticFact{To: graphSemanticEntity{Kind: tc.kind, Attrs: attrs}, Citations: []graph.Citation{{SourceRef: 2, Quote: tc.quote}}}
			_, endpoint := (graphSemanticSource{}).semanticEndpoints(fact)
			expected := map[string]any{"name": tc.label}
			if tc.existing != "" {
				expected["address"] = tc.existing
			} else if tc.slug != "" && tc.kind == "address" {
				expected = map[string]any{"address": tc.slug}
			} else if tc.slug != "" {
				expected["name"] = tc.slug
			}
			if !reflect.DeepEqual(endpoint.Attrs, expected) || attrs["name"] != tc.label {
				t.Fatalf("unexpected endpoint identity: got %+v, wanted %+v", endpoint.Attrs, expected)
			}
		})
	}
}

func TestGraphPrimaryProofCannotChangeAnEndpointDerivedFromItsQuotation(t *testing.T) {
	var source graphSemanticSource
	fact := graphSemanticFact{
		From:      graphSemanticEntity{Kind: "other", Attrs: map[string]any{"name": "Pilot Board"}},
		To:        graphSemanticEntity{Kind: "other", Attrs: map[string]any{"name": "report"}},
		Citations: []graph.Citation{{SourceRef: 4, Quote: "Pilot Board reviewed the report."}},
	}
	from, to := source.semanticEndpoints(fact)
	reviewed := &graphReviewClaim{From: from, To: to}
	if !source.reviewEndpointsMatch(fact, reviewed) {
		t.Fatal("the original reviewed identity must remain valid")
	}
	fact.Citations = nil
	if source.reviewEndpointsMatch(fact, reviewed) {
		t.Fatal("a citation-bound endpoint must not receive alternative proof")
	}
	fact.Citations = []graph.Citation{{SourceRef: 3, Quote: "The pilot board reviewed the report."}}
	if source.reviewEndpointsMatch(fact, reviewed) {
		t.Fatal("a different quote must not change the approved identity")
	}
}
