package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
)

func TestGraphEvidenceKeepsNewlyVerifiedReceiptsAfterTheWindowFills(t *testing.T) {
	f := newGraphFixture(t, false)
	history := make([]graph.Evidence, graph.MaxEvidence)
	for i := range history {
		history[i] = graph.Evidence{URL: fmt.Sprintf("https://example.test/observations/%d", i)}
	}
	created := f.apply(graph.Batch{
		Subjects: []graph.SubjectInput{
			{Ref: "address", Kind: "ip", Status: graph.StatusConfirmed, Attrs: map[string]any{"ip": "203.0.113.7"}},
			{Ref: "name", Kind: "domain", Attrs: map[string]any{"domain": "example.test"}},
		},
		Links:    []graph.LinkInput{{From: "address", To: "name", Rel: "serves"}},
		Evidence: history,
	})
	addressID, nameID := created.Subjects[0].ID, created.Subjects[1].ID
	fresh := f.event(f.thread, f.turn, "new observation")
	batch := graph.Batch{
		Subjects: []graph.SubjectInput{{ID: addressID}},
		Links:    []graph.LinkInput{{From: addressID, To: nameID, Rel: "serves"}},
		Evidence: []graph.Evidence{fresh},
	}
	updated := f.apply(batch)
	if updated.Revision != created.Revision+1 || updated.Subjects[0].Version != created.Subjects[0].Version ||
		updated.Links[0].ID != created.Links[0].ID {
		t.Fatalf("evidence refresh changed row identity or subject version: %+v", updated)
	}
	// The same receipt in a later batch must not duplicate it or evict another.
	f.apply(batch)
	fresh.TurnID = f.turn.ID
	want := append(slices.Clone(history[1:]), fresh)
	if evidence := f.readSubject(addressID).Evidence; !slices.Equal(evidence, want) {
		t.Errorf("subject dropped the latest evidence or evicted the wrong entry: %+v", evidence)
	}
	view := f.read(GraphQuery{All: true})
	if len(view.Links) != 1 || !slices.Equal(view.Links[0].Evidence, want) {
		t.Fatalf("link dropped the latest evidence or evicted the wrong entry: %+v", view.Links)
	}
}

func TestGraphEvidenceDoesNotFollowAReusedSequenceAfterReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "zwai.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	f := &graphFixture{t: t, s: s}
	f.thread, f.turn = f.newTurn()
	f.owner = f.thread.ID
	retained := f.event(f.thread, f.turn, "retained observation")
	later := &Turn{ThreadID: f.thread.ID}
	if err := s.CreateTurn(later); err != nil {
		t.Fatal(err)
	}
	removed := f.event(f.thread, later, "observation that will be removed")
	result := f.apply(graph.Batch{
		Subjects: []graph.SubjectInput{ip("203.0.113.7")},
		Evidence: []graph.Evidence{retained, removed},
	})
	marker, _, err := s.TruncateFromEventSeq(f.thread.ID, removed.Seq)
	if err != nil {
		t.Fatal(err)
	}
	// Older libraries can contain a committed cut with no stored marker.
	// Recreate that on-disk state to keep testing a genuine sequence reuse.
	deleted := s.db.Where("thread_id = ? AND seq = ? AND kind = ?", f.thread.ID, marker.Seq, KindRewound).Delete(&Event{})
	if deleted.Error != nil || deleted.RowsAffected != 1 {
		t.Fatalf("prepare legacy marker-free history: %d rows, %v", deleted.RowsAffected, deleted.Error)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	f.s = reopened
	replacement := &Turn{ThreadID: f.thread.ID}
	if err := reopened.CreateTurn(replacement); err != nil {
		t.Fatal(err)
	}
	newEvent := f.event(f.thread, replacement, "unrelated observation")
	if newEvent.Seq != removed.Seq || replacement.ID == later.ID {
		t.Fatalf("did not replace seq %d with a distinct turn: %+v", removed.Seq, newEvent)
	}
	id := result.Subjects[0].ID
	evidence := f.readSubject(id).Evidence
	if len(evidence) != 2 || evidence[0].TurnID != f.turn.ID || evidence[0].Unavailable ||
		evidence[1].TurnID != later.ID || !evidence[1].Unavailable {
		t.Fatalf("the retained receipt must stay available and the removed receipt must stay unavailable: %+v", evidence)
	}
	f.apply(graph.Batch{Subjects: []graph.SubjectInput{{ID: id}}, Evidence: []graph.Evidence{newEvent}})
	evidence = f.readSubject(id).Evidence
	if len(evidence) != 3 || !evidence[1].Unavailable || evidence[2].TurnID != replacement.ID || evidence[2].Unavailable {
		t.Fatalf("a new citation at the reused sequence must not repair the removed citation: %+v", evidence)
	}
}

