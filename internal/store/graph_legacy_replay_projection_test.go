package store

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
)

func TestGraphProjectionPreservesIndeterminateMalformedCreationReceipts(t *testing.T) {
	for _, test := range []string{"valid", "invalid JSON", "object links", "short digest", "nonhex digest", "mismatched revision"} {
		t.Run(test, func(t *testing.T) {
			f := newGraphFixture(t, true)
			result := writeUncitedLegacyRelationship(t, f, true, "", nil)
			update := make(map[string]any)
			switch test {
			case "invalid JSON":
				update["payload"] = "{"
			case "object links":
				payload, err := json.Marshal(map[string]any{
					"revision": result.Revision,
					"links":    map[string]graph.LinkResult{"not-an-array": result.Links[0]},
				})
				if err != nil {
					t.Fatal(err)
				}
				update["payload"] = string(payload)
			case "short digest":
				update["request_hash"] = "deadbeef"
			case "nonhex digest":
				update["request_hash"] = strings.Repeat("g", 64)
			case "mismatched revision":
				body := result
				body.Revision++
				payload, err := json.Marshal(body)
				if err != nil {
					t.Fatal(err)
				}
				update["payload"] = string(payload)
			}
			if len(update) != 0 {
				if err := f.s.DB().Model(&GraphRevision{}).Where("owner_id = ? AND revision = ?", f.owner, result.Revision).UpdateColumns(update).Error; err != nil {
					t.Fatal(err)
				}
			}
			valid := test == "valid"
			for _, query := range []GraphQuery{{All: true}, {ID: result.Subjects[0].ID}} {
				view := f.read(query)
				if len(view.Links) != 1 || view.Links[0].ID != result.Links[0].ID {
					t.Fatalf("snapshot did not retain the original relationship: %d links", len(view.Links))
				}
				if view.Links[0].UnverifiedLegacyReplay != valid {
					t.Errorf("legacy provenance flag = %t, want %t", view.Links[0].UnverifiedLegacyReplay, valid)
				}
			}
			if _, err := f.s.MergeTaskGraph(t.Context(), f.owner, f.project); err != nil {
				t.Fatal(err)
			}
			project, err := f.s.ReadGraph(t.Context(), f.project, GraphQuery{All: true})
			if err != nil {
				t.Fatal(err)
			}
			wantLinks := 1
			if valid {
				wantLinks = 0
			}
			source := f.read(GraphQuery{All: true})
			if len(project.Links) != wantLinks || len(project.Subjects) != 2 ||
				len(source.Links) != 1 || source.Links[0].ID != result.Links[0].ID {
				t.Errorf("merge projected %d links, want %d, while retaining the source", len(project.Links), wantLinks)
			}
		})
	}
}

func TestGraphReceiptSQLFailureRefusesSnapshotAndLeavesProjectUntouched(t *testing.T) {
	f := newGraphFixture(t, true)
	original := writeUncitedLegacyRelationship(t, f, true, "", nil)
	// Removing just the digest column lets the revision and curation reads
	// succeed so SQLite's failure occurs at the classification query.
	if err := f.s.DB().Exec("ALTER TABLE graph_revisions RENAME COLUMN request_hash TO unavailable_hash").Error; err != nil {
		t.Fatal(err)
	}
	view, err := f.s.ReadGraph(t.Context(), f.owner, GraphQuery{All: true})
	if err == nil || !strings.Contains(err.Error(), "request_hash") || len(view.Links) != 0 {
		t.Fatalf("snapshot did not refuse the classification read failure: links=%d err=%v", len(view.Links), err)
	}
	if _, err := f.s.MergeTaskGraph(t.Context(), f.owner, f.project); err == nil || !strings.Contains(err.Error(), "request_hash") {
		t.Fatalf("merge did not refuse the classification read failure: %v", err)
	}
	if err := f.s.DB().Exec("ALTER TABLE graph_revisions RENAME COLUMN unavailable_hash TO request_hash").Error; err != nil {
		t.Fatal(err)
	}
	project, err := f.s.ReadGraph(t.Context(), f.project, GraphQuery{All: true})
	if err != nil || project.Revision != 0 || len(project.Subjects)+len(project.Links)+len(project.Todos) != 0 {
		t.Fatalf("failed merge changed the destination: revision=%d err=%v", project.Revision, err)
	}
	task := f.read(GraphQuery{All: true})
	if task.Revision != original.Revision || len(task.Links) != 1 || task.Links[0].ID != original.Links[0].ID || !task.Links[0].UnverifiedLegacyReplay {
		t.Fatal("failed merge changed the source or lost its provenance")
	}
}

