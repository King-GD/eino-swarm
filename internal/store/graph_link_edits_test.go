package store

import (
	"reflect"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
)

func TestGraphLinkEditRollsBackAnUnverifiedReplacementAndKeepsStableResults(t *testing.T) {
	f := newGraphFixture(t, false)
	caller := GraphCaller{ThreadID: f.owner, TurnID: f.turn.ID, AgentID: "manager", CurrentToolCallID: "update", ToolEvidenceOnly: true}
	first := f.toolCitation("initial", "Archive maintained the older report.", "Archive maintained the older report.")
	initial := f.citedApply(caller, graph.Batch{
		Subjects: []graph.SubjectInput{
			{Ref: "team", Kind: "company", Attrs: map[string]any{"name": "Archive"}, Citations: first},
			{Ref: "report", Kind: "file", Attrs: map[string]any{"path": "/reports/older.md"}, Citations: first},
		},
		Links: []graph.LinkInput{{From: "team", To: "report", Rel: "maintains", Citations: first}},
	}, nil)
	current := f.toolCitation("replacement", "Archive now maintains the updated report instead.", "Archive now maintains the updated report instead.")
	oldLink := initial.Links[0]
	makeBatch := func(citations []graph.Citation, version int64) graph.Batch {
		return graph.Batch{
			Subjects:  []graph.SubjectInput{{Ref: "replacement", Kind: "file", Attrs: map[string]any{"path": "/reports/updated.md"}, Citations: current}},
			Links:     []graph.LinkInput{{From: oldLink.From, To: "replacement", Rel: "maintains", Citations: citations}},
			LinkEdits: []graph.LinkEditInput{{ID: oldLink.ID, Version: version, Status: graph.LinkSuperseded, Attrs: map[string]any{"detail": "The updated report replaced it"}, Citations: current}},
		}
	}
	for _, invalid := range []struct {
		batch graph.Batch
		want  error
	}{
		{makeBatch([]graph.Citation{{SourceRef: current[0].SourceRef, Quote: "invented quote"}}, oldLink.Version), graph.ErrInvalid},
		{makeBatch(current, oldLink.Version+1), graph.ErrConflict},
		{graph.Batch{LinkEdits: []graph.LinkEditInput{{ID: oldLink.ID, Version: oldLink.Version, Status: graph.LinkSuperseded}}}, graph.ErrInvalid},
	} {
		f.citedApply(caller, invalid.batch, invalid.want)
	}
	if before := f.read(GraphQuery{All: true, IncludeHistory: true}); len(before.Subjects) != 2 || len(before.Links) != 1 || before.Links[0].Status != graph.LinkCurrent || before.Revision != 1 {
		t.Fatalf("failed create/edit transaction changed a record: %+v", before)
	}
	batch := makeBatch(current, oldLink.Version)
	caller.ReceiptKey = "replace-link"
	caller.ReceiptHash, _ = HashGraphBatch(batch)
	result := f.citedApply(caller, batch, nil)
	if len(result.Links) != 2 || !result.Links[0].Created || result.Links[1].ID != oldLink.ID || result.Links[1].Version != 2 || result.Links[1].Status != graph.LinkSuperseded {
		t.Fatalf("link response lost stable create and edit slots: %+v", result.Links)
	}
	if replay, hit, err := f.s.ApplyGraph(t.Context(), caller, batch); err != nil || !hit || !reflect.DeepEqual(replay, result) {
		t.Fatalf("link edit receipt failed identical replay: %+v, %v, %v", replay, hit, err)
	}
	if live := f.read(GraphQuery{All: true}); len(live.Links) != 1 || live.Links[0].ID != result.Links[0].ID || live.Revision != 2 {
		t.Fatalf("current graph kept the old relationship: %+v", live)
	}
	history := f.read(GraphQuery{All: true, IncludeHistory: true})
	if len(history.Links) != 2 || len(history.Links[0].History) != 1 || history.Links[0].History[0].Status != graph.LinkCurrent {
		t.Fatalf("replacement erased the original assertion: %+v", history)
	}
}
