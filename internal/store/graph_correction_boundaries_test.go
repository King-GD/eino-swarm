package store

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"gorm.io/gorm"
)

// This reads the stored state independently of graph projection. A failed
// correction must also roll back keys and receipt rows that the UI cannot see.
func correctionStorageState(t *testing.T, f *graphFixture) any {
	t.Helper()
	var state struct {
		Subjects  []GraphSubject
		Keys      []GraphSubjectKey
		Links     []GraphLink
		Revisions []GraphRevision
	}
	for _, rows := range []any{&state.Subjects, &state.Keys, &state.Links, &state.Revisions} {
		if err := f.s.DB().Where("owner_id = ?", f.owner).Order("id").Find(rows).Error; err != nil {
			t.Fatal(err)
		}
	}
	return state
}

func assertCorrectionStorage(t *testing.T, f *graphFixture, before any) {
	t.Helper()
	if after := correctionStorageState(t, f); !reflect.DeepEqual(before, after) {
		t.Errorf("failed correction changed durable graph rows\nbefore: %+v\nafter: %+v", before, after)
	}
}

func TestHumanGraphCorrectionRejectsInvalidAndForeignEndpoints(t *testing.T) {
	f := newGraphFixture(t, false)
	foreign, foreignTurn := f.newTurn()
	foreignGraph, _, err := f.s.ApplyGraph(t.Context(), f.caller(foreign, foreignTurn, "manager"),
		graph.Batch{Subjects: []graph.SubjectInput{ip("192.0.2.44")}})
	if err != nil {
		t.Fatal(err)
	}
	raw := correctionStorageState(t, f)
	for _, tc := range []struct {
		name string
		edit func(*graph.Correction)
	}{
		{"unknown kind", func(c *graph.Correction) { c.From.Kind = "unregistered" }},
		{"unknown attribute", func(c *graph.Correction) { c.To.Attrs["unexpected"] = "unrecognized" }},
		{"missing identity", func(c *graph.Correction) { c.From.Attrs = map[string]any{"country": "BR"} }},
		{"prose endpoint", func(c *graph.Correction) {
			c.From = &graph.CorrectionEndpoint{Kind: "other", Attrs: map[string]any{"name": "This is an explanation"}}
		}},
		{"foreign endpoint", func(c *graph.Correction) { c.To = correctionID(foreignGraph.Subjects[0].ID) }},
		{"same endpoint", func(c *graph.Correction) { c.To = c.From }},
		{"oversized relationship", func(c *graph.Correction) { c.Rel = strings.Repeat("界", graph.MaxRel+1) }},
		{"oversized stored detail", func(c *graph.Correction) { c.Detail = strings.Repeat("x", graph.MaxLinkAttrSize) }},
		{"unrecognizable body", func(c *graph.Correction) { c.To.Attrs["name"] = make(chan int) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := correctionAdd(tc.name)
			tc.edit(&in)
			f.correct(in, graph.ErrInvalid)
			assertCorrectionStorage(t, f, raw)
		})
	}
	if _, err := f.s.ApplyGraphCorrection(t.Context(), "missing-task", correctionAdd("missing")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing task returned %v", err)
	}

	// A form can identify an existing endpoint by its ordinary attributes, but
	// combining keys from two stored nodes must produce a repairable conflict.
	prior := f.apply(graph.Batch{Subjects: []graph.SubjectInput{
		{Ref: "alpha", Kind: "app", Attrs: map[string]any{"name": "Alpha", "rule_id": "r1"}},
		{Ref: "beta", Kind: "app", Attrs: map[string]any{"name": "Beta", "rule_id": "r2"}},
	}, Links: []graph.LinkInput{{From: "alpha", To: "beta", Rel: "compares_with"}}})
	alpha, beta := prior.Subjects[0].ID, prior.Subjects[1].ID
	raw = correctionStorageState(t, f)
	ambiguous := correctionAdd("ambiguous")
	ambiguous.From = &graph.CorrectionEndpoint{Kind: "app", Attrs: map[string]any{"name": "Alpha", "rule_id": "r2"}}
	_, err = f.s.ApplyGraphCorrection(t.Context(), f.owner, ambiguous)
	var choices *graph.AmbiguousError
	if !errors.As(err, &choices) || len(choices.IDs) != 2 || !strings.Contains(err.Error(), alpha) || !strings.Contains(err.Error(), beta) {
		t.Fatalf("ambiguous reference did not report both stored subjects: %v", err)
	}
	assertCorrectionStorage(t, f, raw)
	ambiguous.From.Attrs["rule_id"] = "r1"
	accepted := f.correct(ambiguous, nil)
	view := f.read(GraphQuery{All: true})
	if len(view.Subjects) != 3 || len(view.Links) != 2 || !slices.ContainsFunc(view.Links, func(link GraphLink) bool {
		return link.ID == accepted.LinkID && link.FromID == alpha
	}) {
		t.Fatalf("resolution failed to reuse the selected subject: %+v", view)
	}
}

