package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
)

func TestLegacyDirectoryHistoryDoesNotRestoreUnprovedContainment(t *testing.T) {
	t.Run("supersession stays hidden", func(t *testing.T) {
		f, old, superseded := supersedeLegacyContainmentForHistory(t)
		checkMechanicalContainmentHidden(t, f, old, superseded)
	})
	t.Run("project merge keeps only the observed file", func(t *testing.T) {
		f, old, _ := supersedeLegacyContainmentForHistory(t)
		before := rawContainmentForRevivalTest(t, f, old.ID)
		project := &Project{Name: "Directory history projection"}
		if err := f.s.CreateProject(project); err != nil {
			t.Fatal(err)
		}
		if err := f.s.SetThreadProject(f.owner, project.ID); err != nil {
			t.Fatal(err)
		}
		merged, err := f.s.MergeTaskGraph(t.Context(), f.owner, project.ID)
		if err != nil || !merged.Changed || merged.OwnerID != project.ID {
			t.Fatalf("real task merge did not publish the project snapshot: result=%+v err=%v", merged, err)
		}
		view, err := f.s.ReadGraph(t.Context(), project.ID, GraphQuery{All: true, Limit: -1, IncludeHistory: true})
		if err != nil || view.Revision != merged.Revision || view.Total != 1 || len(view.Subjects) != 1 ||
			view.Subjects[0].Name != revivalOldFile || len(view.Links) != 0 {
			t.Fatalf("project merge copied the history-only directory topology: err=%v nodes=%d links=%d", err, view.Total, len(view.Links))
		}
		if !reflect.DeepEqual(before, rawContainmentForRevivalTest(t, f, old.ID)) {
			t.Fatal("project merge changed the task's raw superseded link or history")
		}
	})
	t.Run("metadata change stays hidden", func(t *testing.T) {
		f, old, previous := supersedeLegacyContainmentForHistory(t)
		const note = "The historical correction was annotated in the register."
		proof := f.toolCitation("supersession-metadata", note, note)
		result := f.citedApply(directoryRevivalCaller(f, "annotate-superseded"), graph.Batch{LinkEdits: []graph.LinkEditInput{{
			ID: old.ID, Version: 2, Status: graph.LinkSuperseded, Attrs: map[string]any{"detail": note}, Citations: proof,
		}}}, nil)
		stored := rawContainmentForRevivalTest(t, f, old.ID)
		if stored.Version != 3 || stored.Status != graph.LinkSuperseded || len(stored.History) != 2 ||
			stored.History[1].Status != graph.LinkSuperseded || result.Revision != previous+1 {
			t.Fatal("annotating a superseded row must retain both stored versions")
		}
		checkMechanicalContainmentHidden(t, f, old, result.Revision)
	})
	t.Run("unsupported current transition rolls back", func(t *testing.T) {
		f, old, superseded := supersedeLegacyContainmentForHistory(t)
		before := rawContainmentForRevivalTest(t, f, old.ID)
		const newFile = revivalDirectory + "/another.txt"
		file := directoryRevivalRead(f, "read-new-file", newFile)
		listing := fmt.Sprintf(`{"directory":%q,"entries":[{"name":"another.txt","type":"file"}]}`, revivalDirectory)
		wrongMember := f.toolCitation("wrong-member", listing, listing)
		batch := graph.Batch{Subjects: []graph.SubjectInput{{Kind: "file", Attrs: map[string]any{"path": newFile},
			Citations: []graph.Citation{{SourceRef: file.Seq, Quote: newFile}},
		}}, LinkEdits: []graph.LinkEditInput{{ID: old.ID, Version: before.Version, Status: graph.LinkCurrent, Citations: wrongMember}}}
		_, replayed, err := f.s.ApplyGraph(t.Context(), directoryRevivalCaller(f, "unsupported-current"), batch)
		current := f.read(GraphQuery{All: true, Limit: -1})
		if !errors.Is(err, graph.ErrInvalid) || replayed || current.Revision != superseded ||
			!reflect.DeepEqual(before, rawContainmentForRevivalTest(t, f, old.ID)) ||
			slices.ContainsFunc(current.Subjects, func(s GraphSubject) bool { return s.Name == newFile }) {
			t.Fatalf("unsupported current transition changed graph or history: err=%v rev=%d links=%d nodes=%d",
				err, current.Revision, len(current.Links), len(current.Subjects))
		}
		checkMechanicalContainmentHidden(t, f, old, superseded)
	})
	t.Run("exact member restores the same current relationship", func(t *testing.T) {
		f, old, _ := supersedeLegacyContainmentForHistory(t)
		before := rawContainmentForRevivalTest(t, f, old.ID)
		observation := f.toolCitation("observe-parent", revivalDirectoryObservation, revivalDirectoryObservation)
		directory := f.citedApply(directoryRevivalCaller(f, "observe-parent-write"), graph.Batch{Subjects: []graph.SubjectInput{{
			ID: old.ToID, Citations: observation,
		}}}, nil)
		listing := fmt.Sprintf(`{"directory":%q,"entries":[{"name":"original.txt","type":"file"}]}`, revivalDirectory)
		proof := f.toolCitation("exact-listing", listing, listing)
		result := f.citedApply(directoryRevivalCaller(f, "restore-current"), graph.Batch{LinkEdits: []graph.LinkEditInput{{
			ID: old.ID, Version: before.Version, Status: graph.LinkCurrent,
			Attrs: map[string]any{"detail": "The original file appears in the observed listing."}, Citations: proof,
		}}}, nil)
		current := f.read(GraphQuery{All: true, Limit: -1, IncludeHistory: true})
		if result.Revision != directory.Revision+1 || current.Total != 2 || len(current.Links) != 1 ||
			!slices.ContainsFunc(current.Subjects, func(s GraphSubject) bool { return s.ID == old.ToID }) {
			t.Fatalf("exact supported current relationship missing: nodes=%d links=%d rev=%d", current.Total, len(current.Links), current.Revision)
		}
		link := current.Links[0]
		if link.ID != old.ID || link.FromID != old.FromID || link.ToID != old.ToID || link.Version != 3 || link.Status != graph.LinkCurrent ||
			len(link.History) != 2 || link.History[0].Version != old.Version || link.History[0].Status != old.Status ||
			link.History[1].Version != before.Version || link.History[1].Status != before.Status ||
			!reflect.DeepEqual(link.History[0].Evidence, old.Evidence) || !reflect.DeepEqual(link.History[1].Evidence, before.Evidence) ||
			!slices.ContainsFunc(link.Evidence, func(e graph.Evidence) bool {
				return e.TurnID == f.turn.ID && e.Seq == proof[0].SourceRef && e.Span != nil && e.Span.Start == 0 && e.Span.End == len(listing)
			}) {
			t.Fatal("current transition must retain its exact listing, identity and both historical proofs")
		}

		// A later withdrawal must preserve this independently proved version
		// for history while removing the inactive edge from the regular graph.
		const removed = "The original file was removed from the observed directory."
		removal := f.toolCitation("removed-from-directory", removed, removed)
		withdrawn := f.citedApply(directoryRevivalCaller(f, "withdraw-proven-containment"), graph.Batch{LinkEdits: []graph.LinkEditInput{{
			ID: link.ID, Version: link.Version, Status: graph.LinkSuperseded,
			Attrs: map[string]any{"detail": removed}, Citations: removal,
		}}}, nil)
		current = f.read(GraphQuery{All: true, Limit: -1})
		historical := f.read(GraphQuery{All: true, Limit: -1, IncludeHistory: true})
		if current.Revision != withdrawn.Revision || current.Total != 2 || len(current.Links) != 0 ||
			len(historical.Links) != 1 || historical.Links[0].Status != graph.LinkSuperseded ||
			len(historical.Links[0].History) != 3 || !reflect.DeepEqual(historical.Links[0].History[2].Evidence, link.Evidence) {
			t.Fatal("withdrawing proven containment should retain the proven version only in history")
		}
	})
}

