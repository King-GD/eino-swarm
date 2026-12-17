package engine

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// An already committed call can be retried after its manager was replaced.
// The same short selector must not authorize a new write after that change.
func TestGraphPassageReceiptReplaysWithoutTheShortIDTable(t *testing.T) {
	type attempt struct {
		call, selector, title, want string
		offers                      *graphPassageAliases
	}
	var attempts []attempt
	e, requests := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, req scheduleCompletionRequest) {
		index := (step - 1) / 2
		if index >= len(attempts) {
			t.Errorf("unexpected model request %d", step)
			writeContextFlowReply(w, req.Stream, map[string]any{"content": "Stop."}, "stop")
			return
		}
		a := attempts[index]
		if step%2 != 0 {
			args := fmt.Sprintf(`{"links":[],"todos":[{"title":%q,"citations":[{"passage":%q}]}]}`, a.title, a.selector)
			panelAdmissionCall(w, req, a.call, ToolUpdateGraph, args)
			return
		}
		if raw := scriptedToolReceipt(req, a.call); !strings.Contains(raw, a.want) {
			t.Errorf("attempt %d: want %q in %s", index, a.want, raw)
		}
		writeContextFlowReply(w, req.Stream, map[string]any{"content": "Checked."}, "stop")
	})
	thread, err := e.CreateThread("Review copies", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := &store.Turn{ThreadID: thread.ID, GraphTools: true, Status: store.TurnRunning}
	if err := e.store.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	appendEvent := func(kind, text string) store.Event {
		t.Helper()
		ev := store.Event{ThreadID: thread.ID, TurnID: turn.ID, AgentID: swarm.DefaultManagerID, Kind: kind, ToolCallID: "source", Text: text}
		if err := e.store.AppendEvent(&ev); err != nil {
			t.Fatal(err)
		}
		return ev
	}
	appendEvent("tool_call", "inspect({})")
	source := appendEvent("tool_result", "Check the first and second copies.")
	caller := store.GraphCaller{ThreadID: thread.ID, TurnID: turn.ID, AgentID: swarm.DefaultManagerID, CurrentToolCallID: "record"}
	parts, err := e.store.GraphSourcePassages(t.Context(), caller, source.Seq)
	if err != nil || len(parts) != 1 {
		t.Fatal("expected one original passage", err)
	}
	full := parts[0].ID
	table := &graphPassageAliases{}
	table.offer(parts)
	short := parts[0].ID
	attempts = []attempt{
		{"record", short, "First copy", `"revision":1`, table},
		{"record", short, "First copy", `"replayed":true`, nil},
		{"record", full, "First copy", "different body", nil},
		{"new", short, "Second copy", "passage was not offered", nil},
		{"legacy", full, "Second copy", `"revision":2`, nil},
		{"stale", short, "Old evidence", "passage was not offered", table},
	}
	for i, a := range attempts {
		if a.call == "stale" {
			if err := e.store.DB().Model(&store.Event{}).Where("thread_id=? AND seq=?", thread.ID, source.Seq).UpdateColumn("text", "The selected evidence changed.").Error; err != nil {
				t.Fatal(err)
			}
		}
		func() {
			reg := swarm.NewRegistry()
			defer reg.Close()
			rt := e.runtimeFor(thread.ID)
			ctx, release := ownManagerTestFixture(t.Context(), rt, turn.ID, reg)
			defer release()
			rt.mu.Lock()
			owned := rt.running && rt.reg == reg && rt.turnID == turn.ID
			rt.mu.Unlock()
			if !owned {
				t.Fatal("manager fixture does not own this turn")
			}
			ctx = withHistoryReadOwner(ctx, thread.ID, turn.ID)
			if a.offers != nil {
				ctx = context.WithValue(ctx, graphPassageAliasesKey{}, a.offers)
			}
			provider := e.cfg.Models.Providers[0]
			builder, err := e.pool.ModelBuilder(ctx, provider.ID, provider.Model, "", nil)
			if err != nil {
				t.Fatal(err)
			}
			_, err = reg.RunWith(ctx, swarm.RunConfig{Task: "Verify the copies.", Model: builder(swarm.DefaultManagerID, swarm.DefaultManagerID), ManagerTools: e.graphTools(turn, false), MaxIterations: 3}, nil)
			if err != nil || len(requests.snapshot()) != 2*(i+1) {
				t.Fatalf("attempt %d: unexpected request count or error %v", i, err)
			}
		}()
	}
	view, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{All: true})
	if err != nil || view.Revision != 2 || len(view.Todos) != 2 || view.Todos[0].Title != "First copy" || view.Todos[1].Title != "Second copy" {
		t.Fatalf("receipt replays or refusals changed the graph: %+v, %v", view, err)
	}
}
