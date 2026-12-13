package store

import (
	"context"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
)

func TestGraphReadStampIncludesEvidenceOnlyFromTheSelectedOwner(t *testing.T) {
	fixture := newGraphFixture(t, true)
	stamp := func(project bool) string {
		t.Helper()
		owner := fixture.owner
		if project {
			owner = fixture.project
		}
		key, err := fixture.s.GraphReadStamp(t.Context(), owner, project)
		if err != nil || key == "" {
			t.Fatalf("missing stamp: %v", err)
		}
		return key
	}
	task, project := stamp(false), stamp(true)
	citation := fixture.event(fixture.thread, fixture.turn, "Found a record")
	if task == stamp(false) || project != stamp(true) {
		t.Fatal("unmerged source must invalidate only its task")
	}
	fixture.apply(graph.Batch{Evidence: []graph.Evidence{citation}, Subjects: []graph.SubjectInput{
		{Kind: "company", Attrs: map[string]any{"name": "Documented"}, Status: graph.StatusConfirmed},
	}})
	if _, err := fixture.s.MergeTaskGraph(t.Context(), fixture.owner, fixture.project); err != nil {
		t.Fatal(err)
	}
	merged := stamp(true)
	if merged == project {
		t.Fatal("merge retained the previous validator")
	}
	fixture.event(fixture.thread, fixture.turn, "Follow-up")
	if merged == stamp(true) {
		t.Fatal("reviewed project source did not invalidate the validator")
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if key, err := fixture.s.GraphReadStamp(cancelled, fixture.owner, false); err == nil || key != "" {
		t.Fatal("failed read issued a validator")
	}
}

func TestMergedGraphTracksOnlyExplicitlyPromotedEvidence(t *testing.T) {
	fixture := newGraphFixture(t, true)
	evidence := fixture.event(fixture.thread, fixture.turn, "Checked both organizations")
	evidence.TurnID = fixture.turn.ID
	fixture.apply(graph.Batch{Evidence: []graph.Evidence{evidence}, Subjects: []graph.SubjectInput{
		{Kind: "company", Ref: "left", Attrs: map[string]any{"name": "Workshop"}, Status: graph.StatusConfirmed},
		{Kind: "company", Ref: "right", Attrs: map[string]any{"name": "Northfield"}, Status: graph.StatusConfirmed},
		{Kind: "company", Ref: "lead", Attrs: map[string]any{"name": "Unconfirmed"}},
	}, Links: []graph.LinkInput{{From: "left", To: "right", Rel: "owns"}, {From: "left", To: "lead", Rel: "observed"}}})
	if before, err := fixture.s.MergedGraph(t.Context(), fixture.project); err != nil || len(before.Versions) > 0 {
		t.Fatalf("unmerged sources leaked: %v", err)
	}
	if _, err := fixture.s.MergeTaskGraph(t.Context(), fixture.owner, fixture.project); err != nil {
		t.Fatal(err)
	}
	merged, err := fixture.s.MergedGraph(t.Context(), fixture.project)
	if err != nil || len(merged.Versions) != 5 || !merged.Threads[fixture.owner] ||
		len(merged.View.Links) != 1 || merged.Versions[merged.View.Links[0].ID] != merged.View.Links[0].Version {
		t.Fatalf("lost the link or its revision: %+v err=%v", merged, err)
	}
	if len(merged.View.Subjects) != 2 || merged.View.Subjects[0].Attrs != nil || merged.View.Links[0].Attrs != nil {
		t.Fatal("prompt retrieval materialized graph attributes")
	}
	if err := fixture.s.db.Model(&GraphRevision{}).Where("owner_id = ?", fixture.project).UpdateColumn("payload", "broken").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.s.MergedGraph(t.Context(), fixture.project); err == nil {
		t.Fatal("invalid merge authorized recall")
	}
}
