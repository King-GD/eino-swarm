package store

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"gorm.io/gorm"
)

func TestBasicGraphStageRejectsWrongReplayAndChangedEvidence(t *testing.T) {
	f := newGraphFixture(t, false)
	const original = "Baywood Labs is recorded in the inventory."
	event, source := basicGraphStageSource(t, f, original)
	caller, _ := basicGraphStageCaller(t, f)
	legacy := &Turn{ThreadID: f.owner, Status: TurnRunning, GraphTools: true, GraphReplay: true, GraphReplayMode: "semantic"}
	stopped := &Turn{ThreadID: f.owner, Status: TurnCancelled, GraphTools: true, GraphReplay: true, GraphReplayMode: GraphSemanticBasicMode}
	for _, job := range []*Turn{legacy, stopped} {
		if err := f.s.CreateTurn(job); err != nil {
			t.Fatal(err)
		}
	}
	batch := basicGraphStageSubject(source, "Baywood Labs", "Baywood Labs")
	for _, tc := range []struct {
		name   string
		stage  GraphSemanticStage
		caller GraphCaller
		change func(*GraphCitationSource)
		rows   []graph.Batch
	}{
		{name: "unrecognized stage", stage: "legacy", caller: caller, rows: []graph.Batch{batch}},
		{name: "advanced replay job", stage: GraphSemanticSubjects, caller: GraphCaller{ThreadID: f.owner, TurnID: legacy.ID}},
		{name: "stopped replay job", stage: GraphSemanticSubjects, caller: GraphCaller{ThreadID: f.owner, TurnID: stopped.ID}},
		{name: "same sequence with edited excerpt", stage: GraphSemanticSubjects, caller: caller, change: func(src *GraphCitationSource) { src.Text = "other name" }},
		{name: "nonexistent original sequence", stage: GraphSemanticSubjects, caller: caller, change: func(src *GraphCitationSource) { src.Seq += 300 }},
		{name: "other evidence owner", stage: GraphSemanticSubjects, caller: caller, change: func(src *GraphCitationSource) { src.ThreadID = "outside-task" }},
		{name: "invalid batch", stage: GraphSemanticSubjects, caller: caller, rows: []graph.Batch{{}}},
		{name: "unproven legacy write in a strict phase", stage: GraphSemanticSubjects, caller: caller, rows: []graph.Batch{{Subjects: batch.Subjects}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			window := source
			if tc.change != nil {
				tc.change(&window)
			}
			if _, _, written, err := f.s.ApplyGraphSemanticStage(t.Context(), tc.caller, event.ID, window, tc.stage, tc.rows, true); !errors.Is(err, graph.ErrInvalid) || written {
				t.Fatalf("refused stage wrote evidence: written %t, %v", written, err)
			}
		})
	}
	if view := f.read(GraphQuery{All: true}); view.Revision != 0 || len(view.Subjects) != 0 {
		t.Fatalf("invalid source or job wrote durable state: %+v", view)
	}
}

func TestBasicGraphStagePreservesPriorSubjectsIfARetryIsEmpty(t *testing.T) {
	f := newGraphFixture(t, false)
	event, source := basicGraphStageSource(t, f, "Baywood Labs supplies Shore Service.")
	caller, _ := basicGraphStageCaller(t, f)
	batches := []graph.Batch{
		basicGraphStageSubject(source, "Baywood Labs", "Baywood Labs"),
		basicGraphStageSubject(source, "Shore Service", "Shore Service"),
		basicGraphStageSubject(source, "Invalid", "This quotation was not present"),
	}
	first, rejected, written, err := f.s.ApplyGraphSemanticStage(t.Context(), caller, event.ID, source, GraphSemanticSubjects, batches, true)
	if err != nil || !written || rejected != 1 || len(first.Subjects) != 2 {
		t.Fatalf("valid siblings did not survive a bad citation: %+v, rejected %d, written %t, %v", first, rejected, written, err)
	}
	finished, rejected, written, err := f.s.ApplyGraphSemanticStage(t.Context(), caller, event.ID, source, GraphSemanticSubjects, nil, true)
	if err != nil || written || rejected != 0 || len(finished.Subjects) != 2 || finished.Subjects[0].ID != first.Subjects[0].ID || finished.Subjects[1].ID != first.Subjects[1].ID {
		t.Fatalf("an empty retry lost the approved items: %+v, rejected %d, written %t, %v", finished, rejected, written, err)
	}
	links := []graph.Batch{
		basicGraphStageLink(source, first.Subjects[0].ID, first.Subjects[1].ID, "supplies", source.Text),
		basicGraphStageLink(source, first.Subjects[0].ID, first.Subjects[1].ID, "supplies", "Baywood Labs supplies Shore Service"),
	}
	final, rejected, written, err := f.s.ApplyGraphSemanticStage(t.Context(), caller, event.ID, source, GraphSemanticRelationships, links, true)
	if err != nil || !written || rejected != 0 || len(final.Links) != 1 {
		t.Fatalf("different valid quotations duplicated a relationship result: %+v, rejected %d, written %t, %v", final, rejected, written, err)
	}
}

