package store

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
)

func correctionEndpoint(name string) *graph.CorrectionEndpoint {
	return &graph.CorrectionEndpoint{Kind: "company", Attrs: map[string]any{"name": name}}
}

func correctionID(id string) *graph.CorrectionEndpoint {
	return &graph.CorrectionEndpoint{ID: id}
}

func correctionAdd(id string) graph.Correction {
	return graph.Correction{RequestID: id, Action: graph.CorrectionAdd, From: correctionEndpoint("Pine Lab"),
		To: correctionEndpoint("Iris Workshop"), Rel: "reviewed_for", Detail: "Checked the sample register"}
}

func (f *graphFixture) correct(in graph.Correction, want error) graph.CorrectionResult {
	f.t.Helper()
	result, err := f.s.ApplyGraphCorrection(f.t.Context(), f.owner, in)
	if !errors.Is(err, want) {
		f.t.Fatalf("%s %s error = %v, want %v", in.Action, in.RequestID, err, want)
	}
	return result
}

func TestHumanGraphCorrectionCitesTheExactSelectedOccurrence(t *testing.T) {
	f := newGraphFixture(t, true)
	const quote = "已验收 ✅"
	const body = "初次：" + quote + "\n最后：" + quote + "（六月）"
	event := f.citationEvent(f.turn, "agent_message", "", body)
	_, foreignTurn := f.newTurn()
	foreignEvent := f.citationEvent(foreignTurn, "agent_message", "", body)
	tool := f.citationEvent(f.turn, "tool_result", "local", body)
	private := Event{ThreadID: f.owner, TurnID: f.turn.ID, Kind: "agent_message", Text: body, WorkRecordPayload: true}
	if err := f.s.AppendEvent(&private); err != nil {
		t.Fatal(err)
	}
	start := strings.LastIndex(body, quote)
	end, invalidEnd := start+len(quote), start+1
	for _, tc := range []struct {
		name   string
		source graph.CorrectionSource
		err    error
	}{
		{"repeated quote", graph.CorrectionSource{TurnID: event.TurnID, Seq: event.Seq, Quote: quote}, graph.ErrInvalid},
		{"unrelated turn", graph.CorrectionSource{TurnID: foreignTurn.ID, Seq: foreignEvent.Seq, Quote: quote}, graph.ErrInvalid},
		{"private tool result", graph.CorrectionSource{TurnID: tool.TurnID, Seq: tool.Seq, Quote: quote}, graph.ErrInvalid},
		{"generated work record", graph.CorrectionSource{TurnID: private.TurnID, Seq: private.Seq, Quote: quote}, graph.ErrInvalid},
		{"different original snapshot", graph.CorrectionSource{TurnID: event.TurnID, Seq: event.Seq, Quote: quote, EventSHA256: graphTextSHA("old")}, graph.ErrConflict},
		{"wrong byte boundary", graph.CorrectionSource{TurnID: event.TurnID, Seq: event.Seq, Quote: quote, StartByte: &start, EndByte: &invalidEnd}, graph.ErrConflict},
		{"one byte offset", graph.CorrectionSource{TurnID: event.TurnID, Seq: event.Seq, Quote: quote, StartByte: &start}, graph.ErrInvalid},
		{"normalized text", graph.CorrectionSource{TurnID: event.TurnID, Seq: event.Seq, Quote: "已验收✅"}, graph.ErrInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := correctionAdd(tc.name)
			in.Source = &tc.source
			f.correct(in, tc.err)
		})
	}
	if view := f.read(GraphQuery{All: true}); view.Revision != 0 || len(view.Subjects) != 0 {
		t.Fatalf("invalid selections added a graph: %+v", view)
	}
	in := correctionAdd("second")
	in.Source = &graph.CorrectionSource{TurnID: event.TurnID, Seq: event.Seq, Quote: quote, StartByte: &start, EndByte: &end,
		EventSHA256: graphTextSHA(body)}
	result := f.correct(in, nil)
	if got := f.correct(in, nil); got.Revision != result.Revision || got.LinkID != result.LinkID || !got.Replayed {
		t.Fatalf("identical retry did not return the committed receipt: %+v", got)
	}
	in.Detail = "A different change"
	f.correct(in, graph.ErrConflict)
	view := f.read(GraphQuery{All: true})
	if view.Revision != 1 || len(view.Links) != 1 || !view.Links[0].HumanRecorded || len(view.Links[0].Evidence) != 1 {
		t.Fatalf("the exact correction did not persist: %+v", view)
	}
	evidence := view.Links[0].Evidence[0]
	if evidence.Seq != event.Seq || evidence.TurnID != event.TurnID || evidence.ThreadID != event.ThreadID ||
		evidence.Span == nil || evidence.Span.Start != start || evidence.Span.End != end ||
		evidence.Span.SHA256 != graphTextSHA(quote) || evidence.Span.EventSHA256 != graphTextSHA(body) || evidence.Unavailable {
		t.Fatalf("stored proof changed the selected occurrence: %+v", evidence)
	}
	if f.s.DB().Model(&Event{}).Where("id = ?", event.ID).UpdateColumn("text", body+" updated").Error != nil {
		t.Fatal("could not change test source")
	}
	if live := f.read(GraphQuery{All: true}); !live.Links[0].Evidence[0].Unavailable || !live.Links[0].HumanRecorded {
		t.Fatalf("unavailable evidence changed the human decision: %+v", live.Links)
	}
	project, err := f.s.ReadGraph(t.Context(), f.project, GraphQuery{All: true})
	if err != nil || project.Revision != 0 || len(project.Links) != 0 {
		t.Fatalf("task correction changed its project: %+v, %v", project, err)
	}
}

