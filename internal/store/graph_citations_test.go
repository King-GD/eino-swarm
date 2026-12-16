package store

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
)

func (f *graphFixture) citationEvent(turn *Turn, kind, callID, text string) Event {
	f.t.Helper()
	row := Event{ThreadID: turn.ThreadID, TurnID: turn.ID, AgentID: "manager", Kind: kind, ToolCallID: callID, Text: text}
	if err := f.s.AppendEvent(&row); err != nil {
		f.t.Fatal(err)
	}
	return row
}

func (f *graphFixture) toolCitation(callID, body, quote string) []graph.Citation {
	f.t.Helper()
	f.citationEvent(f.turn, "tool_call", callID, "inspect({})")
	event := f.citationEvent(f.turn, "tool_result", callID, body)
	return []graph.Citation{{SourceRef: event.Seq, Quote: quote}}
}

func (f *graphFixture) citedApply(caller GraphCaller, batch graph.Batch, expected error) graph.Result {
	f.t.Helper()
	result, replayed, err := f.s.ApplyGraph(f.t.Context(), caller, batch)
	if !errors.Is(err, expected) || replayed {
		f.t.Fatalf("write expected %v, got %v, replayed=%t", expected, err, replayed)
	}
	return result
}

// Two rows may cite different passages in the same event. Neither the other
// row's result nor an edited copy of the event proves the stored passage.
func TestGraphItemCitationsSeparateClaimsAndDetectChangedEvents(t *testing.T) {
	f := newGraphFixture(t, true)
	caller := GraphCaller{ThreadID: f.owner, TurnID: f.turn.ID, AgentID: "manager", CurrentToolCallID: "update", ToolEvidenceOnly: true}
	body := "项目甲 result is ready. Project Beta was reviewed. Alpha owns Beta. Check the archive."
	alpha := f.toolCitation("results", body, "项目甲 result is ready")
	ref := alpha[0].SourceRef
	cite := func(quote string) []graph.Citation { return []graph.Citation{{SourceRef: ref, Quote: quote}} }
	batch := graph.Batch{StrictEvidence: true, Subjects: []graph.SubjectInput{
		{Ref: "a", Kind: "company", Attrs: map[string]any{"name": "Alpha"}, Status: graph.StatusConfirmed, Citations: alpha},
		{Ref: "b", Kind: "company", Attrs: map[string]any{"name": "Beta"}, Citations: cite("Project Beta was reviewed")},
	}, Links: []graph.LinkInput{{From: "a", To: "b", Rel: "owns", Citations: cite("Alpha owns Beta")}},
		Todos: []graph.TodoInput{{Title: "Check the archive", Citations: cite("Check the archive")}}}
	bad := batch
	bad.Links = []graph.LinkInput{{From: "a", To: "b", Rel: "owns", Citations: cite("Support invented by the model")}}
	f.citedApply(caller, bad, graph.ErrInvalid)
	if before := f.read(GraphQuery{All: true}); before.Revision != 0 || len(before.Subjects)+len(before.Links)+len(before.Todos) != 0 {
		t.Fatalf("a bad per-item citation left partial rows: %+v", before)
	}
	result := f.citedApply(caller, batch, nil)
	view := f.read(GraphQuery{All: true})
	for _, row := range view.Subjects {
		want := "Project Beta was reviewed"
		if row.Name == "Alpha" {
			want = alpha[0].Quote
		}
		assertGraphPassage(t, row.Evidence, ref, body, want)
	}
	if len(view.Links) != 1 || len(view.Todos) != 1 || len(view.Todos[0].Evidence) != 0 {
		t.Fatalf("origin and settlement were conflated: %+v", view)
	}
	assertGraphPassage(t, view.Links[0].Evidence, ref, body, "Alpha owns Beta")
	assertGraphPassage(t, view.Todos[0].OriginEvidence, ref, body, "Check the archive")
	if _, err := f.s.MergeTaskGraph(t.Context(), f.owner, f.project); err != nil {
		t.Fatal(err)
	}
	project, err := f.s.ReadGraph(t.Context(), f.project, GraphQuery{All: true})
	if err != nil || len(project.Todos) != 1 {
		t.Fatalf("explicit project merge: %v %+v", err, project.Todos)
	}
	assertGraphPassage(t, project.Todos[0].OriginEvidence, ref, body, "Check the archive")
	if err := f.s.DB().Model(&Event{}).Where("thread_id = ? AND seq = ?", f.owner, ref).UpdateColumn("text", body+" Changed.").Error; err != nil {
		t.Fatal(err)
	}
	view = f.read(GraphQuery{ID: result.Subjects[0].ID})
	if len(view.Links) != 1 || !view.Links[0].Evidence[0].Unavailable || !view.Subjects[0].Evidence[0].Unavailable {
		t.Fatalf("an edited original event passed readback verification: %+v", view)
	}
}