func TestHumanGraphCorrectionRejectsMaskedAndUnoriginalChatSources(t *testing.T) {
	f := newGraphFixture(t, false)
	other, _ := f.newTurn()
	replay := &Turn{ThreadID: f.owner, GraphReplay: true}
	if err := f.s.CreateTurn(replay); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		row  Event
	}{
		{"failed completion", Event{Kind: "done", Err: "generation failed", Text: "summary"}},
		{"forwarded completion", Event{Kind: "done", SourceThreadID: other.ID, Text: "summary"}},
		{"malformed persisted text", Event{Kind: "agent_message", Text: "summary\xff"}},
		{"generated replay message", Event{Kind: "agent_message", TurnID: replay.ID, Text: "summary"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := tc.row
			row.ThreadID = f.owner
			if row.TurnID == "" {
				row.TurnID = f.turn.ID
			}
			if err := f.s.AppendEvent(&row); err != nil {
				t.Fatal(err)
			}
			in := correctionAdd(tc.name)
			in.Source = &graph.CorrectionSource{TurnID: row.TurnID, Seq: row.Seq, Quote: "summary"}
			f.correct(in, graph.ErrInvalid)
		})
	}
	if view := f.read(GraphQuery{All: true}); view.Revision != 0 || len(view.Links) != 0 || len(view.Subjects) != 0 {
		t.Fatalf("a masked source created graph data: %+v", view)
	}
}

func TestHumanGraphCorrectionRefusesInvalidUndoAndRestoresWithdrawnIdentity(t *testing.T) {
	f := newGraphFixture(t, false)
	in := correctionAdd("add")
	initial := f.correct(in, nil)
	withdraw := f.correct(graph.Correction{RequestID: "withdraw", Action: graph.CorrectionWithdraw,
		LinkID: initial.LinkID, LinkVersion: initial.LinkVersion, Reason: "wrong item"}, nil)
	in.RequestID = "human-confirm"
	current := f.correct(in, nil)
	if current.LinkID != initial.LinkID || current.LinkVersion != withdraw.LinkVersion+1 {
		t.Fatalf("re-adding the same factual relationship duplicated its identity: %+v", current)
	}
	f.correct(graph.Correction{RequestID: "unknown-link", Action: graph.CorrectionEdit, LinkID: "lk_missing",
		LinkVersion: 1, Detail: "unavailable"}, graph.ErrInvalid)
	undo := graph.Correction{RequestID: "undo", Action: graph.CorrectionUndo, UndoRevision: current.Revision}
	undone := f.correct(undo, nil)
	if view := f.read(GraphQuery{All: true, IncludeHistory: true}); len(view.Links) != 1 ||
		view.Links[0].Status != graph.LinkSuperseded || view.Links[0].Attrs["detail"] != "wrong item" {
		t.Fatalf("undo did not restore the withdrawn version: %+v", view)
	}
	before := correctionStorageState(t, f)
	undo.RequestID, undo.UndoRevision = "undo-undo", undone.Revision
	f.correct(undo, graph.ErrInvalid)
	undo.RequestID, undo.UndoRevision = "missing-correction", 123
	f.correct(undo, graph.ErrInvalid)
	assertCorrectionStorage(t, f, before)
}

