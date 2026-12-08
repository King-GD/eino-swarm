package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestBasicGraphFiltersOnlyInvalidSubjectProposals(t *testing.T) {
	const original = "Oak Field shipped one crate. See https://forge.example.team/research/notes and crew/records."
	source := store.GraphCitationSource{Text: original, Seq: 4}
	batches, refused := graphStageSubjects(source, []graphStageSubject{
		{Kind: "company", Attrs: map[string]any{"name": "Oak Field"}, Quote: "Oak Field shipped one crate."},
		{Kind: "repo", Attrs: map[string]any{"url": "https://forge.example.team/research/notes"}, Quote: "https://forge.example.team/research/notes"},
		{Kind: "repo", Attrs: map[string]any{"url": "crew/records"}, Quote: "crew/records"},
		{Kind: "repo", Attrs: map[string]any{"url": "crew/records", "credential": "unusable"}, Quote: "crew/records"},
		{Kind: "company", Attrs: map[string]any{"name": "Bright Studio"}, Quote: "Oak Field shipped one crate."},
		{Kind: "company", Attrs: map[string]any{"name": "Oak Field", "alias": "arbitrary field"}, Quote: "Oak Field shipped one crate."},
		{Kind: "repo", Attrs: map[string]any{"path": "https://forge.example.team/research/notes"}, Quote: "https://forge.example.team/research/notes"},
		{Kind: "repo", Attrs: map[string]any{"url": "notes"}, Quote: "notes and"},
		{Kind: "repo", Attrs: map[string]any{"vcs": "git"}, Quote: "crew/records"},
	})
	if len(batches) != 3 || refused != 6 {
		t.Fatalf("wanted three independent valid entries: %d accepted and %d refused", len(batches), refused)
	}
	if batches[1].Subjects[0].Attrs["url"] == nil || batches[2].Subjects[0].Attrs["path"] != "crew/records" || batches[2].Subjects[0].Attrs["url"] != nil {
		t.Fatalf("a full address and a hostless path have distinct identities: %+v", batches)
	}
	for _, raw := range []string{"folder//repo", "folder/../repo", "folder/team repo"} {
		if attrs := graphStageRepoPath("repo", map[string]any{"url": raw}); attrs["url"] != raw || attrs["path"] != nil {
			t.Fatalf("a malformed value should not become a path: %+v", attrs)
		}
	}
	if graphStageQuote("empty", " ") || graphStageQuote(original, strings.Repeat("x", graph.MaxCitationQuote+1)) {
		t.Fatal("an unusable citation can never support a node")
	}
}

func TestBasicGraphStageFailureKeepsCancellationAndAdmission(t *testing.T) {
	ctx, cancel := context.WithCancelCause(t.Context())
	interrupted := errors.New("user interrupted replay")
	cancel(interrupted)
	for _, err := range []error{ErrGraphDisabled, store.ErrNotFound, graph.ErrInvalid} {
		if got := graphStageFailure(ctx, 5, err); !errors.Is(got, interrupted) {
			t.Fatalf("stop must take precedence over a late response error: %v", got)
		}
	}
	for _, err := range []error{ErrGraphDisabled, store.ErrNotFound} {
		if got := graphStageFailure(t.Context(), 5, err); got != err {
			t.Fatalf("a lost owner or graph setting must stop replay: %v", got)
		}
	}
	if got := graphStageFailure(t.Context(), 5, graph.ErrInvalid); !errors.Is(got, graph.ErrInvalid) {
		t.Fatalf("an invalid proposal should identify the incomplete source: %v", got)
	}
}

