package store

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"gorm.io/gorm"
)

func TestGraphSemanticCitationRejectsIneligibleSourceTurnsAndWindows(t *testing.T) {
	f := newGraphFixture(t, false)
	const text = "Invoice checks were requested."
	newTurn := func(status string, replay bool) *Turn {
		t.Helper()
		turn := &Turn{ThreadID: f.owner, Status: status, GraphReplay: replay}
		if err := f.s.CreateTurn(turn); err != nil {
			t.Fatal(err)
		}
		return turn
	}
	running := f.citationEvent(f.turn, "user_message", "", text)
	archived := newTurn(TurnError, false)
	valid := f.citationEvent(archived, "user_message", "", text)
	graphPayload := Event{ThreadID: f.owner, TurnID: archived.ID, Kind: "tool_result", Text: text, WorkRecordPayload: true}
	if err := f.s.AppendEvent(&graphPayload); err != nil {
		t.Fatal(err)
	}
	oldReplay := f.citationEvent(newTurn(TurnDone, true), "user_message", "", text)
	job := newTurn(TurnRunning, true)
	current := f.citationEvent(job, "user_message", "", text)
	future := f.citationEvent(newTurn(TurnDone, false), "user_message", "", text)
	caller := GraphCaller{ThreadID: f.owner, TurnID: job.ID, CitationSources: map[int64]GraphCitationSource{}}
	window := func(event Event) GraphCitationSource {
		return GraphCitationSource{ThreadID: event.ThreadID, TurnID: event.TurnID, Seq: event.Seq, Text: event.Text}
	}
	batch := graph.Batch{StrictEvidence: true, Todos: []graph.TodoInput{{Title: "Check invoices"}}}
	for _, tc := range []struct {
		name   string
		source GraphCitationSource
		want   error
	}{
		{"unoffered", GraphCitationSource{}, graph.ErrInvalid},
		{"missing-receipt", GraphCitationSource{ThreadID: f.owner, TurnID: archived.ID, Seq: future.Seq, Text: text}, graph.ErrInvalid},
		{"graph-tool-payload", window(graphPayload), errGraphToolPayloadEvidence},
		{"older-but-running", window(running), graph.ErrInvalid},
		{"former-replay", window(oldReplay), graph.ErrInvalid},
		{"current-replay", window(current), graph.ErrInvalid},
		{"future-turn", window(future), graph.ErrInvalid},
		{"outside-body", GraphCitationSource{ThreadID: f.owner, TurnID: archived.ID, Seq: valid.Seq, Start: len(text), Text: text}, graph.ErrConflict},
		{"earlier-failed-turn", window(valid), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.source.Seq != 0 {
				caller.CitationSources[1] = tc.source
			}
			batch.Todos[0].Citations = []graph.Citation{{SourceRef: 1, Quote: text}}
			result, _, err := f.s.ApplyGraph(t.Context(), caller, batch)
			if !errors.Is(err, tc.want) || (tc.want != nil && result.Revision != 0) {
				t.Fatalf("revision %d, error %v, want %v", result.Revision, err, tc.want)
			}
		})
	}
	view := f.read(GraphQuery{Todos: true})
	if view.Revision != 1 || len(view.Todos) != 1 {
		t.Fatalf("ineligible semantic windows changed the graph: %+v", view)
	}
	assertGraphPassage(t, view.Todos[0].OriginEvidence, valid.Seq, text, text)
	want := errors.New("source turn classification failed")
	if err := f.s.DB().Callback().Query().Before("gorm:query").Register("test:refuse-source-turn", func(tx *gorm.DB) {
		if tx.Statement.Table == "turns" && slices.Contains(tx.Statement.Selects, "graph_replay") {
			_ = tx.AddError(want)
		}
	}); err != nil {
		t.Fatal(err)
	}
	f.citedApply(caller, batch, want)
	if view := f.read(GraphQuery{Todos: true}); view.Revision != 1 || len(view.Todos) != 1 {
		t.Fatalf("unavailable source-turn metadata admitted another record: %+v", view)
	}
}