func TestHumanGraphCorrectionKeepsStoredStateWhenAReadFails(t *testing.T) {
	for _, tc := range []struct {
		name    string
		matches []string
	}{
		{"task identity", []string{"FROM `threads`", "id = ?"}},
		{"duplicate receipt", []string{"FROM `graph_revisions`", "request_key = ?"}},
		{"original chat", []string{"FROM `events`", "JOIN turns ON"}},
		{"visibility projection", []string{"FROM `graph_subjects`", "AS replay_candidate"}},
		{"endpoint identity", []string{"FROM `graph_subject_keys`", "key_name = ?"}},
		{"relationship lookup", []string{"FROM `graph_links`", "from_id = ? AND to_id = ? AND rel = ?"}},
		{"inserted endpoint receipt", []string{"FROM `graph_subjects`", "owner_id = ? AND id = ?"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newGraphFixture(t, false)
			passage := f.citationEvent(f.turn, "user_message", "", "Verify the shipment record.")
			before := correctionStorageState(t, f)
			fault := errors.New("test read unavailable")
			var fired atomic.Bool
			// This private store has no unrelated actors. Leave the one-shot
			// callback registered for its lifetime instead of removing it.
			if err := f.s.DB().Callback().Query().After("gorm:query").Register("test:human-correction-storage", func(tx *gorm.DB) {
				sql := tx.Statement.SQL.String()
				for _, match := range tc.matches {
					if !strings.Contains(sql, match) {
						return
					}
				}
				if fired.CompareAndSwap(false, true) {
					_ = tx.AddError(fault)
				}
			}); err != nil {
				t.Fatal(err)
			}
			in := correctionAdd("with-read-failure")
			in.Source = &graph.CorrectionSource{TurnID: passage.TurnID, Seq: passage.Seq, Quote: passage.Text}
			if _, err := f.s.ApplyGraphCorrection(t.Context(), f.owner, in); !fired.Load() || !errors.Is(err, fault) {
				t.Fatalf("correction did not retain the original query failure: fired=%t, error=%v", fired.Load(), err)
			}
			assertCorrectionStorage(t, f, before)
			result := f.correct(in, nil)
			if result.Revision != 1 || result.Replayed {
				t.Fatalf("failed correction occupied the first usable receipt: %+v", result)
			}
		})
	}
}

func TestHumanGraphCorrectionRollsBackWhenAWriteFailsMidChange(t *testing.T) {
	for _, tc := range []struct {
		name      string
		trigger   string
		action    string
		conflicts bool
	}{
		{"replacement insertion", "BEFORE INSERT ON graph_links", graph.CorrectionReplace, false},
		{"withdraw of replaced link", "BEFORE UPDATE OF version ON graph_links", graph.CorrectionReplace, false},
		{"undo link update", "BEFORE UPDATE OF version ON graph_links", graph.CorrectionUndo, false},
		{"undo endpoint visibility", "BEFORE UPDATE OF hidden_by_correction_undo ON graph_subjects", graph.CorrectionUndo, false},
		{"concurrent empty update", "BEFORE UPDATE OF version ON graph_links", graph.CorrectionEdit, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newGraphFixture(t, false)
			first := f.correct(correctionAdd("add"), nil)
			link := f.read(GraphQuery{All: true}).Links[0]
			in := graph.Correction{RequestID: "next", Action: tc.action}
			switch tc.action {
			case graph.CorrectionReplace:
				in.LinkID, in.LinkVersion = first.LinkID, first.LinkVersion
				in.From, in.To, in.Rel = correctionID(link.FromID), correctionEndpoint("Juniper Cartage"), "verified_for"
			case graph.CorrectionUndo:
				in.UndoRevision = first.Revision
			case graph.CorrectionEdit:
				in.LinkID, in.LinkVersion, in.Detail = first.LinkID, first.LinkVersion, "Different detail"
			}
			before := correctionStorageState(t, f)
			failure := "RAISE(ABORT, 'test write unavailable')"
			var expected error
			if tc.conflicts {
				failure = "RAISE(IGNORE)"
				expected = graph.ErrConflict
			}
			if err := f.s.DB().Exec("CREATE TRIGGER reject_graph_write " + tc.trigger + " BEGIN SELECT " + failure + "; END").Error; err != nil {
				t.Fatal(err)
			}
			_, err := f.s.ApplyGraphCorrection(t.Context(), f.owner, in)
			if err == nil || (expected != nil && !errors.Is(err, expected)) ||
				(expected == nil && !strings.Contains(err.Error(), "test write unavailable")) {
				t.Fatalf("wrong result at the write fault: %v", err)
			}
			assertCorrectionStorage(t, f, before)
			if err := f.s.DB().Exec("DROP TRIGGER reject_graph_write").Error; err != nil {
				t.Fatal(err)
			}
			if retry := f.correct(in, nil); retry.Replayed || retry.Revision != first.Revision+1 {
				t.Fatalf("refused write consumed a receipt: %+v", retry)
			}
		})
	}
}