func TestGraphReadKeepsAFullPageWithManyDistinctEvidenceReferences(t *testing.T) {
	f := newGraphFixture(t, false)
	const subjects = 1025
	// Stored histories can cite enough distinct events from one thread to
	// exceed SQLite's variable limit even within a valid subject page.
	retained := f.event(f.thread, f.turn, "retained observation")
	rows := make([]GraphSubject, subjects)
	for i := range rows {
		evidence := make([]graph.Evidence, graph.MaxEvidence)
		for j := range evidence {
			evidence[j] = graph.Evidence{ThreadID: f.thread.ID, TurnID: f.turn.ID, Seq: int64(i*graph.MaxEvidence+j) + retained.Seq}
		}
		rows[i] = GraphSubject{ID: fmt.Sprintf("sj_%04d", i), OwnerID: f.owner, Kind: "ip", Status: graph.StatusLead, Version: 1, Evidence: evidence}
	}
	if err := f.s.DB().CreateInBatches(&rows, 100).Error; err != nil {
		t.Fatal(err)
	}
	view, err := f.s.ReadGraph(context.Background(), f.owner, GraphQuery{All: true, Limit: -1})
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Subjects) != subjects || view.More {
		t.Fatalf("read %d of %d stored subjects, more=%v", len(view.Subjects), subjects, view.More)
	}
	var available, unavailable int
	for _, row := range view.Subjects {
		for _, entry := range row.Evidence {
			if entry.Unavailable {
				unavailable++
			} else if entry.Seq != retained.Seq {
				t.Fatalf("a missing event was marked available: %+v", entry)
			} else {
				available++
			}
		}
	}
	if available != 1 || unavailable != subjects*graph.MaxEvidence-1 {
		t.Fatalf("available=%d unavailable=%d", available, unavailable)
	}
}

// When the model omits a citation, the store can bind a unique complete
// receipt. A shorter scan window cannot prove that result is unique.
func TestGraphLiveEvidenceInfersOnlyOneEligibleReceipt(t *testing.T) {
	f := newGraphFixture(t, false)
	ctx := t.Context()
	caller := f.caller(f.thread, f.turn, "manager")
	caller.ToolEvidenceOnly, caller.CurrentToolCallID = true, "graph-write"
	batch := graph.Batch{Subjects: []graph.SubjectInput{ip("203.0.113.11")}}
	appendEvent := func(id, kind, text string, graphTraffic bool) Event {
		t.Helper()
		ev := Event{ThreadID: f.thread.ID, TurnID: f.turn.ID, AgentID: "manager", ToolCallID: id,
			Kind: kind, Text: text, WorkRecordPayload: graphTraffic}
		if err := f.s.AppendEvent(&ev); err != nil {
			t.Fatal(err)
		}
		return ev
	}
	if _, _, err := f.s.ApplyGraph(ctx, caller, batch); !errors.Is(err, graph.ErrInvalid) {
		t.Fatalf("write without any receipt: %v", err)
	}
	call := appendEvent("source", "tool_call", "exec(private-argument)", false)
	receipt := appendEvent("source", "tool_result", "private-output", false)
	appendEvent("reader", "tool_call", "read_graph({})", true)
	appendEvent("reader", "tool_result", "existing graph", true)
	sources, err := f.s.GraphEvidenceSources(ctx, caller)
	if err != nil || len(sources) != 1 || sources[0].Ref != receipt.Seq ||
		sources[0].CallSeq != call.Seq || sources[0].Tool != "exec" {
		t.Fatalf("sources=%+v err=%v", sources, err)
	}
	accepted, replay, err := f.s.ApplyGraph(ctx, caller, batch)
	if err != nil || replay || len(accepted.Subjects) != 1 {
		t.Fatalf("unique receipt write=%+v replay=%v err=%v", accepted, replay, err)
	}
	subject := f.readSubject(accepted.Subjects[0].ID)
	want := []graph.Evidence{{ThreadID: f.thread.ID, TurnID: f.turn.ID, Seq: receipt.Seq}}
	if !slices.Equal(subject.Evidence, want) {
		t.Fatalf("evidence=%+v want=%+v", subject.Evidence, want)
	}
	batch = graph.Batch{Subjects: []graph.SubjectInput{{ID: accepted.Subjects[0].ID}}}
	for i := 0; i < 200; i++ {
		appendEvent(fmt.Sprintf("pending-%d", i), "tool_call", "read({})", false)
	}
	if _, _, err := f.s.ApplyGraph(ctx, caller, batch); !errors.Is(err, graph.ErrInvalid) || !strings.Contains(err.Error(), "source_refs") {
		t.Fatalf("truncated source window accepted implicit evidence: %v", err)
	}
	batch.SourceRefs = []int64{sources[0].Ref}
	if _, _, err := f.s.ApplyGraph(ctx, caller, batch); err != nil {
		t.Fatalf("the explicitly selected receipt remains usable: %v", err)
	}
}

