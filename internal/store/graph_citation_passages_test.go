package store

import (
	"errors"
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
	for _, rejected := range []graph.Citation{
		{SourceRef: ref, Quote: quote},
		{SourceRef: ref, Passage: stdout.ID},
		{SourceRef: ref, Quote: "inspect Archive report", Passage: stdout.ID},
		{SourceRef: ref, Quote: quote, Passage: "p_not-offered"},
		{SourceRef: ref, Quote: quote, Passage: foreignPassages[1].ID},
		{SourceRef: otherRef, Quote: quote, Passage: stdout.ID},
	} {
		f.citedApply(caller, batch(rejected), graph.ErrInvalid)
	}
	selected := graph.Citation{SourceRef: ref, Quote: quote, Passage: stdout.ID}
	f.citedApply(caller, batch(selected), nil)
	view := f.read(GraphQuery{Todos: true})
	if view.Revision != 1 || len(view.Todos) != 1 || len(view.Todos[0].OriginEvidence) != 1 {
		t.Fatalf("refused choices left rows, or good passage was lost: %+v", view)
	}
	span := view.Todos[0].OriginEvidence[0].Span
	if start := strings.LastIndex(body, quote); span == nil || span.Start != start || span.End != start+len(quote) || span.SHA256 != graphTextSHA(quote) || span.EventSHA256 != graphTextSHA(body) {
		t.Fatalf("passage selected the wrong occurrence: %+v", span)
	}
	changed := strings.Replace(body, "inspect", "process", 1)
	if err := f.s.DB().Model(&Event{}).Where("thread_id = ? AND seq = ?", f.owner, ref).UpdateColumn("text", changed).Error; err != nil {
		t.Fatal(err)
	}
	f.citedApply(caller, batch(selected), graph.ErrInvalid)
	if rows := f.read(GraphQuery{Todos: true}).Todos; len(rows) != 1 || !rows[0].OriginEvidence[0].Unavailable {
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

func TestGraphOfferedWindowsKeepAUTF8SafeBoundAndTheEndOfLongResults(t *testing.T) {
	const tail = "异步核对完成。"
	const other = "Final observation is usable."
	body := strings.Repeat("原", graphPassageBytes*graphPassageLimit) + "\n\n" + tail + "\n" + other
	source := GraphCitationSource{ThreadID: "thread", TurnID: "turn", Seq: 1, Text: body}
	passages := GraphCitationPassages(source, 1)
	if len(passages) != graphPassageLimit || passages[len(passages)-1].Text != other {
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
