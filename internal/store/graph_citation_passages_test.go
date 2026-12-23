package store

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
)

func TestGraphOfferedPassageSelectsAnExactRepeatedQuoteInTheScopedReceipt(t *testing.T) {
	f := newGraphFixture(t, false)
	caller := GraphCaller{ThreadID: f.owner, TurnID: f.turn.ID, AgentID: "manager", CurrentToolCallID: "update", ToolEvidenceOnly: true}
	const body = `{"command":"inspect Archive report","stdout":"Archive report reconciled"}`
	const quote = "Archive report"
	citations := f.toolCitation("read-archive", body, quote)
	ref := citations[0].SourceRef
	passages, err := f.s.GraphSourcePassages(t.Context(), caller, ref)
	if err != nil || len(passages) != 2 || passages[0].Label != "command" || passages[1].Label != "stdout" {
		t.Fatalf("expected labeled original selections, got %+v, %v", passages, err)
	}
	stdout := passages[1]
	if stdout.Start != strings.Index(body, stdout.Text) || stdout.Text != `"Archive report reconciled"` || stdout.ID == passages[0].ID {
		t.Fatalf("passage did not locate exact original bytes: %+v", stdout)
	}
	if later, err := f.s.GraphSourcePassages(t.Context(), caller, ref); err != nil || !reflect.DeepEqual(later, passages) {
		t.Fatalf("read selector did not recreate stable choices: %+v, %v", later, err)
	}
	outside := caller
	outside.AgentID = "other-agent"
	for _, denied := range []struct {
		caller GraphCaller
		ref    int64
	}{{outside, ref}, {caller, ref - 1}, {caller, 0}} {
		if rows, err := f.s.GraphSourcePassages(t.Context(), denied.caller, denied.ref); !errors.Is(err, graph.ErrInvalid) || len(rows) != 0 {
			t.Fatalf("unscoped selector disclosed excerpts: %+v, %v", rows, err)
		}
	}
	otherRef := f.toolCitation("second-read", body, quote)[0].SourceRef
	foreignThread, foreignTurn := f.newTurn()
	f.citationEvent(foreignTurn, "tool_call", "foreign-read", "inspect({})")
	foreign := f.citationEvent(foreignTurn, "tool_result", "foreign-read", body)
	otherCaller := GraphCaller{ThreadID: foreignThread.ID, TurnID: foreignTurn.ID, AgentID: "manager", CurrentToolCallID: "update", ToolEvidenceOnly: true}
	foreignPassages, err := f.s.GraphSourcePassages(t.Context(), otherCaller, foreign.Seq)
	if err != nil || len(foreignPassages) != 2 || foreign.Seq != ref {
		t.Fatalf("expected the same sequence scoped to another owner's receipt: %+v, %v", foreignPassages, err)
	}
	batch := func(c graph.Citation) graph.Batch {
		return graph.Batch{Todos: []graph.TodoInput{{Title: "Review the archive", Citations: []graph.Citation{c}}}}
	}
	_, legacy, ok := strings.Cut(stdout.ID, ":")
	if !ok || !strings.HasPrefix(legacy, "p_") {
		t.Fatalf("the offered tool selector did not include a source reference: %q", stdout.ID)
	}
	for _, rejected := range []graph.Citation{
		{SourceRef: ref},
		{SourceRef: ref, Quote: quote},
		{SourceRef: ref, Quote: " ", Passage: stdout.ID},
		{SourceRef: ref, Quote: "inspect Archive report", Passage: stdout.ID},
		{SourceRef: ref, Passage: "p_not-offered"},
		{SourceRef: ref, Passage: foreignPassages[1].ID},
		{SourceRef: otherRef, Passage: stdout.ID},
		{Passage: fmt.Sprintf("%d:%s", otherRef, legacy)},
		{Passage: "0:" + legacy},
	} {
		f.citedApply(caller, batch(rejected), graph.ErrInvalid)
	}
	selected := graph.Citation{SourceRef: ref, Quote: quote, Passage: legacy}
	f.citedApply(caller, batch(selected), nil)
	view := f.read(GraphQuery{Todos: true})
	if view.Revision != 1 || len(view.Todos) != 1 || len(view.Todos[0].OriginEvidence) != 1 {
		t.Fatalf("refused choices left rows, or good passage was lost: %+v", view)
	}
	span := view.Todos[0].OriginEvidence[0].Span
	if start := strings.LastIndex(body, quote); span == nil || span.Start != start || span.End != start+len(quote) || span.SHA256 != graphTextSHA(quote) || span.EventSHA256 != graphTextSHA(body) {
		t.Fatalf("passage selected the wrong occurrence: %+v", span)
	}
	whole := graph.Citation{Passage: stdout.ID}
	newTodo := batch(whole)
	newTodo.Todos[0].Title = "Share the reconciled archive"
	f.citedApply(caller, newTodo, nil)
	rows := f.read(GraphQuery{Todos: true}).Todos
	if len(rows) != 2 || len(rows[1].OriginEvidence) != 1 {
		t.Fatalf("whole passage was not committed: %+v", rows)
	}
	span = rows[1].OriginEvidence[0].Span
	if span == nil || span.Start != stdout.Start || span.End != stdout.Start+len(stdout.Text) || span.SHA256 != graphTextSHA(stdout.Text) || span.EventSHA256 != graphTextSHA(body) {
		t.Fatalf("the full selected passage lost its exact bytes: %+v", span)
	}
	changed := strings.Replace(body, "inspect", "process", 1)
	if err := f.s.DB().Model(&Event{}).Where("thread_id = ? AND seq = ?", f.owner, ref).UpdateColumn("text", changed).Error; err != nil {
		t.Fatal(err)
	}
	f.citedApply(caller, batch(selected), graph.ErrInvalid)
	f.citedApply(caller, newTodo, graph.ErrInvalid)
	if rows := f.read(GraphQuery{Todos: true}).Todos; len(rows) != 2 || !rows[0].OriginEvidence[0].Unavailable || !rows[1].OriginEvidence[0].Unavailable {
		t.Fatalf("a replaced original renewed the stale passage: %+v", rows)
	}
}