func TestBasicGraphStageRollbackPreservesEarlierCheckpoint(t *testing.T) {
	f := newGraphFixture(t, false)
	event, source := basicGraphStageSource(t, f, "Baywood Labs supplies Shore Service.")
	caller, _ := basicGraphStageCaller(t, f)
	items := []graph.Batch{basicGraphStageSubject(source, "Baywood Labs", "Baywood Labs"), basicGraphStageSubject(source, "Shore Service", "Shore Service")}
	subjects, _, _, err := f.s.ApplyGraphSemanticStage(t.Context(), caller, event.ID, source, GraphSemanticSubjects, items, true)
	if err != nil || len(subjects.Subjects) != 2 {
		t.Fatalf("could not establish the earlier checkpoint: %+v, %v", subjects, err)
	}
	key := graphSemanticStageKey(f.owner, event.ID, GraphSemanticRelationships)
	failed := errors.New("fixture could not insert the relationship completion receipt")
	if err := f.s.DB().Callback().Create().Before("gorm:create").Register("fixture:graph-semantic-completion", func(tx *gorm.DB) {
		row, ok := tx.Statement.Dest.(*GraphRevision)
		if ok && row.RequestKey != nil && *row.RequestKey == key {
			_ = tx.AddError(failed)
		}
	}); err != nil {
		t.Fatal(err)
	}
	link := basicGraphStageLink(source, subjects.Subjects[0].ID, subjects.Subjects[1].ID, "supplies", source.Text)
	if _, _, written, err := f.s.ApplyGraphSemanticStage(t.Context(), caller, event.ID, source, GraphSemanticRelationships, []graph.Batch{link}, true); !errors.Is(err, failed) || written {
		t.Fatalf("a failed completion receipt was acknowledged: written %t, %v", written, err)
	}
	view := f.read(GraphQuery{All: true})
	if view.Revision != subjects.Revision || len(view.Subjects) != 2 || len(view.Links) != 0 {
		t.Fatalf("failed relationship commit mutated the visible graph: %+v", view)
	}
	if got, found, err := f.s.GraphSemanticStageResult(t.Context(), f.owner, event.ID, GraphSemanticSubjects); err != nil || !found || got.Revision != subjects.Revision {
		t.Fatalf("a later failed phase lost the earlier subject receipt: %+v, found %t, %v", got, found, err)
	}
}

func TestBasicGraphStageRejectsCorruptReceipt(t *testing.T) {
	f := newGraphFixture(t, false)
	event, source := basicGraphStageSource(t, f, "Baywood Labs is in the inventory.")
	caller, _ := basicGraphStageCaller(t, f)
	items := []graph.Batch{basicGraphStageSubject(source, "Baywood Labs", "Baywood Labs")}
	if _, _, _, err := f.s.ApplyGraphSemanticStage(t.Context(), caller, event.ID, source, GraphSemanticSubjects, items, false); err != nil {
		t.Fatal(err)
	}
	key := graphSemanticStageKey(f.owner, event.ID, GraphSemanticSubjects)
	if err := f.s.DB().Model(&GraphRevision{}).Where("owner_id = ? AND request_key LIKE ?", f.owner, key+":%").
		UpdateColumn("payload", "{").Error; err != nil {
		t.Fatal(err)
	}
	if _, _, written, err := f.s.ApplyGraphSemanticStage(t.Context(), caller, event.ID, source, GraphSemanticSubjects, nil, true); err == nil || !strings.Contains(err.Error(), "read reported semantic item") || written {
		t.Fatalf("a corrupt partial receipt gave a successful checkpoint: written %t, %v", written, err)
	}
	if _, _, _, err := f.s.ApplyGraphSemanticStage(t.Context(), caller, event.ID, source, GraphSemanticRelationships, []graph.Batch{{StrictEvidence: true, Links: []graph.LinkInput{{From: "x", To: "y", Rel: "supplies"}}}}, false); err == nil || !strings.Contains(err.Error(), "read reported semantic item") {
		t.Fatalf("a corrupt subject receipt was offered as usable endpoints: %v", err)
	}
	if err := f.s.DB().Create(&GraphRevision{OwnerID: f.owner, ThreadID: f.owner, Revision: 2, RequestKey: &key, Payload: "{"}).Error; err != nil {
		t.Fatal(err)
	}
	if _, found, err := f.s.GraphSemanticStageResult(t.Context(), f.owner, event.ID, GraphSemanticSubjects); err == nil || found {
		t.Fatalf("a corrupt completion was returned as found: %t, %v", found, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, found, err := f.s.GraphSemanticStageResult(ctx, f.owner, event.ID, GraphSemanticSubjects); !errors.Is(err, context.Canceled) || found {
		t.Fatalf("a cancelled read returned a checkpoint: %t, %v", found, err)
	}
}
