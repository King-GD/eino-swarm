package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/memory"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

func numberedTable(path, text string) string {
	raw := "encoding=utf-8 path=" + path + " offset=1 limit=200\n"
	for i, line := range strings.Split(text, "\n") {
		raw += fmt.Sprintf("%d|%s\n", i+1, line)
	}
	return raw
}

func TestProjectReferenceNumbersKeepSpellingAndOnlyCompareWithinALabel(t *testing.T) {
	notes := []memory.NoteRecord{{Text: "x 8 012 45.6 -4 9% abc12 8 18446744073709551616"}, {Text: "1 0 18446744073709551615"}}
	if got := numberReferences(notes); !slices.Equal(got, []uint64{8, 1, 0, ^uint64(0)}) {
		t.Fatal(got)
	}
	if numberReferences([]memory.NoteRecord{{Text: "1 2 3 4 5 6 7 8 9"}}) != nil {
		t.Fatal("selected only part of the references")
	}
	const path = "table.CSV"
	raw := numberedTable(path, "name,size,count,other\n\"a,b\",7,1,4\n杉,9,0,4\ncc,8,1,-\nd,07,2,4")
	model := &referenceNumbers{budget: 2048, values: []uint64{1, 4, 8}}
	got := model.rows(raw, path)
	var v []integerComparison
	if !strings.HasPrefix(got, numericGuide) || json.Unmarshal([]byte(strings.TrimPrefix(got, numericGuide)), &v) != nil || len(v) != 2 {
		t.Fatal(got)
	}
	count, size := v[0], v[1]
	if count.Reference != "1" || len(count.Rows) != 4 || count.Rows[0].Equal[0] != [2]string{"count", "1"} || count.Rows[1].Below[0][1] != "0" || count.Rows[2].Equal[0][1] != "1" ||
		size.Reference != "8" || len(size.Rows) != 3 || size.Rows[0].First != "a,b" || size.Rows[0].Below[0] != [2]string{"size", "7"} || size.Rows[1].First != "杉" || size.Rows[1].Above[0][1] != "9" {
		t.Fatal(got)
	}
	model.budget = len(got)
	if model.rows(raw, path) != got {
		t.Fatal("exact budget lost a comparison")
	}
	model.budget--
	if model.rows(raw, path) != "" {
		t.Fatal("partial comparison")
	}
	model.budget = 2048
	for _, bad := range []string{
		raw + "more", raw + "\x00", raw + "\xff", strings.Repeat("x", 8193),
		strings.Replace(raw, "offset=1", "offset=2", 1), strings.Replace(raw, "limit=200", "limit=5", 1),
		strings.Replace(raw, "limit=200", "limit=unknown", 1), strings.Replace(raw, "3|", "4|", 1),
		strings.Replace(raw, "杉,9", "杉", 1), raw + "6|\n", raw + "Graph source: record\n",
		numberedTable(path, "A,a\na,4\nb,9"), numberedTable(path, "n,2\na,4\nb,9"), numberedTable(path, "key,x\na,4"), numberedTable(path, "a\nb\nc"),
		numberedTable(path, "key,x\na,8\nb,8"), numberedTable(path, "a,b\nx,02\ny,9.1"),
		numberedTable(path, "a,b\nx,\"4\n3\"\ny,9"),
	} {
		if v := model.rows(bad, path); v != "" {
			t.Errorf("comparison on incomplete or ambiguous table: %q", v)
		}
	}
	if model.rows(raw, "table.txt") != "" {
		t.Fatal("misidentified reader")
	}
}

type projectRowCapture struct{ received []*schema.Message }

func (m *projectRowCapture) Generate(_ context.Context, messages []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	m.received = messages
	return schema.AssistantMessage("OK", nil), nil
}
func (m *projectRowCapture) Stream(_ context.Context, messages []*schema.Message, _ ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	m.received = messages
	return schema.StreamReaderFromArray([]*schema.Message{schema.AssistantMessage("OK", nil)}), nil
}