func supersedeLegacyContainmentForHistory(t *testing.T) (*graphFixture, GraphLink, int64) {
	t.Helper()
	f, initial := newDirectoryRevivalFixture(t)
	old := rawContainmentForRevivalTest(t, f, initial.Links[0].ID)
	const withdrawal = "Withdraw the previously copied containment record."
	proof := f.toolCitation("retire-containment", withdrawal, withdrawal)
	batch := graph.Batch{LinkEdits: []graph.LinkEditInput{{ID: old.ID, Version: old.Version, Status: graph.LinkSuperseded,
		Attrs: map[string]any{"detail": withdrawal}, Citations: proof,
	}}}
	caller := directoryRevivalCaller(f, "retire-containment-write")
	caller.ReceiptKey = "test-retire:" + old.ID
	var err error
	caller.ReceiptHash, err = HashGraphBatch(batch)
	if err != nil {
		t.Fatal(err)
	}
	result := f.citedApply(caller, batch, nil)
	stored := rawContainmentForRevivalTest(t, f, old.ID)
	if len(result.Links) != 1 || result.Links[0].ID != old.ID || stored.Status != graph.LinkSuperseded || stored.Version != 2 ||
		len(stored.History) != 1 || stored.History[0].Version != 1 || stored.History[0].Status != old.Status ||
		!reflect.DeepEqual(stored.History[0].Evidence, old.Evidence) || len(stored.Evidence) != 1 || stored.Evidence[0].Seq != proof[0].SourceRef {
		t.Fatal("legitimate withdrawal must retain the raw edge and versioned provenance")
	}
	var row GraphRevision
	var receipt graph.Result
	if err := f.s.db.Take(&row, "owner_id = ? AND request_key = ?", f.owner, caller.ReceiptKey).Error; err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(row.Payload), &receipt); err != nil || receipt.Revision != result.Revision ||
		len(receipt.Links) != 1 || receipt.Links[0].ID != old.ID || receipt.Links[0].Status != graph.LinkSuperseded || receipt.Links[0].Version != 2 {
		t.Fatalf("the durable withdrawal receipt lost the actual inactive edit: %v", err)
	}
	return f, old, result.Revision
}

func checkMechanicalContainmentHidden(t *testing.T, f *graphFixture, old GraphLink, revision int64) {
	t.Helper()
	for _, history := range []bool{false, true} {
		view := f.read(GraphQuery{All: true, Limit: -1, IncludeHistory: history})
		file := f.read(GraphQuery{ID: old.FromID, IncludeHistory: history})
		_, err := f.s.ReadGraph(t.Context(), f.owner, GraphQuery{ID: old.ToID, IncludeHistory: history})
		if view.Revision != revision || view.Total != 1 || len(view.Links) != 0 || len(file.Subjects) != 1 || len(file.Links) != 0 ||
			!errors.Is(err, ErrGraphNotFound) {
			t.Errorf("withdrawn legacy topology became visible: history=%t nodes=%d links=%d file-neighbors=%d detail=%v",
				history, view.Total, len(view.Links), len(file.Subjects), err)
		}
	}
}