func TestGraphSemanticPassageKeepsTheOriginalOffsetOfAnOfferedSuffix(t *testing.T) {
	f := newGraphFixture(t, false)
	const suffix = "第一份核对。第二份核对。"
	const body = "归档结果：\n" + suffix
	const quote = "核对"
	event := f.citationEvent(f.turn, "user_message", "", body)
	if err := f.s.FinishTurn(f.turn.ID, TurnDone, "", ""); err != nil {
		t.Fatal(err)
	}
	job := &Turn{ThreadID: f.owner, GraphReplay: true}
	if err := f.s.CreateTurn(job); err != nil {
		t.Fatal(err)
	}
	ref := -event.Seq
	window := GraphCitationSource{ThreadID: f.owner, TurnID: f.turn.ID, Seq: event.Seq, Start: len(body) - len(suffix), Text: suffix}
	options := GraphCitationPassages(window, ref)
	if len(options) != 2 || options[1].Text != "第二份核对。" || options[1].Start != strings.Index(body, options[1].Text) {
		t.Fatalf("suffix did not retain original UTF-8 offsets: %+v", options)
	}
	caller := GraphCaller{ThreadID: f.owner, TurnID: job.ID, CitationSources: map[int64]GraphCitationSource{ref: window, -ref: window}}
	batch := graph.Batch{Todos: []graph.TodoInput{{Title: "检查两份归档", Citations: []graph.Citation{{SourceRef: ref, Quote: quote, Passage: options[1].ID}}}}}
	wrong := batch
	wrong.Todos = []graph.TodoInput{{Title: "检查两份归档", Citations: []graph.Citation{{SourceRef: -ref, Quote: quote, Passage: options[1].ID}}}}
	f.citedApply(caller, wrong, graph.ErrInvalid)
	f.citedApply(caller, batch, nil)
	span := f.read(GraphQuery{Todos: true}).Todos[0].OriginEvidence[0].Span
	if want := strings.LastIndex(body, quote); span == nil || span.Start != want || span.End != want+len(quote) {
		t.Fatalf("stored offsets refer to a clipped copy of the source: %+v", span)
	}
}