func TestHumanGraphCorrectionRollsBackReplacementAndUndo(t *testing.T) {
	f := newGraphFixture(t, false)
	if err := f.s.DB().Model(&Thread{}).Where("id = ?", f.owner).UpdateColumn("plan_mode", true).Error; err != nil {
		t.Fatal(err)
	}
	first := f.correct(correctionAdd("add"), nil)
	original := f.read(GraphQuery{All: true}).Links[0]
	replace := graph.Correction{RequestID: "replace", Action: graph.CorrectionReplace, LinkID: first.LinkID, LinkVersion: first.LinkVersion,
		From: correctionID(original.FromID), To: correctionEndpoint("Fern Workshop"), Rel: "checked_for", Detail: "Corrected the receiving party"}
	fault := func() {
		t.Helper()
		if err := f.s.DB().Exec(`CREATE TRIGGER reject_correction_receipt BEFORE INSERT ON graph_revisions
			WHEN NEW.request_key LIKE 'graph-human-correction:%' BEGIN SELECT RAISE(ABORT, 'test refused correction receipt'); END`).Error; err != nil {
			t.Fatal(err)
		}
	}
	clearFault := func() {
		t.Helper()
		if err := f.s.DB().Exec("DROP TRIGGER reject_correction_receipt").Error; err != nil {
			t.Fatal(err)
		}
	}
	fault()
	if _, err := f.s.ApplyGraphCorrection(t.Context(), f.owner, replace); err == nil || !strings.Contains(err.Error(), "test refused correction receipt") {
		t.Fatalf("replacement did not reach injected failure: %v", err)
	}
	if view := f.read(GraphQuery{All: true, IncludeHistory: true}); view.Revision != first.Revision ||
		len(view.Subjects) != 2 || len(view.Links) != 1 || view.Links[0].Version != first.LinkVersion || len(view.Links[0].History) != 0 {
		t.Fatalf("replacement rollback left partial state: %+v", view)
	}
	clearFault()
	replaced := f.correct(replace, nil)
	if active := f.read(GraphQuery{All: true}); len(active.Links) != 1 || active.Links[0].ID != replaced.LinkID {
		t.Fatalf("replacement did not withdraw the previous link: %+v", active)
	}
	undo := graph.Correction{RequestID: "undo-replace", Action: graph.CorrectionUndo, UndoRevision: replaced.Revision}
	fault()
	if _, err := f.s.ApplyGraphCorrection(t.Context(), f.owner, undo); err == nil || !strings.Contains(err.Error(), "test refused correction receipt") {
		t.Fatalf("undo did not reach injected failure: %v", err)
	}
	if active := f.read(GraphQuery{All: true}); active.Revision != replaced.Revision || len(active.Links) != 1 ||
		active.Links[0].ID != replaced.LinkID || len(active.Subjects) != 3 {
		t.Fatalf("undo rollback left partial state: %+v", active)
	}
	clearFault()
	undone := f.correct(undo, nil)
	if active := f.read(GraphQuery{All: true}); len(active.Links) != 1 || len(active.Subjects) != 2 ||
		active.Links[0].ID != first.LinkID || undone.LinkID != first.LinkID || active.Links[0].Version != 3 ||
		active.Links[0].Attrs["detail"] != original.Attrs["detail"] {
		t.Fatalf("undo did not restore the previous relationship: %+v", active)
	}
	if history := f.read(GraphQuery{All: true, IncludeHistory: true}); len(history.Subjects) != 3 ||
		len(history.Links) != 2 || len(history.Links[0].History)+len(history.Links[1].History) != 3 {
		t.Fatalf("undo erased the assertion or historical endpoints: %+v", history)
	}
	undo.RequestID = "different-undo-request"
	f.correct(undo, graph.ErrConflict)
}