func TestGraphCitationRequiresOneUnambiguousQuoteFromTheCallersOwnReceipt(t *testing.T) {
	f := newGraphFixture(t, false)
	caller := GraphCaller{ThreadID: f.owner, TurnID: f.turn.ID, AgentID: "manager", CurrentToolCallID: "update", ToolEvidenceOnly: true}
	const body = "The receipt shows 111 and checks the archive."
	good := f.toolCitation("archive", body, "checks the archive")
	ref := good[0].SourceRef
	otherThread, otherTurn := f.newTurn()
	for _, event := range []Event{
		{ThreadID: otherThread.ID, TurnID: otherTurn.ID, AgentID: "worker", Kind: "tool_call", ToolCallID: "worker-only", Text: "inspect({})"},
		{ThreadID: otherThread.ID, TurnID: otherTurn.ID, AgentID: "worker", Kind: "tool_result", ToolCallID: "worker-only", Text: "another archive checked"},
	} {
		if err := f.s.AppendEvent(&event); err != nil {
			t.Fatal(err)
		}
	}
	create := func(citations []graph.Citation) graph.Batch {
		return graph.Batch{StrictEvidence: true, Todos: []graph.TodoInput{{Title: "Check the archive", Citations: citations}}}
	}
	for _, tc := range []struct {
		name      string
		citations []graph.Citation
	}{
		{"missing", nil},
		{"too-many", make([]graph.Citation, graph.MaxOwnToolCalls+1)},
		{"blank", []graph.Citation{{SourceRef: ref, Quote: " \n "}}},
		{"invalid-utf8", []graph.Citation{{SourceRef: ref, Quote: "\xff"}}},
		{"too-long", []graph.Citation{{SourceRef: ref, Quote: strings.Repeat("x", graph.MaxCitationQuote+1)}}},
		{"overlap", []graph.Citation{{SourceRef: ref, Quote: "11"}}},
		{"call-sequence", []graph.Citation{{SourceRef: ref - 1, Quote: body}}},
		{"foreign-body-on-equal-sequence", []graph.Citation{{SourceRef: ref, Quote: "another archive checked"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if result, _, err := f.s.ApplyGraph(t.Context(), caller, create(tc.citations)); !errors.Is(err, graph.ErrInvalid) || result.Revision != 0 {
				t.Fatalf("invalid citation changed the graph: %+v, %v", result, err)
			}
		})
	}
	confirm := create(good)
	confirm.Todos[0].Status = graph.TodoDone
	f.citedApply(caller, confirm, nil)
	assertGraphPassage(t, f.read(GraphQuery{Todos: true}).Todos[0].Evidence, ref, body, good[0].Quote)
}

func TestGraphEvidenceEqualityDistinguishesPassagesInTheSameEvent(t *testing.T) {
	a := graph.Evidence{ThreadID: "thread", TurnID: "turn", Seq: 1, Span: &graph.EvidenceSpan{Start: 2, End: 5, SHA256: "first", EventSHA256: "receipt"}}
	b := a
	c := *a.Span
	b.Span = &c
	if !sameGraphEvidence([]graph.Evidence{a}, []graph.Evidence{b}) {
		t.Fatal("the same passage decoded twice was treated as a new source")
	}
	c.Start, c.End, c.SHA256 = 7, 9, "second"
	if sameGraphEvidence([]graph.Evidence{a}, []graph.Evidence{b}) {
		t.Fatal("distinct passages in one event were treated as identical")
	}
	b.Span = nil
	if sameGraphEvidence([]graph.Evidence{a}, []graph.Evidence{b}) {
		t.Fatal("an unverified event reference was treated as identical to an exact passage")
	}
}

func TestGraphSuccessfulToolReceiptsCanSettleWorkWithOrWithoutStructuredOutput(t *testing.T) {
	f := newGraphFixture(t, false)
	caller := GraphCaller{ThreadID: f.owner, TurnID: f.turn.ID, AgentID: "manager", CurrentToolCallID: "update", ToolEvidenceOnly: true}
	for _, tc := range []struct{ id, body, quote string }{
		{"json", `{"exit_code":0,"error":null,"stdout":"All five invoices reconciled"}`, "All five invoices reconciled"},
		{"text", "{notes}\nAll five receipts verified", "All five receipts verified"},
	} {
		create := graph.Batch{Todos: []graph.TodoInput{{Title: tc.quote, Status: graph.TodoDone, Citations: f.toolCitation(tc.id, tc.body, tc.quote)}}}
		f.citedApply(caller, create, nil)
	}
	if view := f.read(GraphQuery{Todos: true, Status: graph.TodoDone}); len(view.Todos) != 2 || view.Revision != 2 {
		t.Fatalf("successful receipts did not settle both items: %+v", view)
	}
}

func TestGraphFileIdentityKeepsTheRelativePathWhenReceiptsAreUncertain(t *testing.T) {
	f := newGraphFixture(t, false)
	const relative = "reports/review.txt"
	const write = `write({"file_path":"reports/review.txt"})`
	const body = "Updated file /workspace/reports/review.txt (20 bytes)"
	const windowsPath = `D:\workspace\reports\review.txt`
	const windowsBody = "Updated file " + windowsPath + " (20 bytes)"
	caller := GraphCaller{ThreadID: f.owner, TurnID: f.turn.ID, AgentID: "manager", CurrentToolCallID: "update", ToolEvidenceOnly: true}
	receipt := func(id, call, body, quote string) []graph.Citation {
		t.Helper()
		f.citationEvent(f.turn, "tool_call", id, call)
		result := f.citationEvent(f.turn, "tool_result", id, body)
		return []graph.Citation{{SourceRef: result.Seq, Quote: quote}}
	}
	add := func(path string, citations []graph.Citation) graph.SubjectResult {
		t.Helper()
		return f.citedApply(caller, graph.Batch{Subjects: []graph.SubjectInput{{Kind: "file", Attrs: map[string]any{"path": path}, Citations: citations}}}, nil).Subjects[0]
	}
	for _, tc := range []struct{ name, call, body, quote string }{
		{"quote-without-path", write, body, "20 bytes"},
		{"read-lookalike", `read({"file_path":"reports/review.txt"})`, body, body},
		{"bad-args", `write({"file_path":})`, body, body},
		{"whitespace-in-call-path", `write({"file_path":"reports/review.txt "})`, body, body},
		{"non-write-result", write, "Read file /workspace/reports/review.txt", "/workspace/reports/review.txt"},
		{"malformed-count", write, "Updated file /workspace/reports/review.txt (many bytes)", "/workspace/reports/review.txt"},
		{"parent-in-result", write, "Updated file /workspace/../archive/reports/review.txt (20 bytes)", "/workspace/../archive/reports/review.txt"},
	} {
		if row := add(relative, receipt(tc.name, tc.call, tc.body, tc.quote)); row.Name != relative {
			t.Fatalf("%s: uncertain receipt guessed an absolute path %q", tc.name, row.Name)
		}
	}
	unix := receipt("unix-write", write, body, body)
	windows := receipt("windows-write", write, windowsBody, windowsPath)
	if row := add(relative, append(unix, windows...)); row.Name != relative {
		t.Fatalf("conflicting exact receipts picked %q as identity", row.Name)
	}
	if row := add(relative, windows); row.Name != "D:/workspace/reports/review.txt" {
		t.Fatalf("Windows receipt lost its exact identity: %+v", row)
	}
	if row := add("/private/reports/review.txt", unix); row.Name != "/private/reports/review.txt" {
		t.Fatalf("an absolute input moved to the receipt's different location: %+v", row)
	}
}

func TestGraphReplayedFileIdentityRequiresOnePriorToolCall(t *testing.T) {
	f := newGraphFixture(t, false)
	const relative = "reports/review.txt"
	const receipt = "Updated file /workspace/reports/review.txt (20 bytes)"
	message := f.citationEvent(f.turn, "user_message", "", receipt)
	unpaired := f.citationEvent(f.turn, "tool_result", "unpaired", receipt)
	late := f.citationEvent(f.turn, "tool_result", "out-of-order", receipt)
	f.citationEvent(f.turn, "tool_call", "out-of-order", `write({"file_path":"reports/review.txt"})`)
	if err := f.s.FinishTurn(f.turn.ID, TurnDone, "", ""); err != nil {
		t.Fatal(err)
	}
	replay := &Turn{ThreadID: f.owner, GraphReplay: true}
	if err := f.s.CreateTurn(replay); err != nil {
		t.Fatal(err)
	}
	caller := GraphCaller{ThreadID: f.owner, TurnID: replay.ID, CitationSources: map[int64]GraphCitationSource{}}
	for _, event := range []Event{message, unpaired, late} {
		caller.CitationSources[event.Seq] = GraphCitationSource{ThreadID: event.ThreadID, TurnID: event.TurnID, Seq: event.Seq, Text: event.Text}
		citations := []graph.Citation{{SourceRef: event.Seq, Quote: receipt}}
		result := f.citedApply(caller, graph.Batch{Subjects: []graph.SubjectInput{{Kind: "file", Attrs: map[string]any{"path": relative}, Citations: citations}}}, nil)
		if row := result.Subjects[0]; row.Name != relative {
			t.Fatalf("%s with no preceding paired call selected an absolute path: %+v", event.Kind, row)
		}
	}
}

func TestGraphFileReconciliationRollsBackIfThePairedCallCannotBeRead(t *testing.T) {
	f := newGraphFixture(t, false)
	f.citationEvent(f.turn, "tool_call", "write-report", `write({"file_path":"reports/review.txt"})`)
	const receipt = "Updated file /workspace/reports/review.txt (20 bytes)"
	event := f.citationEvent(f.turn, "tool_result", "write-report", receipt)
	citations := []graph.Citation{{SourceRef: event.Seq, Quote: receipt}}
	caller := GraphCaller{ThreadID: f.owner, TurnID: f.turn.ID, AgentID: "manager", CurrentToolCallID: "update", ToolEvidenceOnly: true}
	want := errors.New("paired call query failed")
	if err := f.s.DB().Callback().Query().Before("gorm:query").Register("test:refuse-paired-call", func(tx *gorm.DB) {
		if tx.Statement.Table == "events" && len(tx.Statement.Selects) == 2 && tx.Statement.Selects[0] == "seq" && tx.Statement.Selects[1] == "text" {
			_ = tx.AddError(want)
		}
	}); err != nil {
		t.Fatal(err)
	}
	f.citedApply(caller, graph.Batch{Subjects: []graph.SubjectInput{
		{Kind: "other", Attrs: map[string]any{"name": "Review"}, Citations: citations},
		{Kind: "file", Attrs: map[string]any{"path": "reports/review.txt"}, Citations: citations},
	}}, want)
	if view := f.read(GraphQuery{All: true}); view.Revision != 0 || len(view.Subjects) != 0 {
		t.Fatalf("a storage error left a partly committed work record: %+v", view)
	}
}

func TestGraphLinkReviewRequiresAnExplicitValidVersionAndKeepsCorroboration(t *testing.T) {
	f := newGraphFixture(t, false)
	caller := GraphCaller{ThreadID: f.owner, TurnID: f.turn.ID, AgentID: "manager", CurrentToolCallID: "update", ToolEvidenceOnly: true}
	origin := f.toolCitation("initial-link", "Archive owns the March report", "Archive owns the March report")
	newer := f.toolCitation("new-link-evidence", "The March index also lists Archive as owner", "March index also lists Archive")
	attrs := map[string]any{"detail": "March"}
	for i := 1; i < graph.MaxLinkAttrs; i++ {
		attrs[fmt.Sprintf("attribute_%d", i)] = "value"
	}
	created := f.citedApply(caller, graph.Batch{Subjects: []graph.SubjectInput{
		{Ref: "owner", Kind: "company", Attrs: map[string]any{"name": "Archive"}, Citations: origin},
		{Ref: "record", Kind: "file", Attrs: map[string]any{"path": "reports/march.md"}, Citations: origin},
	}, Links: []graph.LinkInput{{From: "owner", To: "record", Rel: "owns", Attrs: attrs, Citations: origin}}}, nil)
	linkID := created.Links[0].ID
	for _, tc := range []graph.LinkInput{
		{ID: linkID},
		{ID: linkID, Version: -1},
		{ID: "lk_other_owner", Version: 1},
		{ID: linkID, Version: 1, Status: "invalid-state"},
		{ID: linkID, Version: 1, Attrs: map[string]any{"detail": []string{"a", "b"}}},
		{ID: linkID, Version: 1, Attrs: map[string]any{"extra": "would exceed maximum"}},
		{ID: linkID, Version: 1, Status: graph.LinkSuperseded},
	} {
		tc.Citations = newer
		f.citedApply(caller, graph.Batch{Links: []graph.LinkInput{tc}}, graph.ErrInvalid)
	}
	if view := f.read(GraphQuery{All: true, IncludeHistory: true}); view.Revision != created.Revision || len(view.Links) != 1 || view.Links[0].Version != 1 || len(view.Links[0].History) != 0 {
		t.Fatalf("a refused correction changed the link: %+v", view)
	}
	for _, citations := range [][]graph.Citation{origin, newer} {
		review := graph.LinkInput{ID: linkID, Version: 1, Citations: citations}
		if row := f.citedApply(caller, graph.Batch{Links: []graph.LinkInput{review}}, nil).Links[0]; row.Version != 1 || row.Status != graph.LinkCurrent || row.Created {
			t.Fatalf("corroboration changed the link's version or identity: %+v", row)
		}
	}
	view := f.read(GraphQuery{All: true, IncludeHistory: true})
	if row := view.Links[0]; len(row.Evidence) != 2 || len(row.History) != 0 {
		t.Fatalf("link corroboration duplicated or replaced the original evidence: %+v", row)
	}
	replacement := f.toolCitation("link-replacement", "The April report corrects the date", "April report corrects the date")
	batch := graph.Batch{
		Subjects: []graph.SubjectInput{{Kind: "file", Attrs: map[string]any{"path": "reports/april.md"}, Citations: replacement}},
		Links:    []graph.LinkInput{{ID: linkID, Version: 1, Attrs: map[string]any{"detail": "April"}, Citations: replacement}},
	}
	for _, tc := range []struct{ operation, errText string }{
		{"RAISE(IGNORE)", "link changed during revision"},
		{"RAISE(ABORT, 'fixture link update refused')", "fixture link update refused"},
	} {
		trigger := "CREATE TRIGGER fixture_link_error BEFORE UPDATE ON graph_links BEGIN SELECT " + tc.operation + "; END"
		if err := f.s.DB().Exec(trigger).Error; err != nil {
			t.Fatal(err)
		}
		if result, _, err := f.s.ApplyGraph(t.Context(), caller, batch); err == nil || !strings.Contains(err.Error(), tc.errText) || result.Revision != 0 {
			t.Fatalf("storage refused the link update but returned %+v, %v", result, err)
		}
		if err := f.s.DB().Exec("DROP TRIGGER fixture_link_error").Error; err != nil {
			t.Fatal(err)
		}
		if after := f.read(GraphQuery{All: true, IncludeHistory: true}); after.Revision != view.Revision || len(after.Subjects) != 2 || after.Links[0].Version != 1 || len(after.Links[0].History) != 0 {
			t.Fatalf("failed link correction partially committed the write: %+v", after)
		}
	}
}
