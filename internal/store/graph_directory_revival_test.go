package store

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"gorm.io/gorm"
)

const revivalDirectory = "/case/archive"
const revivalOldFile = revivalDirectory + "/original.txt"
const revivalDirectoryObservation = "The directory " + revivalDirectory + " was inspected."

func TestDescendantOnlyEvidenceCannotReviveALegacyDirectory(t *testing.T) {
	for _, mode := range []string{"path identity", "by id", "unrelated link", "to-do reference"} {
		t.Run(mode, func(t *testing.T) {
			f, legacy := newDirectoryRevivalFixture(t)
			id := legacy.Subjects[1].ID
			before := rawDirectoryForRevivalTest(t, f, id)
			const newFile = revivalDirectory + "/new.txt"
			event := directoryRevivalRead(f, "new-read", newFile)
			cite := []graph.Citation{{SourceRef: event.Seq, Quote: newFile}}
			// A rejected reference must roll back an independently valid file in
			// that same transaction, without touching the original replay row.
			batch := graph.Batch{Subjects: []graph.SubjectInput{{
				Ref: "new-file", Kind: "file", Attrs: map[string]any{"path": newFile}, Citations: cite,
			}}}
			switch mode {
			case "path identity":
				batch.Subjects = append(batch.Subjects, graph.SubjectInput{Kind: "file", Attrs: map[string]any{"path": revivalDirectory}, Citations: cite})
			case "by id":
				batch.Subjects = append(batch.Subjects, graph.SubjectInput{ID: id, Version: before.Version, Status: graph.StatusConfirmed, Citations: cite})
			case "unrelated link":
				batch.Links = []graph.LinkInput{{From: "new-file", To: id, Rel: "mentioned_with", Citations: cite}}
			case "to-do reference":
				batch.Todos = []graph.TodoInput{{Title: "Check the archived records", About: id, Citations: cite}}
			}
			_, replayed, err := f.s.ApplyGraph(t.Context(), directoryRevivalCaller(f, "unproved-update"), batch)
			after := f.read(GraphQuery{All: true, Limit: -1})
			_, detailErr := f.s.ReadGraph(t.Context(), f.owner, GraphQuery{ID: id, IncludeHistory: true})
			if !errors.Is(err, graph.ErrInvalid) || replayed || after.Revision != legacy.Revision || after.Total != 1 ||
				len(after.Links)+len(after.Todos) != 0 || !errors.Is(detailErr, ErrGraphNotFound) ||
				!reflect.DeepEqual(before, rawDirectoryForRevivalTest(t, f, id)) {
				t.Fatalf("descendant-only write escaped the legacy directory boundary: err=%v replayed=%t rev=%d visible=%d links=%d todos=%d detail=%v",
					err, replayed, after.Revision, after.Total, len(after.Links), len(after.Todos), detailErr)
			}
		})
	}
}

func TestLegacyDirectoryRefusesWritesWhenReceiptProvenanceCannotBeRead(t *testing.T) {
	f, legacy := newDirectoryRevivalFixture(t)
	id := legacy.Subjects[1].ID
	before := rawDirectoryForRevivalTest(t, f, id)
	const newFile = revivalDirectory + "/new.txt"
	observed := directoryRevivalRead(f, "blocked-lookup", newFile)
	cause := errors.New("fixture: directory provenance query failed")
	if err := f.s.db.Callback().Query().After("gorm:query").Register("directory-test:provenance-error", func(tx *gorm.DB) {
		query := tx.Statement.SQL.String()
		if strings.Contains(query, "AS replay_candidate") && strings.Contains(query, "name, evidence") {
			_ = tx.AddError(cause)
		}
	}); err != nil {
		t.Fatal(err)
	}
	_, replayed, err := f.s.ApplyGraph(t.Context(), directoryRevivalCaller(f, "blocked-write"), graph.Batch{
		Subjects: []graph.SubjectInput{{ID: id, Version: before.Version, Status: graph.StatusConfirmed,
			Citations: []graph.Citation{{SourceRef: observed.Seq, Quote: newFile}}}},
	})
	revision, readErr := f.s.GraphRevisionOf(t.Context(), f.owner)
	if !errors.Is(err, cause) || replayed || readErr != nil || revision != legacy.Revision ||
		!reflect.DeepEqual(before, rawDirectoryForRevivalTest(t, f, id)) {
		t.Fatalf("directory lookup failure must roll back the requested update: err=%v replayed=%t rev=%d readErr=%v", err, replayed, revision, readErr)
	}
}