func TestGraphSourceRefsRequireCompleteScopedReceipts(t *testing.T) {
	f := newGraphFixture(t, false)
	caller := f.caller(f.thread, f.turn, "manager")
	caller.ToolEvidenceOnly, caller.CurrentToolCallID, caller.ToolReceiptScope = true, "write", "current-scope"
	appendEvent := func(kind, id, agent, scope string, generation int, graphTraffic bool) int64 {
		t.Helper()
		ev := Event{ThreadID: f.thread.ID, TurnID: f.turn.ID, Kind: kind, AgentID: agent,
			ToolCallID: id, ToolReceiptScope: scope, WorkerGeneration: generation, WorkRecordPayload: graphTraffic}
		if err := f.s.AppendEvent(&ev); err != nil {
			t.Fatal(err)
		}
		return ev.Seq
	}
	pair := func(id, agent, scope string, generation int, graphTraffic bool) int64 {
		appendEvent("tool_call", id, agent, scope, generation, graphTraffic)
		return appendEvent("tool_result", id, agent, scope, generation, graphTraffic)
	}
	valid := pair("valid", "manager", "current-scope", 0, false)
	for name, refs := range map[string][]int64{
		"mixed valid and unknown": {valid, 0},
		"duplicate":               {valid, valid},
		"another agent":           {pair("other-agent", "worker", "current-scope", 0, false)},
		"another scope":           {pair("other-scope", "manager", "old-scope", 0, false)},
		"another generation":      {pair("old-generation", "manager", "current-scope", 1, false)},
		"graph traffic":           {pair("read-graph", "manager", "current-scope", 0, true)},
		"this write":              {pair("write", "manager", "current-scope", 0, false)},
		"unpaired result":         {appendEvent("tool_result", "orphan", "manager", "current-scope", 0, false)},
		"call without result":     {appendEvent("tool_call", "pending", "manager", "current-scope", 0, false)},
	} {
		t.Run(name, func(t *testing.T) {
			batch := graph.Batch{Subjects: []graph.SubjectInput{ip("203.0.113.12")}, SourceRefs: refs}
			_, _, err := f.s.ApplyGraph(t.Context(), caller, batch)
			if !errors.Is(err, graph.ErrInvalid) || !strings.Contains(err.Error(), "copy the supporting ref numbers") {
				t.Fatalf("selected refs %v: %v", refs, err)
			}
		})
	}
	if view := f.read(GraphQuery{}); view.Revision != 0 || len(view.Subjects) != 0 {
		t.Fatalf("invalid evidence left graph rows: %+v", view)
	}
	sources, err := f.s.GraphEvidenceSources(t.Context(), caller)
	if err != nil || len(sources) != 1 || sources[0].Ref != valid {
		t.Fatalf("menu should show just the citable receipt: %v, %v", sources, err)
	}
	batch := graph.Batch{Subjects: []graph.SubjectInput{ip("203.0.113.12")}, SourceRefs: []int64{valid}}
	result, _, err := f.s.ApplyGraph(t.Context(), caller, batch)
	if err != nil || len(result.Subjects) != 1 {
		t.Fatalf("valid selected receipt: %+v, %v", result, err)
	}
	if evidence := f.readSubject(result.Subjects[0].ID).Evidence; len(evidence) != 1 || evidence[0].Seq != valid {
		t.Fatalf("expected original evidence receipt, got %+v", evidence)
	}
}