func TestGraphTodoCompletionRejectsAcknowledgementsAndUnfinishedResults(t *testing.T) {
	f := newGraphFixture(t, false)
	caller := GraphCaller{ThreadID: f.owner, TurnID: f.turn.ID, AgentID: "manager", CurrentToolCallID: "update", ToolEvidenceOnly: true, RequireItemCitations: true}
	const title = "Verify the archive"
	initial := f.toolCitation("action", title, title)
	item := f.citedApply(caller, graph.Batch{Todos: []graph.TodoInput{{Title: title, Citations: initial}}}, nil).Todos[0]
	for _, tc := range []struct{ name, body, quote string }{
		{"bare verb", "done", "done"},
		{"quoted JSON string", `"success"`, `"success"`},
		{"JSON acknowledgement", `{"ok":true,"exit_code":0,"stdout":"done"}`, `{"ok":true,"exit_code":0,"stdout":"done"}`},
		{"JSON acknowledgement field", `{"ok":true,"stdout":"ok"}`, `"stdout":"ok"`},
		{"decoded JSON acknowledgement", `{"ok":true,"stdout":"\nOK\n"}`, "\nOK\n"},
		{"operation still underway", `{"status":"in-progress","message":"Archive verification accepted"}`, `Archive verification accepted`},
		{"partial operation", `{"status":"partial","stdout":"Verified one file"}`, "Verified one file"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			citations := f.toolCitation(tc.name, tc.body, tc.quote)
			f.citedApply(caller, graph.Batch{Todos: []graph.TodoInput{{ID: item.ID, Version: item.Version, Status: graph.TodoDone, Citations: citations}}}, graph.ErrInvalid)
			if current := f.read(GraphQuery{Todos: true}); current.Revision != 1 || current.Todos[0].Status != graph.TodoOpen {
				t.Fatalf("unfinished result changed the action: %+v", current)
			}
		})
	}

	const outcome = "Archive checksum and all 8 entries verified"
	proof := f.toolCitation("outcome", `{"ok":true,"stdout":"`+outcome+`"}`, `"stdout":"`+outcome+`"`)
	duplicate := graph.Batch{Todos: []graph.TodoInput{{Title: title, Status: graph.TodoDone, Citations: proof}}}
	f.citedApply(caller, duplicate, graph.ErrConflict)
	f.citedApply(caller, graph.Batch{Todos: []graph.TodoInput{{Title: title, Citations: initial}}}, nil)
	f.citedApply(caller, duplicate, graph.ErrConflict)
	settled := f.citedApply(caller, graph.Batch{Todos: []graph.TodoInput{{ID: item.ID, Version: item.Version, Status: graph.TodoDone, Citations: proof}}}, nil)
	if settled.Todos[0].ID != item.ID || settled.Todos[0].Status != graph.TodoDone {
		t.Fatalf("the verified action could not settle in place: %+v", settled)
	}
}

func assertGraphPassage(t *testing.T, evidence []graph.Evidence, seq int64, body, quote string) {
	t.Helper()
	if len(evidence) != 1 || evidence[0].Seq != seq || evidence[0].Span == nil || evidence[0].Unavailable {
		t.Fatalf("missing exact recorded passage: %+v", evidence)
	}
	span := evidence[0].Span
	if offset := strings.Index(body, quote); span.Start != offset || span.End != offset+len(quote) ||
		span.SHA256 != graphTextSHA(quote) || span.EventSHA256 != graphTextSHA(body) {
		t.Fatalf("incorrect passage offsets or hashes: %+v", span)
	}
}