func writeUncitedLegacyRelationship(t *testing.T, f *graphFixture, replay bool, mode string, change func(*GraphCaller, *graph.Batch)) graph.Result {
	t.Helper()
	if err := f.s.DB().Model(f.turn).Updates(map[string]any{"graph_replay": replay, "graph_replay_mode": mode}).Error; err != nil {
		t.Fatal(err)
	}
	caller := f.caller(f.thread, f.turn, "manager")
	caller.ReceiptKey = fmt.Sprintf("%x", sha256.Sum256([]byte(f.turn.ID)))
	batch := graph.Batch{
		Subjects: []graph.SubjectInput{
			{Ref: "report", Kind: "repo", Attrs: map[string]any{"path": "example/projection-report"}},
			{Ref: "review", Kind: "repo", Attrs: map[string]any{"path": "example/projection-review"}},
		},
		Links: []graph.LinkInput{{From: "report", To: "review", Rel: "derived_from"}},
		Todos: []graph.TodoInput{{Title: "Review retained notes", About: "report"}},
	}
	if change != nil {
		change(&caller, &batch)
	}
	if caller.ReceiptKey != "" {
		var err error
		caller.ReceiptHash, err = HashGraphBatch(batch)
		if err != nil {
			t.Fatal(err)
		}
	}
	result, replayed, err := f.s.ApplyGraph(t.Context(), caller, batch)
	if err != nil || replayed || len(result.Links) != 1 {
		t.Fatalf("fixture relationship changed unexpectedly: replayed=%t links=%d err=%v", replayed, len(result.Links), err)
	}
	return result
}

// Read the wire field. Old clients can ignore an optional response field.
func hasUnverifiedLegacyReplayFlag(t *testing.T, link GraphLink) bool {
	t.Helper()
	var wire struct {
		Unverified bool `json:"unverified_legacy_replay"`
	}
	body, err := json.Marshal(link)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(body, &wire); err != nil {
		t.Fatal(err)
	}
	return wire.Unverified
}