func TestHumanGraphCorrectionRequiresRecoverableVersionAndReceipt(t *testing.T) {
	t.Run("missing previous version", func(t *testing.T) {
		f := newGraphFixture(t, false)
		first := f.correct(correctionAdd("add"), nil)
		edited := f.correct(graph.Correction{RequestID: "edit", Action: graph.CorrectionEdit, LinkID: first.LinkID,
			LinkVersion: first.LinkVersion, Detail: "Updated after seeing the receipt"}, nil)
		if err := f.s.DB().Model(&GraphLink{}).Where("owner_id = ? AND id = ?", f.owner, edited.LinkID).
			UpdateColumn("history", "[]").Error; err != nil {
			t.Fatal(err)
		}
		before := correctionStorageState(t, f)
		f.correct(graph.Correction{RequestID: "undo", Action: graph.CorrectionUndo, UndoRevision: edited.Revision}, graph.ErrConflict)
		assertCorrectionStorage(t, f, before)
	})

	t.Run("corrupt original receipt", func(t *testing.T) {
		f := newGraphFixture(t, false)
		in := correctionAdd("add")
		first := f.correct(in, nil)
		if err := f.s.DB().Model(&GraphRevision{}).Where("owner_id = ? AND revision = ?", f.owner, first.Revision).
			UpdateColumn("payload", "{damaged historical receipt").Error; err != nil {
			t.Fatal(err)
		}
		before := correctionStorageState(t, f)
		for _, change := range []graph.Correction{
			in, {RequestID: "undo", Action: graph.CorrectionUndo, UndoRevision: first.Revision},
		} {
			_, err := f.s.ApplyGraphCorrection(t.Context(), f.owner, change)
			var damaged *json.SyntaxError
			if !errors.As(err, &damaged) {
				t.Fatalf("damaged receipt was treated as a successful %s: %v", change.Action, err)
			}
			assertCorrectionStorage(t, f, before)
		}
	})
}

func TestHumanGraphCorrectionUndoKeepsAnIndependentlyEditedEndpoint(t *testing.T) {
	f := newGraphFixture(t, false)
	added := f.correct(correctionAdd("add"), nil)
	origin := f.read(GraphQuery{All: true}).Links[0].FromID
	f.apply(graph.Batch{Subjects: []graph.SubjectInput{
		{ID: origin, Attrs: map[string]any{"note": "Independent update about this organization"}},
	}})
	f.correct(graph.Correction{RequestID: "undo", Action: graph.CorrectionUndo, UndoRevision: added.Revision}, nil)
	view := f.read(GraphQuery{All: true})
	if len(view.Links) != 0 || len(view.Subjects) != 1 || view.Subjects[0].ID != origin ||
		view.Subjects[0].Attrs["note"] != "Independent update about this organization" {
		t.Fatalf("undo removed the independently edited endpoint or retained the untouched orphan: %+v", view)
	}
}

