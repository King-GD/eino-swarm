package engine

import (
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// Keep the original tool and host turn guard alive across the actual move.
// A subsequent tool built for the new project can read only that project.
func TestHistoryReaderRetainedAcrossProjectMoveCannotUseTheOldGlobalScope(t *testing.T) {
	e := newTestEngine(t)
	project, err := e.CreateProject("Destination", "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	th, err := e.CreateThread("Reader", "", "")
	if err != nil {
		t.Fatal(err)
	}
	other, err := e.CreateThread("Other", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := mustStoredTurn(t, e, th.ID, store.Turn{})
	ctx := withHistoryReadOwner(t.Context(), th.ID, turn.ID)
	mounted := func(th *store.Thread) *historyQueryTool {
		set, err := e.conversationTools(ctx, th)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range set.Tools {
			if q, ok := item.(*historyQueryTool); ok {
				return q
			}
		}
		t.Fatal("missing history tool")
		return nil
	}
	old := mounted(th)
	const args = `{"sql":"SELECT id FROM threads"}`
	if out, err := old.InvokableRun(ctx, args); err != nil || !strings.Contains(out, other.ID) {
		t.Fatalf("no initial global read: %s %v", out, err)
	}
	if err := e.MoveThread(th.ID, project.ID); err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{`{}`, args} {
		reply := historyToolReply(t, old, ctx, input)
		if reply["ok"] != false || reply["rows"] != nil || reply["schema"] != nil {
			t.Fatalf("old reader still admitted: %+v", reply)
		}
	}
	current, err := e.store.GetThread(th.ID)
	if err != nil {
		t.Fatal(err)
	}
	fresh := mounted(current)
	if out, err := fresh.InvokableRun(ctx, args); err != nil || strings.Contains(out, other.ID) || !strings.Contains(out, `"ok":true`) || !strings.Contains(out, th.ID) {
		t.Fatalf("wrong new read: %s %v", out, err)
	}
	if err := e.MoveThread(th.ID, ""); err != nil {
		t.Fatal(err)
	}
	if reply := historyToolReply(t, fresh, ctx, args); reply["ok"] != false {
		t.Fatal("detached project binding still admitted")
	}
}