func TestHumanGraphCorrectionRequiresOneVersionAndKeepsReferencedEndpoints(t *testing.T) {
	f := newGraphFixture(t, false)
	added := f.correct(correctionAdd("add"), nil)
	link := f.read(GraphQuery{All: true}).Links[0]
	f.correct(graph.Correction{RequestID: "belongs-elsewhere", Action: graph.CorrectionAdd,
		From: correctionID("sj_missing"), To: correctionID(link.ToID), Rel: "observed"}, graph.ErrInvalid)
	f.correct(graph.Correction{RequestID: "duplicate", Action: graph.CorrectionAdd,
		From: correctionID(link.FromID), To: correctionID(link.ToID), Rel: link.Rel}, graph.ErrConflict)
	another := f.correct(graph.Correction{RequestID: "extra", Action: graph.CorrectionAdd,
		From: correctionID(link.FromID), To: correctionEndpoint("Elm Workshop"), Rel: "shared_with"}, nil)
	start := make(chan struct{})
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for i := range 2 {
		wg.Go(func() {
			<-start
			_, err := f.s.ApplyGraphCorrection(t.Context(), f.owner, graph.Correction{RequestID: fmt.Sprint("edit-", i),
				Action: graph.CorrectionEdit, LinkID: added.LinkID, LinkVersion: added.LinkVersion, Detail: fmt.Sprint("Correction ", i)})
			errs <- err
		})
	}
	close(start)
	wg.Wait()
	close(errs)
	counts := map[error]int{}
	for err := range errs {
		switch {
		case err == nil:
			counts[nil]++
		case errors.Is(err, graph.ErrConflict):
			counts[graph.ErrConflict]++
		default:
			t.Fatal(err)
		}
	}
	if counts[nil] != 1 || counts[graph.ErrConflict] != 1 {
		t.Fatalf("expected one committed edit and a stale-version refusal: %v", counts)
	}
	f.correct(graph.Correction{RequestID: "stale-undo", Action: graph.CorrectionUndo, UndoRevision: added.Revision}, graph.ErrConflict)
	f.correct(graph.Correction{RequestID: "undo-extra", Action: graph.CorrectionUndo, UndoRevision: another.Revision}, nil)
	if view := f.read(GraphQuery{All: true}); len(view.Subjects) != 2 || len(view.Links) != 1 || view.Links[0].ID != added.LinkID {
		t.Fatalf("undo hid a retained endpoint or left a new orphan: %+v", view)
	}
}

func TestHumanGraphCorrectionRefusesMergedAliasProjection(t *testing.T) {
	f := newGraphFixture(t, false)
	seed := f.apply(graph.Batch{Subjects: []graph.SubjectInput{
		{Ref: "legacy", Kind: "address", Attrs: map[string]any{"address": "192.0.2.17"}},
		{Ref: "current", Kind: "ip", Attrs: map[string]any{"ip": "192.0.2.17"}},
		{Ref: "org", Kind: "company", Attrs: map[string]any{"name": "Pine Lab"}},
	}, Links: []graph.LinkInput{{From: "org", To: "legacy", Rel: "checked"}, {From: "org", To: "current", Rel: "checked"}}})
	view := f.read(GraphQuery{All: true})
	if len(view.Links) != 1 || !view.Links[0].CorrectionUnavailable {
		t.Fatalf("merged relationship was advertised as editable: %+v", view.Links)
	}
	for i, row := range seed.Links {
		f.correct(graph.Correction{RequestID: fmt.Sprint("alias-", i), Action: graph.CorrectionWithdraw,
			LinkID: row.ID, LinkVersion: 1, Reason: "Duplicate projection"}, graph.ErrConflict)
	}
}

func TestHumanGraphCorrectionRejectsOlderAutomaticEvidenceAndAllowsLaterProof(t *testing.T) {
	f := newGraphFixture(t, false)
	old := f.toolCitation("old", "The older report describes the initial work.", "The older report describes the initial work.")
	chat := f.citationEvent(f.turn, "user_message", "", "Use only the corrected inventory record.")
	add := correctionAdd("manual")
	add.Source = &graph.CorrectionSource{TurnID: chat.TurnID, Seq: chat.Seq, Quote: chat.Text}
	added := f.correct(add, nil)
	base := f.read(GraphQuery{All: true}).Links[0]
	withdraw := f.correct(graph.Correction{RequestID: "withdraw", Action: graph.CorrectionWithdraw,
		LinkID: added.LinkID, LinkVersion: added.LinkVersion, Reason: "Wrong item"}, nil)
	caller := GraphCaller{ThreadID: f.owner, TurnID: f.turn.ID, AgentID: "manager", CurrentToolCallID: "update", ToolEvidenceOnly: true}
	batch := graph.Batch{LinkEdits: []graph.LinkEditInput{{ID: base.ID, Version: withdraw.LinkVersion, Status: graph.LinkCurrent, Citations: old}}}
	f.citedApply(caller, batch, graph.ErrConflict)
	if active := f.read(GraphQuery{All: true}); len(active.Links) != 0 || active.Revision != withdraw.Revision {
		t.Fatalf("pre-correction evidence undid a human withdrawal: %+v", active)
	}
	later := f.toolCitation("later", "The updated receipt confirms the inventory work.", "The updated receipt confirms the inventory work.")
	batch.LinkEdits[0].Citations = later
	f.citedApply(caller, batch, nil)
	view := f.read(GraphQuery{All: true, IncludeHistory: true})
	if len(view.Links) != 1 || view.Links[0].HumanRecorded || !view.Links[0].History[1].HumanRecorded || view.Links[0].Status != graph.LinkCurrent {
		t.Fatalf("new original proof failed or erased human history: %+v", view.Links)
	}
}