func TestDescendantOnlyEvidenceCannotReviveLegacyContainment(t *testing.T) {
	f, legacy := newDirectoryRevivalFixture(t)
	file, dir, edge := legacy.Subjects[0].ID, legacy.Subjects[1].ID, legacy.Links[0].ID
	// An existing to-do can intentionally show a directory without asserting
	// that the mechanical path-expansion link was independently observed.
	tracked := f.apply(graph.Batch{Todos: []graph.TodoInput{{Title: "Check the historical directory", About: dir}}})
	before := f.read(GraphQuery{All: true, Limit: -1, IncludeHistory: true})
	if before.Total != 2 || len(before.Links) != 0 || len(before.Todos) != 1 || before.Todos[0].About != dir {
		t.Fatalf("fixture must show the tracked directory while hiding containment: subjects=%d links=%d todos=%d", before.Total, len(before.Links), len(before.Todos))
	}
	oldEdge := rawContainmentForRevivalTest(t, f, edge)
	child := directoryRevivalRead(f, "fresh-read", revivalOldFile)
	cite := []graph.Citation{{SourceRef: child.Seq, Quote: revivalOldFile}}
	_, replayed, err := f.s.ApplyGraph(t.Context(), directoryRevivalCaller(f, "unproved-edge"), graph.Batch{
		Links: []graph.LinkInput{{From: file, To: dir, Rel: "in_directory", Citations: cite}},
	})
	after := f.read(GraphQuery{ID: file, IncludeHistory: true})
	if !errors.Is(err, graph.ErrInvalid) || replayed || after.Revision != tracked.Revision || len(after.Links) != 0 ||
		!reflect.DeepEqual(oldEdge, rawContainmentForRevivalTest(t, f, edge)) {
		t.Fatalf("descendant-only citation changed the legacy containment: err=%v replayed=%t rev=%d links=%d", err, replayed, after.Revision, len(after.Links))
	}
}

func TestLegacyContainmentNeedsTheExactMemberInAnOriginalListing(t *testing.T) {
	listingWithEntries := func(entries string) string {
		return fmt.Sprintf(`{"directory":%q,"entries":[%s]}`, revivalDirectory, entries)
	}
	listing := func(member string) string {
		return listingWithEntries(fmt.Sprintf(`{"name":%q,"type":"file"}`, member))
	}
	for _, mode := range []string{"tuple", "by id", "link edit"} {
		for _, tc := range []struct {
			name, observation string
			allow             bool
		}{
			{"exact member", listing("original.txt"), true},
			{"different member", listing("different.txt"), false},
			{"directory alone", revivalDirectoryObservation, false},
			{"duplicate member name field", listingWithEntries(`{"name":"different.txt","name":"original.txt","type":"file"}`), false},
			{"sibling has no name", listingWithEntries(`{"type":"file"},{"name":"original.txt"}`), false},
			{"sibling name is not a string", listingWithEntries(`{"name":42},{"name":"original.txt"}`), false},
			{"sibling is an array", listingWithEntries(`["another.txt"],{"name":"original.txt"}`), false},
		} {
			t.Run(mode+"/"+tc.name, func(t *testing.T) {
				f, legacy := newDirectoryRevivalFixture(t)
				dir := legacy.Subjects[1].ID
				old := rawContainmentForRevivalTest(t, f, legacy.Links[0].ID)
				observation := f.toolCitation("observe-directory", revivalDirectoryObservation, revivalDirectoryObservation)
				established := f.citedApply(directoryRevivalCaller(f, "establish-directory"), graph.Batch{Subjects: []graph.SubjectInput{{
					Kind: "file", Attrs: map[string]any{"path": revivalDirectory}, Citations: observation,
				}}}, nil)
				before := f.read(GraphQuery{All: true, Limit: -1, IncludeHistory: true})
				if established.Subjects[0].ID != dir || before.Total != 2 || len(before.Links) != 0 ||
					!reflect.DeepEqual(old, rawContainmentForRevivalTest(t, f, old.ID)) {
					t.Fatal("the independently observed folder must be visible while the mechanical relationship stays hidden")
				}
				child := directoryRevivalRead(f, "fresh-read", revivalOldFile)
				proof := f.toolCitation("listing-result", tc.observation, tc.observation)[0]
				citations := []graph.Citation{{SourceRef: child.Seq, Quote: revivalOldFile}, proof}
				batch := graph.Batch{}
				wantVersion := old.Version
				switch mode {
				case "tuple":
					batch.Links = []graph.LinkInput{{From: old.FromID, To: old.ToID, Rel: old.Rel, Citations: citations}}
				case "by id":
					batch.Links = []graph.LinkInput{{ID: old.ID, Version: old.Version, Status: graph.LinkCurrent, Citations: citations}}
				case "link edit":
					wantVersion++
					batch.LinkEdits = []graph.LinkEditInput{{ID: old.ID, Version: old.Version, Status: graph.LinkCurrent,
						Attrs: map[string]any{"detail": "The original file appeared in the listing."}, Citations: citations}}
				}
				result, replayed, err := f.s.ApplyGraph(t.Context(), directoryRevivalCaller(f, "reaffirm-containment"), batch)
				after := f.read(GraphQuery{All: true, Limit: -1, IncludeHistory: true})
				if !tc.allow {
					if !errors.Is(err, graph.ErrInvalid) || !strings.Contains(err.Error(), "directory relationship") || replayed ||
						after.Revision != established.Revision || len(after.Links) != 0 ||
						!reflect.DeepEqual(old, rawContainmentForRevivalTest(t, f, old.ID)) {
						t.Fatalf("member-free evidence changed the old relationship: err=%v rev=%d links=%d", err, after.Revision, len(after.Links))
					}
					return
				}
				if err != nil || replayed || after.Revision != established.Revision+1 || len(after.Links) != 1 ||
					len(result.Links) != 1 || result.Links[0].Created {
					t.Fatalf("exact listed member must support the original relationship: err=%v rev=%d links=%d", err, after.Revision, len(after.Links))
				}
				link := after.Links[0]
				if link.ID != old.ID || link.FromID != old.FromID || link.ToID != old.ToID || link.Status != graph.LinkCurrent || link.Version != wantVersion ||
					!slices.ContainsFunc(link.Evidence, func(e graph.Evidence) bool {
						return e.Seq == proof.SourceRef && e.Span != nil && e.Span.Start == 0 && e.Span.End == len(tc.observation)
					}) {
					t.Fatal("reaffirmation did not retain the old identity and exact listing evidence")
				}
				if mode == "link edit" && (len(link.History) != 1 || link.History[0].Version != old.Version || !reflect.DeepEqual(link.History[0].Evidence, old.Evidence)) {
					t.Fatal("versioned reaffirmation must preserve the mechanical edge's historical receipt")
				}
			})
		}
	}
}