func TestHumanGraphCorrectionRefusesHiddenLegacyEndpoints(t *testing.T) {
	f := newGraphFixture(t, false)
	original := f.apply(graph.Batch{Subjects: []graph.SubjectInput{
		{Ref: "legacy", Kind: "other", Attrs: map[string]any{"name": "note"}},
		{Ref: "valid", Kind: "company", Attrs: map[string]any{"name": "Workshop"}},
	}, Links: []graph.LinkInput{{From: "legacy", To: "valid", Rel: "describes"}}})
	old, valid := original.Subjects[0].ID, original.Subjects[1].ID
	if err := f.s.DB().Model(&GraphSubject{}).Where("id = ?", old).
		UpdateColumns(map[string]any{"name": "Old explanatory note", "attrs": `{"name":"Old explanatory note"}`}).Error; err != nil {
		t.Fatal(err)
	}
	view := f.read(GraphQuery{All: true})
	if len(view.Subjects) != 1 || view.Subjects[0].ID != valid || len(view.Links) != 0 {
		t.Fatalf("expected the retained legacy note to be invisible: %+v", view)
	}
	before := correctionStorageState(t, f)
	f.correct(graph.Correction{Action: graph.CorrectionAdd, RequestID: "stale-ui-endpoint",
		From: correctionEndpoint("Newly typed endpoint"), To: correctionID(old), Rel: "reviewed_for"}, graph.ErrConflict)
	f.correct(graph.Correction{Action: graph.CorrectionAdd, RequestID: "stale-identity-key",
		From: correctionID(valid), To: &graph.CorrectionEndpoint{Kind: "other", Attrs: map[string]any{"name": "note"}},
		Rel: "reviewed_for"}, graph.ErrConflict)
	f.correct(graph.Correction{Action: graph.CorrectionWithdraw, RequestID: "stale-link",
		LinkID: original.Links[0].ID, LinkVersion: 1, Reason: "Former display"}, graph.ErrConflict)
	assertCorrectionStorage(t, f, before)
}

func TestHumanGraphCorrectionUsesTheVisibleEndpointOfALegacyAlias(t *testing.T) {
	f := newGraphFixture(t, false)
	seed := f.apply(graph.Batch{Subjects: []graph.SubjectInput{
		{Ref: "legacy", Kind: "address", Attrs: map[string]any{"address": "192.0.2.17"}},
		{Ref: "current", Kind: "ip", Attrs: map[string]any{"ip": "192.0.2.17"}},
		{Ref: "org", Kind: "company", Attrs: map[string]any{"name": "Workshop"}},
	}, Links: []graph.LinkInput{{From: "org", To: "legacy", Rel: "checked"}, {From: "org", To: "current", Rel: "owns"}}})
	alias, canonical, org := seed.Subjects[0].ID, seed.Subjects[1].ID, seed.Subjects[2].ID
	in := graph.Correction{Action: graph.CorrectionAdd, RequestID: "legacy-alias", From: correctionID(alias),
		To: correctionID(org), Rel: "checked_for"}
	added := f.correct(in, nil)
	var stored GraphLink
	if err := f.s.DB().Where("owner_id = ? AND id = ?", f.owner, added.LinkID).Take(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if stored.FromID != canonical || stored.FromID == alias || stored.ToID != org {
		t.Fatalf("correction retained the invisible alias: %+v", stored)
	}
	if view := f.read(GraphQuery{All: true}); !slices.ContainsFunc(view.Links, func(row GraphLink) bool {
		return row.ID == added.LinkID && row.FromID == canonical && row.ToID == org
	}) {
		t.Fatalf("canonical relationship is missing from the task graph: %+v", view)
	}
}

func TestHumanGraphCorrectionCanReuseOrphansHiddenByUndo(t *testing.T) {
	f := newGraphFixture(t, false)
	in := correctionAdd("first")
	added := f.correct(in, nil)
	link := f.read(GraphQuery{All: true}).Links[0]
	undone := f.correct(graph.Correction{Action: graph.CorrectionUndo, RequestID: "undo", UndoRevision: added.Revision}, nil)
	if view := f.read(GraphQuery{All: true}); len(view.Subjects) != 0 || len(view.Links) != 0 {
		t.Fatalf("standalone correction endpoints should be hidden after undo: %+v", view)
	}
	in.RequestID, in.From = "restored", correctionID(link.FromID)
	restored := f.correct(in, nil)
	if restored.LinkID != added.LinkID || restored.LinkVersion != undone.LinkVersion+1 {
		t.Fatalf("restoring the two original subjects duplicated the relationship: %+v", restored)
	}
	view := f.read(GraphQuery{All: true})
	if len(view.Subjects) != 2 || len(view.Links) != 1 || view.Links[0].FromID != link.FromID || view.Links[0].ToID != link.ToID {
		t.Fatalf("direct id and identity lookup did not restore the original endpoints: %+v", view)
	}
}
