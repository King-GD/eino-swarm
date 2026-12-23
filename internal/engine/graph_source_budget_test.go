package engine

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"gorm.io/gorm"
)

func TestGraphEarlierPassageReachesFirstWriteWithoutAnotherLookup(t *testing.T) {
	e := newTestEngineAt(t, t.TempDir())
	thread, err := e.CreateThread("Receipt history", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := mustStoredTurn(t, e, thread.ID, store.Turn{GraphTools: true})
	var input []*schema.Message
	var first int64
	for i := range graph.MaxOwnToolCalls {
		id := fmt.Sprintf("read-%d", i)
		text := fmt.Sprintf("Observation %d recorded.", i)
		for _, ev := range []store.Event{{Kind: "tool_call", Text: "read({})"}, {Kind: "tool_result", Text: text}} {
			ev.ThreadID, ev.TurnID, ev.AgentID, ev.ToolCallID = thread.ID, turn.ID, "manager", id
			if err := e.store.AppendEvent(&ev); err != nil {
				t.Fatal(err)
			}
			if i == 0 && ev.Kind == "tool_result" {
				first = ev.Seq
			}
		}
		input = append(input, schema.ToolMessage(text, id))
	}
	m := graphSourceModel{handler: e.graphDigestHandler(turn)}
	aliases := &graphPassageAliases{}
	ctx := context.WithValue(t.Context(), graphPassageAliasesKey{}, aliases)
	got := m.inputWithSourceRefs(ctx, input, model.WithTools([]*schema.ToolInfo{{Name: ToolUpdateGraph}}))
	caller := store.GraphCaller{ThreadID: thread.ID, TurnID: turn.ID, CurrentToolCallID: "record", AgentID: "manager", RequireItemCitations: true, ToolEvidenceOnly: true}
	choices, err := e.store.GraphSourcePassages(ctx, caller, first)
	if err != nil || len(choices) != 1 {
		t.Fatal("no eligible passage", err)
	}
	selector := shortGraphPassage(choices[0].ID)
	if !strings.Contains(got[0].Content, selector) || input[0].Content != choices[0].Text {
		t.Fatalf("older source unavailable or original changed: %q", got[0].Content)
	}
	batch := graph.Batch{Todos: []graph.TodoInput{{Title: "Record observation", Citations: []graph.Citation{{Passage: selector}}}}}
	aliases.expand(&batch)
	result, _, err := e.store.ApplyGraph(ctx, caller, batch)
	if err != nil || result.Revision != 1 {
		t.Fatalf("first write: %+v, %v", result, err)
	}
}

func TestGraphFirstWriteWaitsForOutstandingParallelReceipts(t *testing.T) {
	e := newTestEngineAt(t, t.TempDir())
	thread, err := e.CreateThread("Parallel receipt history", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := mustStoredTurn(t, e, thread.ID, store.Turn{GraphTools: true})
	var input []*schema.Message
	for i := range 6 {
		id := fmt.Sprintf("parallel-%d", i)
		input = append(input, schema.ToolMessage("observed", id))
		e.record(store.Event{ThreadID: thread.ID, TurnID: turn.ID, AgentID: "manager", ToolCallID: id, Kind: "tool_call", Text: "inspect({})"})
	}
	queried := make(chan struct{})
	var once sync.Once
	if err := e.store.DB().Callback().Query().After("gorm:query").Register("test:graph-parallel-receipts", func(tx *gorm.DB) {
		if tx.Statement.Table == "events" {
			once.Do(func() { close(queried) })
		}
	}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	m := graphSourceModel{handler: e.graphDigestHandler(turn)}
	out := make(chan []*schema.Message, 1)
	go func() {
		out <- m.inputWithSourceRefs(ctx, input, model.WithTools([]*schema.ToolInfo{{Name: ToolUpdateGraph}}))
	}()
	select {
	case <-queried:
	case <-ctx.Done():
		t.Fatal("no receipt lookup")
	}
	for i, msg := range input {
		if i == len(input)-1 {
			select {
			case <-out:
				t.Fatal("model advanced before the last parallel receipt")
			case <-time.After(125 * time.Millisecond):
			}
		}
		e.record(store.Event{ThreadID: thread.ID, TurnID: turn.ID, AgentID: "manager", ToolCallID: msg.ToolCallID, Kind: "tool_result", Text: msg.Content})
	}
	select {
	case messages := <-out:
		for _, msg := range messages {
			if !strings.Contains(msg.Content, graphSourcePassagesHeader) {
				t.Errorf("missing passage for %s", msg.ToolCallID)
			}
		}
	case <-ctx.Done():
		t.Fatal("model did not advance after parallel receipts")
	}
}