func TestObservedDirectoryCanReviveItsIdentityAndBeReused(t *testing.T) {
	f, legacy := newDirectoryRevivalFixture(t)
	dir, edge := legacy.Subjects[1].ID, legacy.Links[0].ID
	child := directoryRevivalRead(f, "fresh-read", revivalOldFile)
	childCite := graph.Citation{SourceRef: child.Seq, Quote: revivalOldFile}
	observed := f.toolCitation("observe-directory", revivalDirectoryObservation, revivalDirectoryObservation)[0]
	oldEdge := rawContainmentForRevivalTest(t, f, edge)
	result := f.citedApply(directoryRevivalCaller(f, "observed-directory"), graph.Batch{Subjects: []graph.SubjectInput{{
		Kind: "file", Attrs: map[string]any{"path": revivalDirectory}, Citations: []graph.Citation{childCite, observed},
	}}}, nil)
	visible := f.read(GraphQuery{ID: dir, IncludeHistory: true})
	if len(result.Subjects) != 1 || result.Subjects[0].ID != dir || result.Subjects[0].Created || len(visible.Subjects) != 1 ||
		len(visible.Links) != 0 || !reflect.DeepEqual(oldEdge, rawContainmentForRevivalTest(t, f, edge)) ||
		!slices.ContainsFunc(visible.Subjects[0].Evidence, func(e graph.Evidence) bool { return e.Seq == observed.SourceRef && e.Span != nil }) {
		t.Fatal("the exact directory observation should revive the same ID without reviving its mechanical edge")
	}
	const newFile = revivalDirectory + "/new.txt"
	fresh := directoryRevivalRead(f, "another-file", newFile)
	remaining := []graph.Citation{{SourceRef: fresh.Seq, Quote: newFile}}
	result = f.citedApply(directoryRevivalCaller(f, "use-established-directory"), graph.Batch{
		Subjects: []graph.SubjectInput{
			{Ref: "new-file", Kind: "file", Attrs: map[string]any{"path": newFile}, Citations: remaining},
			{Ref: "directory", Kind: "file", Attrs: map[string]any{"path": revivalDirectory}, Citations: remaining},
		},
		Links: []graph.LinkInput{{From: "new-file", To: "directory", Rel: "in_directory", Citations: remaining}},
	}, nil)
	view := f.read(GraphQuery{All: true, Limit: -1})
	if len(result.Subjects) != 2 || result.Subjects[1].ID != dir || result.Subjects[1].Created ||
		view.Total != 3 || len(view.Links) != 1 || view.Links[0].ID == edge || view.Links[0].ToID != dir ||
		!reflect.DeepEqual(oldEdge, rawContainmentForRevivalTest(t, f, edge)) {
		t.Fatal("reuse of an independently established directory lost the identity, new relationship or old receipt")
	}
}