func TestGraphReadsDistinguishUnverifiedLegacyReplayRelationships(t *testing.T) {
	for _, tc := range []struct {
		name   string
		replay bool
		mode   string
		change func(*graphFixture, *GraphCaller, *graph.Batch)
		damage func(*graphFixture, graph.Result)
		want   bool
	}{
		{name: "exact legacy creation", replay: true, want: true},
		{name: "uncited ordinary creation"},
		{name: "current local replay", replay: true, mode: "local"},
		{name: "current semantic replay", replay: true, mode: "semantic"},
		{name: "agent absent", replay: true, change: func(_ *graphFixture, caller *GraphCaller, _ *graph.Batch) { caller.AgentID = "" }},
		{name: "receipt absent", replay: true, change: func(_ *graphFixture, caller *GraphCaller, _ *graph.Batch) { caller.ReceiptKey = "" }},
		{name: "independent evidence", replay: true, change: func(f *graphFixture, _ *GraphCaller, b *graph.Batch) {
			b.Evidence = []graph.Evidence{f.event(f.thread, f.turn, "The source independently records the inputs.")}
		}},
		{name: "wrong receipt endpoints", replay: true, damage: func(f *graphFixture, r graph.Result) {
			r.Links[0].From, r.Links[0].To = r.Links[0].To, r.Links[0].From
			body, err := json.Marshal(r)
			if err != nil {
				f.t.Fatal(err)
			}
			if err := f.s.DB().Model(&GraphRevision{}).Where("owner_id = ? AND revision = ?", f.owner, r.Revision).UpdateColumn("payload", string(body)).Error; err != nil {
				f.t.Fatal(err)
			}
		}},
		{name: "missing receipt hash", replay: true, damage: func(f *graphFixture, r graph.Result) {
			if err := f.s.DB().Model(&GraphRevision{}).Where("owner_id = ? AND revision = ?", f.owner, r.Revision).UpdateColumn("request_hash", "").Error; err != nil {
				f.t.Fatal(err)
			}
		}},
		{name: "todo attribution preserved", replay: true, damage: func(f *graphFixture, r graph.Result) {
			if err := f.s.DB().Model(&GraphLink{}).Where("id = ?", r.Links[0].ID).UpdateColumn("found_by_todo", r.Todos[0].ID).Error; err != nil {
				f.t.Fatal(err)
			}
		}},
		{name: "historical version not classified", replay: true, damage: func(f *graphFixture, r graph.Result) {
			if err := f.s.DB().Model(&GraphLink{}).Where("id = ?", r.Links[0].ID).UpdateColumn("status", graph.LinkSuperseded).Error; err != nil {
				f.t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newGraphFixture(t, false)
			f.apply(graph.Batch{Subjects: []graph.SubjectInput{{
				Kind: "repo", Attrs: map[string]any{"path": "example/projection-archive"},
			}}})
			r := writeUncitedLegacyRelationship(t, f, tc.replay, tc.mode, func(c *GraphCaller, b *graph.Batch) {
				if tc.change != nil {
					tc.change(f, c, b)
				}
			})
			if tc.damage != nil {
				tc.damage(f, r)
			}
			for _, q := range []GraphQuery{
				{All: true, IncludeHistory: true},
				{Text: "projection", Limit: 2, IncludeHistory: true},
				{ID: r.Subjects[0].ID, IncludeHistory: tc.name == "historical version not classified"},
				{ID: r.Subjects[1].ID, IncludeHistory: true},
			} {
				view := f.read(q)
				if q.Limit == 2 && (!view.More || view.Total != 3) {
					t.Fatal("fixture did not reach the partial-page read")
				}
				if len(view.Links) != 1 || view.Links[0].ID != r.Links[0].ID {
					t.Fatalf("projection lost the original relationship: links=%d", len(view.Links))
				}
				if got := hasUnverifiedLegacyReplayFlag(t, view.Links[0]); got != tc.want {
					t.Errorf("legacy replay classification=%t, want %t", got, tc.want)
				}
			}
		})
	}
}

func TestTaskMergePromotesLegacyRelationshipOnlyAfterEvidenceArrives(t *testing.T) {
	f := newGraphFixture(t, true)
	r := writeUncitedLegacyRelationship(t, f, true, "", nil)
	readProject := func() GraphView {
		t.Helper()
		view, err := f.s.ReadGraph(t.Context(), f.project, GraphQuery{All: true})
		if err != nil {
			t.Fatal(err)
		}
		return view
	}
	merge := func(changed bool) {
		t.Helper()
		result, err := f.s.MergeTaskGraph(t.Context(), f.owner, f.project)
		if err != nil || result.Changed != changed {
			t.Fatalf("merge changed=%t, want %t, err=%v", result.Changed, changed, err)
		}
	}
	before := f.read(GraphQuery{All: true})
	merge(true)
	project := readProject()
	if len(project.Subjects) != 2 || len(project.Todos) != 1 || len(project.Links) != 0 {
		t.Fatalf("merge failed to preserve only the source records: subjects=%d todos=%d links=%d", len(project.Subjects), len(project.Todos), len(project.Links))
	}
	merge(false)
	if after := f.read(GraphQuery{All: true}); !reflect.DeepEqual(before, after) {
		t.Fatal("project merge changed the source task")
	}

	cite := f.event(f.thread, f.turn, "The review was derived from the report.")
	f.apply(graph.Batch{
		Evidence: []graph.Evidence{cite},
		Links:    []graph.LinkInput{{From: r.Subjects[0].ID, To: r.Subjects[1].ID, Rel: r.Links[0].Rel}},
	})
	after := f.read(GraphQuery{All: true})
	if len(after.Links) != 1 || after.Links[0].ID != r.Links[0].ID || hasUnverifiedLegacyReplayFlag(t, after.Links[0]) || len(after.Links[0].Evidence) != 1 {
		t.Fatal("independent evidence failed to verify the original stored edge")
	}
	merge(true)
	project = readProject()
	if len(project.Subjects) != 2 || len(project.Todos) != 1 || len(project.Links) != 1 ||
		len(project.Links[0].Evidence) != 1 || project.Links[0].Evidence[0].Unavailable ||
		hasUnverifiedLegacyReplayFlag(t, project.Links[0]) {
		t.Fatalf("later merge lost cited findings: subjects=%d todos=%d links=%d", len(project.Subjects), len(project.Todos), len(project.Links))
	}
	merge(false)
}

func TestGraphAliasKeepsIndependentRelationshipAndDropsUnverifiedAttributes(t *testing.T) {
	f := newGraphFixture(t, true)
	legacy := writeUncitedLegacyRelationship(t, f, true, "", func(_ *GraphCaller, b *graph.Batch) {
		b.Subjects[1] = graph.SubjectInput{Ref: "review", Kind: "address", Attrs: map[string]any{"address": "192.0.2.40"}}
		b.Links[0].Attrs = map[string]any{"obsolete": "unsupported legacy detail"}
	})
	fresh := &Turn{ThreadID: f.thread.ID, ProjectID: f.project, GraphTools: true}
	if err := f.s.CreateTurn(fresh); err != nil {
		t.Fatal(err)
	}
	cited, _, err := f.s.ApplyGraph(t.Context(), f.caller(f.thread, fresh, "manager"), graph.Batch{
		Evidence: []graph.Evidence{f.event(f.thread, fresh, "The server is recorded in the asset register.")},
		Subjects: []graph.SubjectInput{{Ref: "verified", Kind: "ip", Attrs: map[string]any{"ip": "192.0.2.40"}}},
		Links: []graph.LinkInput{{From: legacy.Subjects[0].ID, To: "verified", Rel: legacy.Links[0].Rel,
			Attrs: map[string]any{"detail": "recorded by the asset register"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	check := func(view GraphView) {
		t.Helper()
		if len(view.Links) != 1 {
			t.Fatalf("projection retained %d links for one relationship", len(view.Links))
		}
		link := view.Links[0]
		if hasUnverifiedLegacyReplayFlag(t, link) || len(link.Evidence) != 1 || link.Evidence[0].Unavailable ||
			len(link.Attrs) != 1 || link.Attrs["detail"] == nil {
			t.Fatal("an uncited alias replaced or contaminated an independently cited relationship")
		}
	}
	for _, q := range []GraphQuery{
		{All: true},
		{ID: legacy.Subjects[0].ID},
		{ID: legacy.Subjects[1].ID},
		{ID: cited.Subjects[0].ID},
	} {
		check(f.read(q))
	}
	if _, err := f.s.MergeTaskGraph(t.Context(), f.owner, f.project); err != nil {
		t.Fatal(err)
	}
	view, err := f.s.ReadGraph(t.Context(), f.project, GraphQuery{All: true})
	if err != nil {
		t.Fatal(err)
	}
	check(view)
}