func TestGraphCorrectionsRequireNewEvidenceAndPreserveHistoryOnRetry(t *testing.T) {
	f := newGraphFixture(t, true)
	caller := GraphCaller{ThreadID: f.owner, TurnID: f.turn.ID, AgentID: "manager", CurrentToolCallID: "update", ToolEvidenceOnly: true}
	older := f.toolCitation("first", "Initial schedule starts in May. Wait for the May report.", "Initial schedule starts in May")
	result := f.citedApply(caller, graph.Batch{StrictEvidence: true, Subjects: []graph.SubjectInput{
		{Ref: "a", Kind: "company", Attrs: map[string]any{"name": "Archive"}, Citations: older},
		{Ref: "b", Kind: "other", Attrs: map[string]any{"name": "shipment"}, Citations: older},
	}, Links: []graph.LinkInput{{From: "a", To: "b", Rel: "schedules", Attrs: map[string]any{"detail": "May"}, Citations: older}},
		Todos: []graph.TodoInput{{Title: "Wait for the May report", Citations: older}}}, nil)
	if result.Links[0].Version != 1 || result.Links[0].Status != graph.LinkCurrent {
		t.Fatalf("new link replay receipt lacks version/status: %+v", result.Links[0])
	}
	linkID, todoID := result.Links[0].ID, result.Todos[0].ID
	link := graph.LinkInput{ID: linkID, Version: 1, Status: graph.LinkSuperseded, Attrs: map[string]any{"detail": "June replaces May"}, Citations: older}
	f.citedApply(caller, graph.Batch{Links: []graph.LinkInput{link}}, graph.ErrConflict)
	newer := f.toolCitation("correction", "The June schedule replaces May and its report is no longer needed.", "The June schedule replaces May")
	link.Citations = newer
	wrong := link
	wrong.From, wrong.To, wrong.Rel = result.Subjects[1].ID, result.Subjects[0].ID, "schedules"
	f.citedApply(caller, graph.Batch{Links: []graph.LinkInput{wrong}}, graph.ErrInvalid)
	link.From, link.To, link.Rel = result.Subjects[0].ID, result.Subjects[1].ID, "schedules"
	batch := graph.Batch{StrictEvidence: true, Links: []graph.LinkInput{link},
		Todos: []graph.TodoInput{{ID: todoID, Version: 1, Status: graph.TodoSuperseded, Result: "New schedule replaces May", Citations: newer}}}
	caller.ReceiptKey = "correct-status"
	caller.ReceiptHash, _ = HashGraphBatch(batch)
	updated := f.citedApply(caller, batch, nil)
	if updated.Links[0].Version != 2 || updated.Todos[0].Version != 2 {
		t.Fatalf("correction did not move versions atomically: %+v", updated)
	}
	if replay, hit, err := f.s.ApplyGraph(t.Context(), caller, batch); err != nil || !hit || !reflect.DeepEqual(replay, updated) {
		t.Fatalf("same-body retry changed its outcome: %+v, hit=%v, err=%v", replay, hit, err)
	}
	if live := f.read(GraphQuery{All: true}); len(live.Links)+len(live.Todos) != 0 || live.Revision != updated.Revision {
		t.Fatalf("old findings were current or version advanced for a retry: %+v", live)
	}
	if panel := f.read(GraphQuery{All: true, IncludeSupersededTodos: true}); len(panel.Links) != 0 || len(panel.Todos) != 1 || panel.Todos[0].Status != graph.TodoSuperseded {
		t.Fatalf("panel should show the superseded action without its superseded relationship: %+v", panel)
	}
	view := f.read(GraphQuery{All: true, IncludeHistory: true})
	if len(view.Links) != 1 || len(view.Links[0].History) != 1 || view.Links[0].History[0].Attrs["detail"] != "May" ||
		len(view.Todos) != 1 || view.Todos[0].Status != graph.TodoSuperseded {
		t.Fatalf("correction dropped history: %+v", view)
	}
	assertGraphPassage(t, view.Links[0].History[0].Evidence, older[0].SourceRef, "Initial schedule starts in May. Wait for the May report.", older[0].Quote)
	if view.Todos[0].OriginEvidence[0].Seq == view.Todos[0].Evidence[0].Seq {
		t.Fatalf("superseded work lost its proposal source: %+v", view.Todos[0])
	}
	caller.ReceiptKey, caller.ReceiptHash = "", ""
	f.citedApply(caller, batch, graph.ErrConflict)
	if byStatus := f.read(GraphQuery{Todos: true, Status: graph.TodoSuperseded}); len(byStatus.Todos) != 1 {
		t.Fatalf("superseded state cannot be explicitly read: %+v", byStatus)
	}
}

