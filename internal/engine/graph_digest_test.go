package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"gorm.io/gorm"
)

func TestProjectGraphTagRefusesToReuseAPreviewOrUnverifiableSnapshot(t *testing.T) {
	dir := t.TempDir()
	engine := newTestEngineAt(t, dir)
	project, _ := projectThread(t, engine)
	if tag, err := engine.ProjectGraphTag(t.Context(), "missing"); tag != "" || err == nil {
		t.Fatal("missing project returned a validator")
	}
	if tag, err := engine.ProjectGraphTag(t.Context(), project.ID); tag == "" || err != nil {
		t.Fatalf("missing committed validator: %v", err)
	}
	engine.showGraphPreview(project.ID, store.GraphView{})
	if tag, err := engine.ProjectGraphTag(t.Context(), project.ID); tag != "" || err != nil {
		t.Fatal("preview must bypass cache")
	}
	engine.clearGraphPreview(project.ID)
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if tag, err := engine.ProjectGraphTag(cancelled, project.ID); tag != "" || err == nil {
		t.Fatal("cancelled read issued a validator")
	}
	if err := os.Mkdir(filepath.Join(dir, "data-generation"), 0700); err != nil {
		t.Fatal(err)
	}
	if tag, err := engine.ProjectGraphTag(t.Context(), project.ID); tag != "" || err == nil {
		t.Fatal("unknown data generation issued a validator")
	}
}