// Paired calls can arrive out of order. Don't guess among several reads
// or annotate a replayed tool message without its matching call.
func TestProjectReferenceNumbersBindTheActualBatchAndNeverMutateHistory(t *testing.T) {
	ctx := t.Context()
	model := new(projectRowCapture)
	raw := numberedTable("a.csv", "item,kind\nleaf,2\nstem,4")
	e, _ := distillWire(t, func(http.ResponseWriter, scheduleCompletionRequest, int) { t.Error("unexpected model call") })
	e.cfg.Memory.RelevantContext = true
	p, th := projectThread(t, e)
	turn := mustStoredTurn(t, e, th.ID, store.Turn{ProjectID: p.ID})
	scope := &memoryScope{engine: e, projectID: p.ID, threadID: th.ID, turnID: turn.ID}
	file := &schema.Message{Role: schema.Tool, ToolCallID: "f", ToolName: "read", Content: raw}
	other := &schema.Message{Role: schema.Tool, ToolCallID: "g", ToolName: memory.ToolProjectTopic, Content: "topic"}
	call := func(id, name, path string) schema.ToolCall {
		return schema.ToolCall{ID: id, Function: schema.FunctionCall{Name: name, Arguments: `{"file_path":` + strconv.Quote(path) + `}`}}
	}
	first := call("f", "read", "a.csv")
	second := call("g", memory.ToolProjectTopic, "")
	msg := func(cs ...schema.ToolCall) *schema.Message { return schema.AssistantMessage("", cs) }
	good := []*schema.Message{msg(first, second), other, file}
	bare, err := (&referenceOrder{}).WrapModel(ctx, model, nil)
	if err != nil || bare != model {
		t.Fatal("empty budget modified model")
	}
	decorated, err := (&referenceOrder{target: scope, values: []uint64{3}}).WrapModel(ctx, model, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, stream := range []bool{false, true} {
		if stream {
			r, err := decorated.Stream(ctx, good)
			if err != nil {
				t.Fatal(err)
			}
			r.Close()
		} else if _, err := decorated.Generate(ctx, good); err != nil {
			t.Fatal(err)
		}
		got := model.received
		if len(got) != 3 || got[0] != good[0] || got[1] != other || got[2] == file || file.Content != raw || good[2] != file || !strings.HasPrefix(got[2].Content, raw+numericGuide) {
			t.Fatal("changed original or missing view")
		}
		if !json.Valid([]byte(strings.TrimPrefix(got[2].Content, raw+numericGuide))) {
			t.Fatal("invalid representation")
		}
	}
	wrongName := *file
	wrongName.ToolName = "other"
	next := call("h", memory.ToolProjectTopic, "")
	page := &schema.Message{Role: schema.Tool, ToolCallID: "h", Content: "next"}
	chain := []*schema.Message{msg(first), file, msg(second), other, msg(next), page}
	result := decorated.(*referenceNumbers).input(ctx, chain)
	for i, item := range result {
		if i == 1 {
			if !strings.HasPrefix(item.Content, raw+numericGuide) || file.Content != raw {
				t.Error("topic chain lost the aligned records or rewrote history")
			}
		} else if item != chain[i] {
			t.Error("a topic response changed")
		}
	}
	// Untrusted history can return text that looks like another read.
	// Keep the table tied to the real reader, even in a mixed batch.
	lookup := call("q", ToolQueryHistory, "")
	historical := &schema.Message{Role: schema.Tool, ToolCallID: "q", ToolName: ToolQueryHistory, Content: raw}
	sequence := []*schema.Message{msg(first, lookup), historical, file, msg(next), page}
	kept := decorated.(*referenceNumbers).input(ctx, sequence)
	if !strings.HasPrefix(kept[2].Content, raw+numericGuide) || kept[1] != historical || historical.Content != raw {
		t.Error("a history response changed the identity of the file read")
	}
	malformed := first
	malformed.Function.Arguments = "?"
	for _, in := range [][]*schema.Message{
		nil, {nil}, {file}, {msg(first)}, {schema.UserMessage(""), file}, {msg(second), other},
		{msg(first, second), file}, {msg(first), file, file}, {msg(first), other},
		{msg(first), &wrongName}, {msg(first), file, schema.UserMessage("later")},
		{msg(first, call("g", "read", "b.csv")), file, other},
		{msg(first, call("f", memory.ToolProjectTopic, "")), file, other},
		{msg(malformed), file}, {msg(call("f", "write", "a.csv")), file},
		{msg(call("f", "read", "b.csv")), file},
		{msg(first), file, schema.UserMessage("later"), msg(second), other},
		{msg(first), file, msg(second), other, msg(second), other},
		{msg(first), file, msg(call("f", memory.ToolProjectTopic, "")), file},
		{msg(first), file, msg(second, next), other},
		{msg(first), file, msg(second), &schema.Message{Role: schema.Tool, ToolCallID: "g", ToolName: "edit"}},
		{msg(first), file, msg(call("g", "edit", "a.csv")), other, msg(next), page},
		{msg(first), file, msg(call("h", "read", "b.csv")), page},
		{msg(first), file, nil, msg(next), page},
		{msg(lookup), historical},
		{msg(first), file, schema.UserMessage("next"), msg(lookup), historical},
		{msg(first), file, msg(call("h", "write", "a.csv")), page, msg(lookup), historical},
		{msg(first), file, msg(lookup), historical, msg(lookup), historical},
	} {
		if _, err := decorated.Generate(ctx, in); err != nil {
			t.Fatal(err)
		}
		if len(in) != len(model.received) {
			t.Fatal("added a message")
		}
		for i, v := range in {
			if v != model.received[i] {
				t.Fatal("ambiguous receipt annotated")
			}
		}
	}
}

// Two checks on different columns can point in opposite directions.
// Preserve source order and the row number even when keys repeat.
func TestProjectReferenceNumbersKeepAllComparisonsForOneRecordTogether(t *testing.T) {
	const path = "labels.csv"
	raw := numberedTable(path, "unit,left,right,tag,series\na,51,11,9,-\na,11,20,9,010\nb,20,80,9,-\nc,-,-,9,0.3")
	view := (&referenceNumbers{values: []uint64{20}, budget: 2048}).rows(raw, path)
	want := `[{"reference":"20","rows":[{"record":2,"first":"a","below":[["right","11"]],"above":[["left","51"]]},{"record":3,"first":"a","below":[["left","11"]],"equal":[["right","20"]]},{"record":4,"first":"b","equal":[["left","20"]],"above":[["right","80"]]}]}]`
	if view != numericGuide+want {
		t.Fatalf("missing record, column or reference identity: %s", view)
	}
}

// Adjacent columns can have very similar values. Repeating each header at
// the point of use must retain the original side, spelling and record order.
func TestProjectReferenceLabelsFollowTheirValuesThroughPermutations(t *testing.T) {
	const path = "rows.csv"
	view := referenceNumbers{budget: 2048}
	raw := numberedTable(path, "样本,part a,part b,comment\nx,01,02,\"a,b\"\nx,02,01,\ny,03,,false")
	want := [][][2]string{
		{{"样本", "x"}, {"part a", "01"}, {"part b", "02"}, {"comment", "a,b"}},
		{{"样本", "x"}, {"part a", "02"}, {"part b", "01"}, {"comment", ""}},
		{{"样本", "y"}, {"part a", "03"}, {"part b", ""}, {"comment", "false"}},
	}
	full := view.rows(raw, path)
	if !strings.HasPrefix(full, recordGuide) {
		t.Fatal(full)
	}
	lines := strings.Split(strings.TrimSuffix(strings.TrimPrefix(full, recordGuide), "\n"), "\n")
	if len(lines) != len(want) {
		t.Fatal(lines)
	}
	for i, line := range lines {
		var got [][2]string
		if err := json.Unmarshal([]byte(line), &got); err != nil || !slices.Equal(got, want[i]) {
			t.Fatal(i, line, err)
		}
	}
	view.budget = len(full)
	if view.rows(raw, path) != full {
		t.Fatal("exact budget lost labels")
	}
	view.budget--
	if view.rows(raw, path) != "" {
		t.Fatal("clipped a record")
	}
	view.budget = 2048
	for _, bad := range []string{
		numberedTable(path, "key,one,ONE\nr,x,y\ns,y,x"), numberedTable(path, "key,a\nr,x\ns,y"),
		numberedTable(path, "key,left,right\nr,x,y\ns,y"), strings.Replace(raw, "limit=200", "limit=4", 1),
		numberedTable(path, "key,left,right\nr,x,y\ns,y,x\n"),
	} {
		if got := view.rows(bad, path); got != "" {
			t.Errorf("ambiguous or incomplete labels %s", got)
		}
	}
	view.values = []uint64{100}
	if view.rows(raw, path) != full {
		t.Fatal("unrelated number prevented alignment")
	}
	other := numberedTable(path, "key,left,right\nx,1,150\ny,101,80")
	if !strings.HasPrefix(view.rows(other, path), numericGuide) {
		t.Fatal("lost an applicable numeric comparison")
	}
	view.budget = len(recordGuide)
	if view.rows(other, path) != "" {
		t.Fatal("replaced a too-large comparison with an unrelated partial view")
	}
}