func TestGraphSemanticCannotUseAnAssistantClaimToSettleWork(t *testing.T) {
	f := newGraphFixture(t, false)
	first := f.citationEvent(f.turn, "done", "", "Plan the archival review. A draft completion summary was written.")
	f.citationEvent(f.turn, "tool_call", "observed", "inspect({})")
	actual := f.citationEvent(f.turn, "tool_result", "observed", "Archive reconciliation: all 27 records agree.")
	if err := f.s.FinishTurn(f.turn.ID, TurnDone, first.Text, ""); err != nil {
		t.Fatal(err)
	}
	job := &Turn{ThreadID: f.owner, GraphReplay: true, GraphReplayMode: "semantic", GraphTools: true}
	if err := f.s.CreateTurn(job); err != nil {
		t.Fatal(err)
	}
	caller := GraphCaller{ThreadID: f.owner, TurnID: job.ID, CitationSources: map[int64]GraphCitationSource{
		1: {ThreadID: f.owner, TurnID: first.TurnID, Seq: first.Seq, Text: "Plan the archival review."},
		2: {ThreadID: f.owner, TurnID: actual.TurnID, Seq: actual.Seq, Start: len("Archive reconciliation: "), Text: "all 27 records agree."},
		3: {ThreadID: "th_unrelated", TurnID: first.TurnID, Seq: first.Seq, Text: first.Text},
		4: {ThreadID: f.owner, TurnID: first.TurnID, Seq: first.Seq, Text: "An inaccurate excerpt"},
	}}
	set := func(ref int64, quote, status string) graph.Batch {
		return graph.Batch{StrictEvidence: true, Todos: []graph.TodoInput{{Title: "Review archive", Status: status,
			Citations: []graph.Citation{{SourceRef: ref, Quote: quote}}}}}
	}
	f.citedApply(caller, set(1, "Plan the archival review", graph.TodoDone), graph.ErrInvalid)
	f.citedApply(caller, set(1, "A draft completion summary was written", graph.TodoOpen), graph.ErrInvalid)
	f.citedApply(caller, set(3, "Plan the archival review", graph.TodoOpen), graph.ErrInvalid)
	f.citedApply(caller, set(4, "An inaccurate excerpt", graph.TodoOpen), graph.ErrConflict)
	initial := f.citedApply(caller, set(1, "Plan the archival review", graph.TodoOpen), nil)
	complete := set(2, "all 27 records agree", graph.TodoDone)
	complete.Todos[0].ID, complete.Todos[0].Version = initial.Todos[0].ID, initial.Todos[0].Version
	f.citedApply(caller, complete, nil)
	todo := f.read(GraphQuery{Todos: true}).Todos[0]
	if todo.Status != graph.TodoDone {
		t.Fatalf("verified tool result did not settle the recorded action: %+v", todo)
	}
	assertGraphPassage(t, todo.OriginEvidence, first.Seq, first.Text, "Plan the archival review")
	assertGraphPassage(t, todo.Evidence, actual.Seq, actual.Text, "all 27 records agree")
}

func TestGraphStableLegacyBatchHashDoesNotRequireCitationFields(t *testing.T) {
	batch := graph.Batch{Links: []graph.LinkInput{{From: "a", To: "b", Rel: "contains"}}, SourceRefs: []int64{7}}
	const original = `{"links":[{"from":"a","to":"b","rel":"contains"}],"source_refs":[7]}`
	raw, err := json.Marshal(batch)
	if err != nil || string(raw) != original || batch.UsesCitations() {
		t.Fatalf("legacy batch serialization changed: %s %v", raw, err)
	}
	if got, err := HashGraphBatch(batch); err != nil || got != graphTextSHA(original) {
		t.Fatalf("legacy idempotency hash changed: %q %v", got, err)
	}
}

