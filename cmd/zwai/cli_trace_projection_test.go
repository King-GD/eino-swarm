package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

func TestTraceOnlyPrintsPublicRowsOfTheNamedTurn(t *testing.T) {
	dir, turnID := storeTraceMemoryEvent(t, "ordinary diagnostic", "")
	st, err := store.Open(filepath.Join(dir, "zwai.db"))
	if err != nil {
		t.Fatal(err)
	}
	turn, err := st.GetTurn(turnID)
	if err != nil {
		t.Fatal(err)
	}
	other := &store.Thread{Title: "Unrelated"}
	if err := st.CreateThread(other); err != nil {
		t.Fatal(err)
	}
	rejected := "<function=inspect>\n<parameter=items>" + strings.Repeat("item ", 350) + "</parameter>\n</function>"
	for _, row := range []store.Event{
		{ThreadID: turn.ThreadID, Kind: "scheduled_tool_prose_rejected", MessageID: "output-id", Text: rejected},
		{ThreadID: turn.ThreadID, Kind: "tool_call", WorkRecordPayload: true, Text: `update_graph({"kind":"repo","attrs":{"credential":"private-marker","path":"safe-path"}})`},
		{ThreadID: turn.ThreadID, Kind: "engine_restart_checkpoint", Text: `{"kind":"repo","attrs":{"credential":"checkpoint-marker","path":"safe-checkpoint"}}`},
		{ThreadID: other.ID, Kind: "tool_result", Text: "cross-thread-event"},
	} {
		row.TurnID = turnID
		if err := st.AppendEvent(&row); err != nil {
			t.Fatal(err)
		}
	}
	for _, row := range []store.LLMCall{
		{ThreadID: turn.ThreadID, AgentID: "worker", WorkerGeneration: 3, Model: "known", FinishReason: "stop", ResponseStatus: "completed", ToolCallSignal: "none", RequestID: "0123456789abcdef0123456789abcdef"},
		{ThreadID: turn.ThreadID, AgentID: "worker", Model: "legacy"},
	} {
		row.TurnID = turnID
		if err := st.AppendLLMCall(&row); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{turnID}, {turn.ThreadID, "--full"}} {
		out := captureStdout(t, func() {
			if err := runTrace(append(args, "--data-dir", dir)); err != nil {
				t.Fatal(err)
			}
		})
		for _, forbidden := range []string{"private-marker", "checkpoint-marker", "cross-thread-event"} {
			if strings.Contains(out, forbidden) {
				t.Errorf("diagnostic path %s exposed %s", args[0], forbidden)
			}
		}
		for _, want := range []string{"ordinary diagnostic", "safe-path", "safe-checkpoint", "known", "legacy", "model calls (2)"} {
			if !strings.Contains(out, want) {
				t.Errorf("missing diagnostic %q", want)
			}
		}
		for _, field := range []string{"finish_reason=stop", "response_status=completed", "tool_call_signal=none", "request_id=0123456789abcdef0123456789abcdef"} {
			if strings.Count(out, field) != 1 {
				t.Errorf("missing or invented terminal field %q in %s", field, out)
			}
		}
		if strings.Count(out, "generation=") != 1 || !strings.Contains(out, "generation=3") {
			t.Error("trace lost the recorded worker generation or invented a legacy one")
		}
		if !strings.Contains(out, "scheduled_tool_prose_rejected") || strings.Contains(out, rejected) != (len(args) == 2) {
			t.Errorf("unexpected rejected output preview or full Trace for %v", args)
		}
	}
}

func TestTraceDoesNotMixEarlierEventsWithLaterCalls(t *testing.T) {
	dir, id := storeTraceMemoryEvent(t, "original", "")
	filename := filepath.Join(dir, "zwai.db")
	reader, err := store.Open(filename)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	writer, err := store.Open(filename)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	turn, err := reader.GetTurn(id)
	if err != nil {
		t.Fatal(err)
	}
	written := false
	err = reader.DB().Callback().Query().After("gorm:query").Register("trace:cross_read", func(query *gorm.DB) {
		if written || query.Statement.Table != "events" {
			return
		}
		written = true
		if err := writer.DB().Transaction(func(tx *gorm.DB) error {
			if err := tx.Model(&store.Event{}).Where("turn_id = ?", id).Update("text", "replacement").Error; err != nil {
				return err
			}
			return tx.Create(&store.LLMCall{ThreadID: turn.ThreadID, TurnID: id, Model: "later-model"}).Error
		}); err != nil {
			t.Fatal(err)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	for _, expectLater := range []bool{false, true} {
		output.Reset()
		if err := printTurn(&output, reader, *turn, true); err != nil {
			t.Fatal(err)
		}
		if !written || strings.Contains(output.String(), "later-model") != expectLater || strings.Contains(output.String(), "replacement") != expectLater {
			t.Errorf("trace mixed database versions, expected later=%v, write observed=%v", expectLater, written)
		}
	}
	output.Reset()
	renamed := *turn
	renamed.ThreadID = "wrong-owner"
	if err := printTurn(&output, reader, renamed, true); err != store.ErrNotFound || output.Len() != 0 {
		t.Errorf("a changed conversation produced %d bytes, %v", output.Len(), err)
	}
	if err := reader.DB().Migrator().DropTable(&store.LLMCall{}); err != nil {
		t.Fatal(err)
	}
	output.Reset()
	if err := printTurn(&output, reader, *turn, true); err == nil || output.Len() != 0 {
		t.Errorf("failed lookup emitted %d bytes with error %v", output.Len(), err)
	}
}