func TestGraphModelOffersPassagesOnlyForBoundedVerifiedToolResults(t *testing.T) {
	f := newGraphFixture(t, false)
	caller := GraphCaller{ThreadID: f.owner, TurnID: f.turn.ID, AgentID: "manager", CurrentToolCallID: "update", ToolEvidenceOnly: true}
	f.toolCitation("not-selected", "Old archive result", "")
	f.toolCitation("large", strings.Repeat("核", 12*1024), "")
	ref := f.toolCitation("selected", `{"stdout":"The archive was checked."}`, "")[0].SourceRef
	f.citationEvent(f.turn, "tool_call", "pending", "inspect({})")
	sources, pending, err := f.s.GraphModelEvidenceSources(t.Context(), caller, func(id string) bool { return id == "pending" }, "large", "selected", "pending")
	if err != nil || !pending || len(sources) != 3 || sources[0].Ref != ref {
		t.Fatalf("expected stable refs plus a pending call: %+v, %t, %v", sources, pending, err)
	}
	want, err := f.s.GraphSourcePassages(t.Context(), caller, ref)
	if err != nil || !reflect.DeepEqual(sources[0].Passages, want) {
		t.Fatalf("model and write selectors disagree: %+v, %+v, %v", sources[0].Passages, want, err)
	}
	for _, source := range sources[1:] {
		if len(source.Passages) != 0 {
			t.Fatalf("unexpected materialization for old or large ref %d", source.Ref)
		}
	}
}

func TestGraphWholePassagesKeepCompletionEvidenceChecks(t *testing.T) {
	f := newGraphFixture(t, false)
	caller := GraphCaller{ThreadID: f.owner, TurnID: f.turn.ID, AgentID: "manager", CurrentToolCallID: "update", ToolEvidenceOnly: true}
	for name, body := range map[string]string{
		"bare":   `{"stdout":"OK"}`,
		"failed": `{"stdout":"Archive reconciled","status":"failed"}`,
		"good":   `{"stdout":"Archive reconciled","status":"done"}`,
	} {
		ref := f.toolCitation(name, body, "")[0].SourceRef
		parts, err := f.s.GraphSourcePassages(t.Context(), caller, ref)
		if err != nil || len(parts) == 0 || parts[0].Label != "stdout" {
			t.Fatalf("could not obtain the original receipt passage: %+v, %v", parts, err)
		}
		batch := graph.Batch{Todos: []graph.TodoInput{{
			Title: "Reconcile the archive", Status: graph.TodoDone, Result: "Archive reconciled",
			Citations: []graph.Citation{{SourceRef: ref, Passage: parts[0].ID}},
		}}}
		want := graph.ErrInvalid
		if name == "good" {
			want = nil
		}
		f.citedApply(caller, batch, want)
	}
	if view := f.read(GraphQuery{Todos: true}); view.Revision != 1 || len(view.Todos) != 1 || view.Todos[0].Status != graph.TodoDone {
		t.Fatalf("only the substantive successful source may settle the action: %+v", view)
	}
}

func TestGraphOfferedWindowsKeepAUTF8SafeBoundAndTheEndOfLongResults(t *testing.T) {
	const tail = "异步核对完成。"
	const other = "Final observation is usable."
	body := strings.Repeat("原", graphPassageBytes*graphPassageLimit) + "\n\n" + tail + "\n" + other
	source := GraphCitationSource{ThreadID: "thread", TurnID: "turn", Seq: 1, Text: body}
	passages := GraphCitationPassages(source, 1)
	if len(passages) != graphPassageLegacy || passages[len(passages)-1].Text != other {
		t.Fatalf("long result exceeded its bounded choices or hid its end: %d", len(passages))
	}
	for _, p := range passages {
		if !utf8.ValidString(p.Text) || len(p.Text) > graphPassageBytes || body[p.Start:p.Start+len(p.Text)] != p.Text {
			t.Fatalf("selector moved or split original bytes: %+v", p)
		}
	}
	if none := GraphCitationPassages(GraphCitationSource{}, 0); len(none) != 0 {
		t.Fatalf("an unidentified source was offered: %+v", none)
	}
}