func TestGraphOrdinaryLegacyArgumentsCanReplayButCannotCreateAnUncitedRecord(t *testing.T) {
	f := newGraphFixture(t, false)
	const receipt = "legacy-call"
	quotes := f.toolCitation("source", "The archive location is /workspace/archive.txt.", "archive.txt")
	batch := graph.Batch{
		Subjects:   []graph.SubjectInput{{Kind: "file", Attrs: map[string]any{"path": "/workspace/archive.txt"}}},
		SourceRefs: []int64{quotes[0].SourceRef},
	}
	hash, err := HashGraphBatch(batch)
	if err != nil {
		t.Fatal(err)
	}
	caller := GraphCaller{
		ThreadID: f.owner, TurnID: f.turn.ID, AgentID: "manager", CurrentToolCallID: "update",
		ToolEvidenceOnly: true, ReceiptKey: receipt, ReceiptHash: hash,
	}
	before, replayed, err := f.s.ApplyGraph(t.Context(), caller, batch)
	if err != nil || replayed || before.Revision == 0 {
		t.Fatalf("legacy write failed: %+v replayed=%v err=%v", before, replayed, err)
	}
	caller.RequireItemCitations = true
	after, replayed, err := f.s.ApplyGraph(t.Context(), caller, batch)
	if err != nil || !replayed || after.Revision != before.Revision {
		t.Fatalf("legacy receipt changed: %+v replayed=%v err=%v", after, replayed, err)
	}
	caller.ReceiptKey = "new-call"
	if _, _, err := f.s.ApplyGraph(t.Context(), caller, batch); !errors.Is(err, graph.ErrInvalid) {
		t.Fatalf("new ordinary write accepted legacy batch evidence: %v", err)
	}
}

func TestGraphFileIdentityRequiresTheExactOriginalWriteCall(t *testing.T) {
	f := newGraphFixture(t, false)
	caller := GraphCaller{ThreadID: f.owner, TurnID: f.turn.ID, AgentID: "manager", CurrentToolCallID: "update", ToolEvidenceOnly: true}
	const absolute = "/workspace/reports/summary.md"
	seed := f.apply(graph.Batch{Subjects: []graph.SubjectInput{{Kind: "file", Attrs: map[string]any{"path": absolute}}}})
	write := func(id, file, full string) []graph.Citation {
		f.citationEvent(f.turn, "tool_call", id, `write({"file_path":"`+file+`"})`)
		event := f.citationEvent(f.turn, "tool_result", id, "Updated file "+full+" (20 bytes)")
		return []graph.Citation{{SourceRef: event.Seq, Quote: event.Text}}
	}
	add := func(name string, citations []graph.Citation) graph.SubjectResult {
		return f.citedApply(caller, graph.Batch{Subjects: []graph.SubjectInput{{Kind: "file", Attrs: map[string]any{"path": name}, Citations: citations}}}, nil).Subjects[0]
	}
	confirmed := add("reports/summary.md", write("same-path", "reports/summary.md", absolute))
	if confirmed.ID != seed.Subjects[0].ID || confirmed.Created {
		t.Fatalf("an exact receipt did not resolve to the existing file: %+v", confirmed)
	}
	other := add("reports/summary.md", write("other-workspace", "reports/summary.md", "/another/reports/summary.md"))
	if other.ID == confirmed.ID || other.Name != "/another/reports/summary.md" {
		t.Fatalf("same basename in a different workspace lost its identity: %+v", other)
	}
	unverified := add("summary.md", write("suffix-only", "reports/summary.md", absolute))
	if unverified.ID == confirmed.ID || unverified.Name != "summary.md" {
		t.Fatalf("a matching suffix was incorrectly treated as proof: %+v", unverified)
	}
	if view := f.read(GraphQuery{All: true}); len(view.Subjects) != 3 || len(view.Links) != 0 {
		t.Fatalf("strict standalone file findings forced a semantic edge or lost a file: %+v", view)
	}
}