func TestObservedDirectoryCanBeReferencedByIDDuringAndAfterTheWrite(t *testing.T) {
	f, legacy := newDirectoryRevivalFixture(t)
	dir, oldEdge := legacy.Subjects[1].ID, legacy.Links[0].ID
	originalEdge := rawContainmentForRevivalTest(t, f, oldEdge)
	observation := f.toolCitation("inspect-directory", revivalDirectoryObservation, revivalDirectoryObservation)
	for _, name := range []string{"same-batch.txt", "next-batch.txt"} {
		path := revivalDirectory + "/" + name
		child := directoryRevivalRead(f, "read-"+name, path)
		proof := []graph.Citation{{SourceRef: child.Seq, Quote: path}}
		batch := graph.Batch{Subjects: []graph.SubjectInput{{
			Ref: "child", Kind: "file", Attrs: map[string]any{"path": path}, Citations: proof,
		}}}
		if name == "same-batch.txt" {
			// The original ID is already known to the caller. The just-written
			// independent observation must be effective for that raw reference.
			batch.Subjects = append(batch.Subjects, graph.SubjectInput{ID: dir, Citations: observation})
		}
		batch.Links = []graph.LinkInput{{From: "child", To: dir, Rel: "in_directory", Citations: proof}}
		result := f.citedApply(directoryRevivalCaller(f, "store-"+name), batch, nil)
		if len(result.Links) != 1 || result.Links[0].To != dir || result.Links[0].ID == oldEdge || !result.Links[0].Created {
			t.Fatalf("raw directory ID failed after an independent observation for %s", name)
		}
	}
	view := f.read(GraphQuery{All: true, Limit: -1, IncludeHistory: true})
	if view.Total != 4 || len(view.Links) != 2 || !reflect.DeepEqual(originalEdge, rawContainmentForRevivalTest(t, f, oldEdge)) {
		t.Fatal("raw ID reuse should preserve the supported relationships and leave the old one hidden")
	}
}

func newDirectoryRevivalFixture(t *testing.T) (*graphFixture, graph.Result) {
	t.Helper()
	f := newGraphFixture(t, false)
	old := directoryRevivalRead(f, "old-read", revivalOldFile)
	job := &Turn{ThreadID: f.owner, GraphReplay: true, GraphReplayMode: "local", GraphTools: true}
	if err := f.s.CreateTurn(job); err != nil {
		t.Fatal(err)
	}
	legacy := applyCurationReplay(t, f, job, old, false, graph.Batch{
		Subjects: []graph.SubjectInput{
			{Ref: "file", Kind: "file", Attrs: map[string]any{"path": revivalOldFile}},
			{Ref: "directory", Kind: "file", Attrs: map[string]any{"path": revivalDirectory}},
		},
		Links: []graph.LinkInput{{From: "file", To: "directory", Rel: "in_directory"}},
	})
	view := f.read(GraphQuery{All: true, Limit: -1})
	if view.Total != 1 || len(view.Links) != 0 || view.Subjects[0].ID != legacy.Subjects[0].ID {
		t.Fatal("fixture did not create a file with a projection-hidden legacy parent and containment")
	}
	return f, legacy
}

func directoryRevivalRead(f *graphFixture, callID, file string) Event {
	f.t.Helper()
	f.citationEvent(f.turn, "tool_call", callID, fmt.Sprintf("read({\"file_path\":%q})", file))
	return f.citationEvent(f.turn, "tool_result", callID, "encoding=utf-8 path="+file+" offset=1 limit=1\n1|Archived note.\n")
}

func directoryRevivalCaller(f *graphFixture, callID string) GraphCaller {
	return GraphCaller{ThreadID: f.owner, TurnID: f.turn.ID, AgentID: "manager", CurrentToolCallID: callID,
		RequireItemCitations: true, ToolEvidenceOnly: true}
}

func rawDirectoryForRevivalTest(t *testing.T, f *graphFixture, id string) GraphSubject {
	t.Helper()
	var raw GraphSubject
	if err := f.s.db.Take(&raw, "id = ?", id).Error; err != nil {
		t.Fatal(err)
	}
	return raw
}

func rawContainmentForRevivalTest(t *testing.T, f *graphFixture, id string) GraphLink {
	t.Helper()
	var raw GraphLink
	if err := f.s.db.Take(&raw, "id = ?", id).Error; err != nil {
		t.Fatal(err)
	}
	return raw
}
