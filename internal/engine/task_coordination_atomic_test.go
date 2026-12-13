package engine

import (
	"fmt"
	"testing"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

// Paired tools use a real sender turn. A turn removed before publication
// cannot leave a receipt or a system notice in a different conversation.
func taskSender(t *testing.T, e *Engine, id string) {
	t.Helper()
	if err := e.Store().CreateTurn(&store.Turn{ID: "sender-turn", ThreadID: id}); err != nil {
		t.Fatal(err)
	}
}

func TestTaskMessageRefusesRetiredOrChangedProvenanceBeforeNotice(t *testing.T) {
	for _, tc := range []struct{ name, change string }{
		{"archived sender", "UPDATE threads SET archived=1 WHERE id=NEW.source_thread_id"},
		{"archived recipient", "UPDATE threads SET archived=1 WHERE id=NEW.thread_id"},
		{"removed sender turn", "DELETE FROM turns WHERE id=NEW.source_turn_id"},
		{"wrong origin", "UPDATE events SET source_turn_id='other' WHERE id=NEW.id"},
		{"rewritten text", "UPDATE events SET text='changed' WHERE id=NEW.id"},
		{"wrong kind", "UPDATE events SET kind='user_message' WHERE id=NEW.id"},
		{"missing insert", "DELETE FROM events WHERE id=NEW.id"},
		{"discarded source", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newTestEngine(t)
			a, _ := e.CreateThread("sender", "", "")
			b, _ := e.CreateThread("recipient", "", "")
			taskSender(t, e, a.ID)
			if tc.change != "" {
				if err := e.Store().DB().Exec("CREATE TRIGGER change_peer AFTER INSERT ON events WHEN NEW.kind='task_message' BEGIN " + tc.change + "; END").Error; err != nil {
					t.Fatal(err)
				}
			} else {
				e.recordMu.Lock()
				e.droppedTurns["sender-turn"] = struct{}{}
				e.recordMu.Unlock()
			}
			rt := e.runtimeFor(b.ID)
			reg := swarm.NewRegistry()
			defer reg.Close()
			rt.occupy(reg, func() {}, "receiver", make(chan struct{}))
			defer rt.release(func() {}, rt.idle, "receiver")
			sub := e.Subscribe(b.ID)
			defer sub.Close()
			result := taskTool(t, e, a.ID, "send_task_message", fmt.Sprintf(`{"thread_id":%q,"text":"data"}`, b.ID))
			rows, err := e.Store().ListEvents(b.ID, 0, 0)
			notices := reg.TakePendingSteerMessages()
			if result["ok"] != false || err != nil || len(rows) != 0 || len(notices) != 0 {
				t.Errorf("invalid send ok=%v rows=%d notices=%d err=%v", result["ok"], len(rows), len(notices), err)
			}
			select {
			case <-sub.C:
				t.Error("published a refused peer event")
			default:
			}
		})
	}
}

func TestTaskMessageCursorRequiresDurableProgress(t *testing.T) {
	for _, fault := range []struct{ when, change string }{
		{"BEFORE", "SELECT RAISE(IGNORE)"},
		{"AFTER", "UPDATE threads SET task_message_through_seq=99 WHERE id=NEW.id"},
	} {
		e := newTestEngine(t)
		th, _ := e.CreateThread("reader", "", "")
		if err := e.Store().AppendEvent(&store.Event{ThreadID: th.ID, Kind: KindTaskMessage, Text: "first"}); err != nil {
			t.Fatal(err)
		}
		if err := e.Store().DB().Exec("CREATE TRIGGER alter_cursor " + fault.when + " UPDATE OF task_message_through_seq ON threads WHEN NEW.task_message_through_seq=1 BEGIN " + fault.change + "; END").Error; err != nil {
			t.Fatal(err)
		}
		got := taskTool(t, e, th.ID, "read_task_messages", "{}")
		row, err := e.Store().GetThread(th.ID)
		if err != nil || row.TaskMessageThroughSeq != 0 || got["ok"] != false || got["messages"] != nil {
			t.Errorf("%s unconfirmed cursor: page=%v row=%v err=%v", fault.when, got["ok"], row, err)
		}
		if err := e.Store().DB().Exec("DROP TRIGGER alter_cursor").Error; err != nil {
			t.Fatal(err)
		}
		page := taskTool(t, e, th.ID, "read_task_messages", "{}")
		if page["next_seq"] != float64(1) || len(page["messages"].([]any)) != 1 {
			t.Errorf("retry lost original message: %v", page)
		}
	}
}

// Use a second SQLite connection so the cut really commits between selection
// and cursor update. A failed upgrade of the old snapshot must fail the page.
func TestTaskMessagePageCannotUndoAConcurrentRewind(t *testing.T) {
	e := newTestEngine(t)
	th, _ := e.CreateThread("reader", "", "")
	turn := &store.Turn{ThreadID: th.ID}
	if err := e.Store().CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"user_message", KindTaskMessage} {
		if err := e.Store().AppendEvent(&store.Event{ThreadID: th.ID, TurnID: turn.ID, Kind: kind, Text: "old"}); err != nil {
			t.Fatal(err)
		}
	}
	writer, err := store.Open(e.Config().DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	cut := false
	if err := e.Store().DB().Callback().Query().After("gorm:query").Register("task:cut", func(tx *gorm.DB) {
		if cut || tx.Statement.Table != "events" {
			return
		}
		cut = true
		if _, _, err := writer.TruncateFromEventSeq(th.ID, 1); err != nil {
			t.Fatal(err)
		}
	}); err != nil {
		t.Fatal(err)
	}
	result := taskTool(t, e, th.ID, "read_task_messages", "{}")
	row, err := writer.GetThread(th.ID)
	if err != nil || !cut || row.TaskMessageThroughSeq != 0 || result["ok"] != false || result["messages"] != nil {
		t.Errorf("stale page after cut: ok=%v row=%v cut=%v err=%v", result["ok"], row, cut, err)
	}
	fresh := &store.Event{ThreadID: th.ID, Kind: KindTaskMessage, Text: "fresh"}
	if err := writer.AppendEvent(fresh); err != nil {
		t.Fatal(err)
	}
	page := taskTool(t, e, th.ID, "read_task_messages", "{}")
	if page["next_seq"] != float64(fresh.Seq) || len(page["messages"].([]any)) != 1 {
		t.Fatal("missing new peer message after cut")
	}
}