func TestBasicGraphDeduplicatesCommittedSubjectHandlesAndRelationships(t *testing.T) {
	const original = "Oak Field supplies Bay Repairs."
	source := store.GraphCitationSource{Text: original, Seq: 2}
	options, known := graphStageOptions(original, []graph.SubjectResult{
		{ID: "oak", Kind: "company", Name: "Oak Field"},
		{ID: "oak", Kind: "company", Name: "Oak Field"},
		{ID: "bay", Kind: "company", Name: "Bay Repairs"},
		{Kind: "company", Name: "No committed node"},
	}, nil)
	if len(options) != 2 || options[0].Name != "Bay Repairs" || options[1].Name != "Oak Field" {
		t.Fatalf("only committed identities may be offered to the model: %+v", options)
	}
	batches, refused := graphStageLinks(source, known, []graphStageLink{
		{From: "s2", To: "s1", Rel: "supplies", Quote: original},
		{From: "s2", To: "s1", Rel: "SUPPLIES", Quote: original},
		{From: "s1", To: "s1", Rel: "owns", Quote: original},
		{From: "s2", To: "missing", Rel: "supplies", Quote: original},
	})
	if len(batches) != 1 || refused != 2 || batches[0].Links[0].From != "oak" || batches[0].Links[0].To != "bay" {
		t.Fatalf("a relationship must resolve two distinct durable handles: %+v, %d refused", batches, refused)
	}
	names := graphStageNames("青石工作室（简称青石社）供货给沿海仓库。", "青石工作室")
	if len(names) != 2 || names[1] != "青石社" {
		t.Fatalf("explicit alias was discarded: %+v", names)
	}
	if names := graphStageNames("Oak Field (called Harbor Works", "Oak Field"); len(names) != 1 {
		t.Fatalf("an incomplete alias declaration was accepted: %+v", names)
	}
}

func TestBasicGraphOnlyCollapsesAnExplicitAliasWhenItsOriginalIdentityIsPresent(t *testing.T) {
	const original = "青石设备股份有限公司（下文简称「青石设备」）托管青石页面。文件目录另有一项。"
	source := store.GraphCitationSource{Text: original, Seq: 8}
	canonical := graphStageSubject{Kind: "company", Attrs: map[string]any{"name": "青石设备股份有限公司"}, Quote: "青石设备股份有限公司"}
	alias := graphStageSubject{Kind: "person", Attrs: map[string]any{"name": "青石设备"}, Quote: "下文简称「青石设备」"}
	batches, refused := graphStageSubjects(source, []graphStageSubject{alias, canonical})
	if len(batches) != 1 || refused != 0 || batches[0].Subjects[0].Kind != "company" || batches[0].Subjects[0].Attrs["name"] != "青石设备股份有限公司" {
		t.Fatalf("a named alias must not become an extra subject in a different kind: %+v, %d refused", batches, refused)
	}
	batches, refused = graphStageSubjects(source, []graphStageSubject{alias})
	if len(batches) != 1 || refused != 0 || batches[0].Subjects[0].Kind != "person" {
		t.Fatalf("an alias alone must not cause a host-invented type: %+v, %d refused", batches, refused)
	}
	const ambiguous = "南岸团队（以下简称简报组）；北岸协会（以下简称简报组）。"
	if alias := graphStageDeclaredAliases(ambiguous, []string{"南岸团队", "北岸协会"})["简报组"]; alias != "" {
		t.Fatalf("ambiguous shorthand was assigned to %q", alias)
	}
}

func TestBasicGraphDoesNotOfferAnAliasExtensionClaimedByAnotherSubject(t *testing.T) {
	queue := graph.SubjectResult{ID: "delivery", Kind: "company", Name: "Delivery Queue"}
	for _, tc := range []struct {
		name, text string
		other      graph.SubjectResult
	}{
		{"exact name", "DQ (called Work Queue) forwards work.", graph.SubjectResult{ID: "separate", Kind: "company", Name: "Work Queue"}},
		{"competing declaration", "DQ (called Work Queue) forwards work. Backup Queue (called Work Queue) stores work.", graph.SubjectResult{ID: "separate", Kind: "company", Name: "Backup Queue"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			options, _ := graphStageOptions(tc.text, []graph.SubjectResult{queue, tc.other}, map[string]graph.SubjectResult{"dq": queue})
			for _, option := range options {
				if option.Name == queue.Name && !slices.Equal(option.Aliases, []string{"dq"}) {
					t.Fatalf("an alias extension claimed by another subject was offered for %s: %v", option.Name, option.Aliases)
				}
			}
		})
	}
}