func TestGraphCitationPassagesDistinguishJSONFieldsFromTextualToolResults(t *testing.T) {
	longLabel := strings.Repeat("report_section", 7)
	for _, tc := range []struct{ body, text, label string }{
		{`{"duration":123,"output":"verified report"}`, `"verified report"`, "output"},
		{`{"` + longLabel + `":"verified report"}`, `"verified report"`, ""},
		{`{"output":"verified report"} [incomplete receipt]`, `{"output":"verified report"} [incomplete receipt]`, ""},
		{`{"output":"verified report",}`, `{"output":"verified report",}`, ""},
		{`{"output":}`, `{"output":}`, ""},
		{`{"output":"verification pending"`, `{"output":"verification pending"`, ""},
		{"\u00a0{draft note}", "{draft note}", ""},
		{"The archive was reviewed. The source is recorded.", "The archive was reviewed.", ""},
	} {
		passages := GraphCitationPassages(GraphCitationSource{ThreadID: "owner", TurnID: "turn", Seq: 1, Text: tc.body}, 1)
		if len(passages) == 0 || passages[0].Text != tc.text || passages[0].Label != tc.label || passages[0].Start != strings.Index(tc.body, tc.text) {
			t.Fatalf("unexpected exact excerpt for %q: %+v", tc.body, passages)
		}
	}
}

func TestGraphCitationsWithoutAPassagePreserveTheirHistoricalReceiptHash(t *testing.T) {
	const oldBody = `{"todos":[{"title":"Check the archive","citations":[{"source_ref":70,"quote":"Archive checked"}]}]}`
	batch := graph.Batch{Todos: []graph.TodoInput{{Title: "Check the archive", Citations: []graph.Citation{{SourceRef: 70, Quote: "Archive checked"}}}}}
	if hash, err := HashGraphBatch(batch); err != nil || hash != graphTextSHA(oldBody) {
		t.Fatalf("the optional selector altered a durable receipt hash: %q, %v", hash, err)
	}
	batch.Todos[0].Citations[0].Passage = "p_selected"
	if hash, err := HashGraphBatch(batch); err != nil || hash == graphTextSHA(oldBody) {
		t.Fatalf("the receipt failed to bind the chosen occurrence: %q, %v", hash, err)
	}
}