func TestGraphIncompleteOrFailedToolReceiptCannotSettleWork(t *testing.T) {
	for name, text := range map[string]string{
		"generic-ok":         "OK",
		"text-error":         "Error: The report was not read",
		"structured-error":   `{"error":{"message":"The report was not read"}}`,
		"mcp-error":          `{"isError":true,"text":"The report was not read"}`,
		"ok-false":           `{"ok":false,"text":"The report was not read"}`,
		"mixed-types":        `{"ok":false,"status":409,"text":"The report was not read"}`,
		"duplicate-status":   `{"success":false,"success":true,"text":"The report was not read"}`,
		"conflicting-status": `{"ok":true,"status":"rejected","text":"The report was not read"}`,
		"success-false":      `{"success":false,"text":"The report was not read"}`,
		"pending":            `{"status":"pending","attempt":"in progress"}`,
		"background":         `{"status":"running","session_id":"execution-1","stdout":"First invoice reviewed"}`,
		"unknown":            `{"status":"unknown","session_id":"execution-2","stdout":""}`,
		"failed":             `{"failed":true,"stdout":"First invoice reviewed"}`,
		"nonzero-exit":       `{"status":"exited","exit_code":9,"stdout":"First invoice reviewed"}`,
	} {
		t.Run(name, func(t *testing.T) {
			f := newGraphFixture(t, false)
			caller := GraphCaller{ThreadID: f.owner, TurnID: f.turn.ID, AgentID: "manager", CurrentToolCallID: "update", ToolEvidenceOnly: true}
			cites := f.toolCitation(name, text, text)
			f.citedApply(caller, graph.Batch{Todos: []graph.TodoInput{{Title: "Review all invoices", Status: graph.TodoDone, Citations: cites}}}, graph.ErrInvalid)
			if rows := f.read(GraphQuery{Todos: true}).Todos; len(rows) != 0 {
				t.Fatalf("uncorroborated acknowledgement created settled work: %+v", rows)
			}
		})
	}
}

func TestGraphExplicitReviewCanBackfillAnOldTodoOriginWithoutRecreatingIt(t *testing.T) {
	f := newGraphFixture(t, false)
	legacy := f.apply(graph.Batch{Todos: []graph.TodoInput{{Title: "Check the report"}}}).Todos[0]
	caller := GraphCaller{ThreadID: f.owner, TurnID: f.turn.ID, AgentID: "manager", CurrentToolCallID: "update", ToolEvidenceOnly: true}
	citations := f.toolCitation("verified-origin", "The report still requires checking", "report still requires checking")
	batch := graph.Batch{Todos: []graph.TodoInput{{ID: legacy.ID, Version: legacy.Version, Citations: citations}}}
	if updated := f.citedApply(caller, batch, nil).Todos[0]; updated.ID != legacy.ID || updated.Created || updated.Version != 2 {
		t.Fatalf("backfill recreated the action: %+v", updated)
	}
	if rows := f.read(GraphQuery{Todos: true}).Todos; len(rows) != 1 || len(rows[0].OriginEvidence) != 1 || len(rows[0].Evidence) != 0 {
		t.Fatalf("the open row did not keep only its verified origin: %+v", rows)
	}
}

func TestGraphConcurrentCorrectionsCannotBothReplaceTheSameLinkVersion(t *testing.T) {
	f := newGraphFixture(t, false)
	caller := GraphCaller{ThreadID: f.owner, TurnID: f.turn.ID, AgentID: "manager", CurrentToolCallID: "update", ToolEvidenceOnly: true}
	old := f.toolCitation("starting-date", "Review starts Friday", "Review starts Friday")
	link := f.citedApply(caller, graph.Batch{Subjects: []graph.SubjectInput{
		{Ref: "a", Kind: "company", Attrs: map[string]any{"name": "Archive"}, Citations: old},
		{Ref: "b", Kind: "other", Attrs: map[string]any{"name": "review"}, Citations: old},
	}, Links: []graph.LinkInput{{From: "a", To: "b", Rel: "schedules", Attrs: map[string]any{"detail": "Friday"}, Citations: old}}}, nil).Links[0]
	monday := f.toolCitation("monday-correction", "Review now starts Monday", "Review now starts Monday")
	tuesday := f.toolCitation("tuesday-correction", "Review now starts Tuesday", "Review now starts Tuesday")
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, input := range []graph.LinkInput{
		{ID: link.ID, Version: 1, Attrs: map[string]any{"detail": "Monday"}, Citations: monday},
		{ID: link.ID, Version: 1, Attrs: map[string]any{"detail": "Tuesday"}, Citations: tuesday},
	} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := f.s.ApplyGraph(t.Context(), caller, graph.Batch{Links: []graph.LinkInput{input}})
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	commits, conflicts := 0, 0
	for err := range results {
		switch {
		case err == nil:
			commits++
		case errors.Is(err, graph.ErrConflict):
			conflicts++
		default:
			t.Fatal(err)
		}
	}
	view := f.read(GraphQuery{IncludeHistory: true})
	if commits != 1 || conflicts != 1 || len(view.Links) != 1 || view.Links[0].Version != 2 || len(view.Links[0].History) != 1 {
		t.Fatalf("competing fixes escaped version validation: commits=%d conflicts=%d graph=%+v", commits, conflicts, view)
	}
}