func TestGraphDigestReusesOnlyAnUnchangedTaskAndNeverFreezesReplayProgress(t *testing.T) {
	engine := newTestEngine(t)
	thread, err := engine.CreateThread("Digest", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := mustStoredTurn(t, engine, thread.ID, store.Turn{GraphTools: true})
	handler := engine.graphDigestHandler(turn)
	read := func() string {
		t.Helper()
		text, err := handler.digestText(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return text
	}
	if read() != "" {
		t.Fatal("empty graph should not enter the prompt")
	}
	first := handler.cache.Load()
	if read() != "" || first == nil || first != handler.cache.Load() {
		t.Fatal("identical model requests repeated curation")
	}
	caller := store.GraphCaller{ThreadID: thread.ID, TurnID: turn.ID, AgentID: "manager"}
	if _, _, err := engine.store.ApplyGraph(t.Context(), caller, graph.Batch{Todos: []graph.TodoInput{{Title: "Confirm evidence"}}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(), "Confirm evidence") {
		t.Fatal("new revision reused the old prompt")
	}
	before := handler.cache.Load()
	replay := *turn
	replay.GraphReplay = true
	replayer := engine.graphDigestHandler(&replay)
	initial, err := replayer.digestText(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	replayFixtureReceipt(t, engine, turn, "read({})", "observed")
	if read() == "" || handler.cache.Load() == before {
		t.Fatal("changed file provenance did not invalidate the digest")
	}
	if current, err := replayer.digestText(t.Context()); err != nil || initial == current || replayer.cache.Load() != nil {
		t.Fatalf("replay progress frozen: %v, %s", err, current)
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := handler.digestText(cancelled); err == nil {
		t.Fatal("cancelled read reused stale data")
	}
}

func TestGraphSourceRefsMatchOnlyUnambiguousToolResults(t *testing.T) {
	e := newTestEngine(t)
	thread, err := e.CreateThread("Graph evidence scope", "", "")
	if err != nil {
		t.Fatal(err)
	}
	older := mustStoredTurn(t, e, thread.ID, store.Turn{GraphTools: true})
	turn := mustStoredTurn(t, e, thread.ID, store.Turn{GraphTools: true})
	receipt := func(turnID, id string) int64 {
		t.Helper()
		var seq int64
		for _, kind := range []string{"tool_call", "tool_result"} {
			ev := store.Event{ThreadID: thread.ID, TurnID: turnID, Kind: kind, AgentID: "manager", ToolCallID: id, Text: "exec({})"}
			if err := e.store.AppendEvent(&ev); err != nil {
				t.Fatal(err)
			}
			seq = ev.Seq
		}
		return seq
	}
	receipt(older.ID, "other-turn")
	receipt(turn.ID, "duplicated")
	selected := receipt(turn.ID, "selected")
	h := e.graphDigestHandler(turn)
	instance := &graphSourceModel{handler: h}
	input := []*schema.Message{
		nil, schema.ToolMessage("without a call ID", ""), schema.UserMessage("Check the evidence."),
		schema.ToolMessage("earlier", "other-turn"), schema.ToolMessage("duplicate", "duplicated"),
		schema.ToolMessage("another duplicate", "duplicated"), schema.ToolMessage("selected result", "selected"),
	}
	readOnly := model.WithTools([]*schema.ToolInfo{{Name: ToolReadGraph}})
	if unchanged := instance.inputWithSourceRefs(t.Context(), input, readOnly); &unchanged[0] != &input[0] {
		t.Fatal("a model with only read_graph received evidence headers")
	}
	writeTools := model.WithTools([]*schema.ToolInfo{{Name: ToolUpdateGraph}})
	out := instance.inputWithSourceRefs(t.Context(), input, writeTools)
	last := len(input) - 1
	for i := range input[:last] {
		if out[i] != input[i] {
			t.Errorf("unexpected annotation at input %d", i)
		}
	}
	want := fmt.Sprintf("%s%d\n\nselected result", graphSourceRefHeader, selected)
	if out[last].Content != want || input[last].Content != "selected result" {
		t.Errorf("selected message=%q original=%q want=%q", out[last].Content, input[last].Content, want)
	}
	noMatch := input[:last]
	if unchanged := instance.inputWithSourceRefs(t.Context(), noMatch, writeTools); &unchanged[0] != &noMatch[0] {
		t.Error("input was copied even though no receipt matched")
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if unchanged := instance.inputWithSourceRefs(canceled, input, writeTools); &unchanged[0] != &input[0] {
		t.Error("unavailable receipt lookup changed the input")
	}
}

func TestGraphSourceRefsWaitForTheDurableResult(t *testing.T) {
	e := newTestEngineAt(t, t.TempDir())
	thread, err := e.CreateThread("Graph receipt publication", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := mustStoredTurn(t, e, thread.ID, store.Turn{GraphTools: true})
	event := store.Event{ThreadID: thread.ID, TurnID: turn.ID, AgentID: "manager", ToolCallID: "completed", Kind: "tool_call", Text: "exec({})"}
	if err := e.store.AppendEvent(&event); err != nil {
		t.Fatal(err)
	}
	queried := make(chan struct{})
	var firstRead sync.Once
	if err := e.store.DB().Callback().Query().After("gorm:query").Register("test:graph-source-receipt-read", func(tx *gorm.DB) {
		if tx.Statement.Table == "events" {
			firstRead.Do(func() { close(queried) })
		}
	}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	instance := &graphSourceModel{handler: e.graphDigestHandler(turn)}
	writeTools := model.WithTools([]*schema.ToolInfo{{Name: ToolUpdateGraph}})
	out := make(chan []*schema.Message, 1)
	go func() {
		out <- instance.inputWithSourceRefs(ctx, []*schema.Message{schema.ToolMessage("result", event.ToolCallID)}, writeTools)
	}()
	select {
	case <-queried:
	case <-ctx.Done():
		t.Fatal("model request did not look up the receipt")
	}
	event.Kind, event.Text, event.ID, event.Seq = "tool_result", "result", 0, 0
	e.record(event)
	select {
	case messages := <-out:
		if !strings.HasPrefix(messages[0].Content, graphSourceRefHeader) {
			t.Fatalf("model request omitted the newly durable source ref: %q", messages[0].Content)
		}
	case <-ctx.Done():
		t.Fatal("model did not advance after receipt publication")
	}
}

func TestGraphSourceRefsWaitForTheLatestToolPairBeforeEitherReceiptIsDurable(t *testing.T) {
	e := newTestEngineAt(t, t.TempDir())
	thread, err := e.CreateThread("Delayed tool receipt pair", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := mustStoredTurn(t, e, thread.ID, store.Turn{GraphTools: true})
	queried := make(chan struct{})
	var firstRead sync.Once
	if err := e.store.DB().Callback().Query().After("gorm:query").Register("test:graph-source-delayed-pair", func(tx *gorm.DB) {
		if tx.Statement.Table == "events" {
			firstRead.Do(func() { close(queried) })
		}
	}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	instance := &graphSourceModel{handler: e.graphDigestHandler(turn)}
	writeTools := model.WithTools([]*schema.ToolInfo{{Name: ToolUpdateGraph}})
	out := make(chan []*schema.Message, 1)
	go func() {
		out <- instance.inputWithSourceRefs(ctx, []*schema.Message{
			schema.ToolMessage("result", "delayed"),
		}, writeTools)
	}()
	select {
	case <-queried:
	case <-ctx.Done():
		t.Fatal("model request did not look up the receipts")
	}
	e.record(store.Event{ThreadID: thread.ID, TurnID: turn.ID, AgentID: "manager", ToolCallID: "delayed", Kind: "tool_call", Text: "read({})"})
	e.record(store.Event{ThreadID: thread.ID, TurnID: turn.ID, AgentID: "manager", ToolCallID: "delayed", Kind: "tool_result", Text: "result"})
	select {
	case messages := <-out:
		if !strings.HasPrefix(messages[0].Content, graphSourceRefHeader) {
			t.Fatalf("model request omitted the newly durable pair: %q", messages[0].Content)
		}
	case <-ctx.Done():
		t.Fatal("model did not advance after the late receipt pair")
	}
}

func TestGraphSourceRefPreservesStructuredToolOutput(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{` {"agent_id":"child","generation":1} `, `{"__zwai_graph_source_ref":11,"agent_id":"child","generation":1}`},
		{`{}`, `{"__zwai_graph_source_ref":11}`},
		{`{"__zwai_graph_source_ref":"result field"}`, `{"__zwai_graph_source_ref":"result field"}`},
		{`[1,2]`, `[1,2]`},
		{`"completed"`, `"completed"`},
		{`{non-JSON tool text}`, graphSourceRefHeader + "11\n\n{non-JSON tool text}"},
	} {
		if got := graphSourceContent(tc.input, 11); got != tc.want {
			t.Errorf("input=%q got=%q want=%q", tc.input, got, tc.want)
		}
	}
}

func TestGraphSourcePassagesDoNotRestoreHiddenToolResultBytes(t *testing.T) {
	body := `{"result":"public text","withheld":"private text"}`
	passages := store.GraphCitationPassages(store.GraphCitationSource{
		ThreadID: "thread", TurnID: "turn", Seq: 11, Text: body,
	}, 11)
	clipped := `{"result":"public text"}`
	got := graphSourceContent(clipped, 11, passages...)
	if !strings.Contains(got, passages[0].ID) || strings.Contains(got, passages[1].ID) || strings.Contains(got, "private text") {
		t.Fatalf("unexpected clipped model annotation: %s", got)
	}
	preexisting := `{"__zwai_graph_passages":"tool value","result":"public text"}`
	got = graphSourceContent(preexisting, 11, store.GraphCitationPassage{
		ID: passages[0].ID, Text: passages[0].Text, Start: strings.Index(preexisting, passages[0].Text),
	})
	if strings.Count(got, graphSourcePassagesField) != 1 || !strings.Contains(got, "tool value") || strings.Contains(got, passages[0].ID) {
		t.Fatalf("an existing tool field was overwritten: %s", got)
	}
	plain := "The archive was reviewed."
	passage := store.GraphCitationPassage{ID: "p_plain", Text: plain}
	got = graphSourceContent(plain, 11, passage)
	if !strings.HasPrefix(got, graphSourceRefHeader+"11\n"+graphSourcePassagesHeader) ||
		!strings.Contains(got, passage.ID) || !strings.HasSuffix(got, "\n\n"+plain) {
		t.Fatalf("the plain result or its selector was lost: %s", got)
	}
}

func TestDigestListsIdentifiersAndNeverAttributeValues(t *testing.T) {
	d := store.GraphDigest{
		Revision: 4, Subjects: 3, Retracted: 1, ByKind: map[string]int{"ip": 2, "repo": 1},
		CurrentByKind: map[string]int{"ip": 1, "repo": 1}, OpenTodoTotal: 20,
		Todos:      []store.GraphTodo{{ID: "td_1", Status: "doing", Version: 2, Title: strings.Repeat("long ", 40), About: "sj_9"}},
		Recent:     []store.GraphSubject{{ID: "sj_9", Kind: "repo", Status: "lead", Version: 1, Name: "acme/app", Attrs: map[string]any{"credential": "must-not-appear"}}},
		Unrecorded: 3,
	}
	text := renderGraphDigest(d)
	for _, want := range []string{"revision 4", "ip 2", "repo 1", "1 retracted", "current ip 1, repo 1", "first 1", "td_1 doing v2", "[about sj_9]", "sj_9 repo lead v1: acme/app", "3 tool results"} {
		if !strings.Contains(text, want) {
			t.Errorf("digest lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "must-not-appear") {
		t.Fatal("the digest carried an attribute value")
	}
	if strings.Contains(text, strings.Repeat("long ", 40)) {
		t.Fatal("a long title was not clipped")
	}
}

// The digest rides on every request but is not an input message. If a stored
// transcript kept it, the tail past the input count would start one message
// early and a retried turn would store its last tool result twice.
func TestTranscriptPersistenceIgnoresTheGraphDigest(t *testing.T) {
	digest := schema.SystemMessage(graphDigestPrefix + "revision 3")
	system := schema.SystemMessage("instructions")
	user := schema.UserMessage("do the work")
	got := withoutGraphDigest([]adk.Message{system, digest, user, digest})
	if len(got) != 2 || got[0] != system || got[1] != user {
		t.Fatalf("digest not removed: %+v", got)
	}
	plain := []adk.Message{system, user}
	if out := withoutGraphDigest(plain); &out[0] != &plain[0] {
		t.Fatal("a transcript without a digest was copied")
	}
	if len(withoutGraphDigest(nil)) != 0 {
		t.Fatal("empty transcript changed")
	}
}