func TestGraphOffersNeighboringRecordsWithinTheExistingTextBudget(t *testing.T) {
	f := newGraphFixture(t, false)
	caller := GraphCaller{ThreadID: f.owner, TurnID: f.turn.ID, AgentID: "manager", CurrentToolCallID: "update", ToolEvidenceOnly: true}
	const selected = "6|Cedar Atlas catalogued four original maps"
	body := strings.Join([]string{
		"encoding=utf-8 path=report.txt offset=1 limit=200", "1|Archive intake records",
		"2|Dune Press delivered five notebooks", "3|Slate Library filed two ledgers",
		"4|Willow Archive labelled nine inventories", "5|Otter Books issued one reprint",
		selected, "7|Flint Society inspected the index",
	}, "\n")
	citations := f.toolCitation("read-intake", body, selected)
	ref := citations[0].SourceRef
	passages, err := f.s.GraphSourcePassages(t.Context(), caller, ref)
	if err != nil || len(passages) != 8 || passages[6].Text != selected {
		t.Fatalf("a neighboring record disappeared from the passage menu: %+v, %v", passages, err)
	}
	_, _, err = f.s.ApplyGraph(t.Context(), caller, graph.Batch{
		Subjects: []graph.SubjectInput{{Kind: "company", Attrs: map[string]any{"name": "Cedar Atlas"},
			Citations: []graph.Citation{{Passage: passages[6].ID}}}},
	})
	if err != nil {
		t.Fatalf("a newly offered selection did not validate through the writer: %v", err)
	}
	view, err := f.s.ReadGraph(t.Context(), f.owner, GraphQuery{All: true})
	if err != nil || len(view.Subjects) != 1 || len(view.Subjects[0].Evidence) != 1 {
		t.Fatalf("stored selection is missing: %+v, %v", view, err)
	}
	span := view.Subjects[0].Evidence[0].Span
	if span == nil || body[span.Start:span.End] != selected {
		t.Fatalf("stored selection refers to different bytes: %+v", span)
	}

	var longLines []string
	for i := 0; i < 17; i++ {
		longLines = append(longLines, strings.Repeat(string(rune('a'+i)), graphPassageBytes))
	}
	longSource := GraphCitationSource{
		ThreadID: f.owner, TurnID: f.turn.ID, Seq: ref, Text: strings.Join(longLines, "\n"),
	}
	long := GraphCitationPassages(longSource, ref)
	if len(long) != graphPassageLegacy || long[0].Text != longLines[0] ||
		long[4].Text != longLines[4] || long[len(long)-1].Text != longLines[len(longLines)-1] {
		t.Fatalf("the capped menu lost an existing choice: %d passages", len(long))
	}
	bytes := 0
	for _, passage := range long {
		bytes += len(passage.Text)
	}
	if bytes != graphPassageTextBudget {
		t.Fatalf("the menu used %d text bytes, budget is %d", bytes, graphPassageTextBudget)
	}
}

func TestGraphModelPassageBudget(t *testing.T) {
	full := strings.Repeat("x", graphPassageTextBudget)
	many := strings.Repeat("x\n", graphPassageLimit)
	padded := strings.Repeat(" ", maxGraphPassageBodyBytes-2) + "a"
	for _, tc := range []struct {
		name   string
		bodies []string
		want   []int
	}{
		{"text exhausted", []string{full, full, full, full, "z"}, []int{6, 6, 6, 6, 0}},
		{"no partial selectors", []string{full, full, full, full[1:], "ab", "c"}, []int{6, 6, 6, 6, 0, 1}},
		{"choices exhausted", []string{many, many, many, many, "z"}, []int{12, 12, 12, 12, 0}},
		{"choice boundary", []string{many, many, many, "x", many}, []int{12, 12, 12, 1, 11}},
		{"body scan", []string{"", padded, padded, padded, padded, "abcde", "z"}, []int{0, 1, 1, 1, 1, 0, 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sources := make([]GraphEvidenceSource, len(tc.bodies))
			calls := []string{"", "missing"}
			bodies := map[string]string{}
			for i, body := range tc.bodies {
				id := fmt.Sprint(i)
				ref := int64(len(sources) - i)
				sources[ref-1] = GraphEvidenceSource{ToolCallID: id, Ref: ref, evidence: graph.Evidence{ThreadID: "t", TurnID: "r", Seq: ref}}
				calls = append(calls, id, id)
				bodies[id] = body
			}
			offerGraphModelPassages(sources, calls, func(id string) string {
				body, ok := bodies[id]
				if !ok {
					t.Fatalf("duplicate or ineligible read %q", id)
				}
				delete(bodies, id)
				return body
			})
			for i, n := range tc.want {
				s := sources[len(sources)-1-i]
				all := graphToolCitationPassages(GraphCitationSource{ThreadID: "t", TurnID: "r", Seq: s.Ref, Text: tc.bodies[i]}, s.Ref)
				if len(s.Passages) != n || (n > 0 && !reflect.DeepEqual(s.Passages, all[:n])) {
					t.Errorf("result %d got %d passages, want %d unchanged selectors", i, len(s.Passages), n)
				}
			}
		})
	}
}
