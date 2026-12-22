package server_test

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

// Hold a real automatic anchor transaction, including its SQLite connection,
// across the two HTTP requests made by the first Send in another conversation.
func TestFirstSendWhileGraphProjectionReadsHistory(t *testing.T) {
	h := newHarness(t, func(c *config.Config) { c.Swarm.Graph = false })
	st := h.app.Store
	source := &store.Turn{ThreadID: h.newThread(), GraphTools: true, GraphLocalPending: true}
	if err := st.CreateTurn(source); err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct{ kind, text string }{
		{"tool_call", "write({})"}, {"tool_result", "Updated file /workspace/report.txt (1 bytes)"}, {"done", "Recorded"},
	} {
		ev := store.Event{ThreadID: source.ThreadID, TurnID: source.ID, AgentID: "manager", Kind: item.kind, ToolCallID: "record", Text: item.text}
		if err := st.AppendEvent(&ev); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.FinishTurn(source.ID, store.TurnDone, "Recorded", ""); err != nil {
		t.Fatal(err)
	}
	holding := make(chan context.Context, 1)
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	var first sync.Once
	if err := st.DB().Callback().Row().Before("gorm:row").Register("test:hold-graph-anchor", func(tx *gorm.DB) {
		if strings.Contains(tx.Statement.SQL.String(), "WITH anchors AS") {
			first.Do(func() {
				ctx := tx.Statement.Context
				holding <- ctx
				select {
				case <-release:
				case <-ctx.Done():
				}
			})
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := h.app.Engine.UpdateConfig(func(c *config.Config) error { c.Swarm.Graph = true; return nil }); err != nil {
		t.Fatal(err)
	}
	var snapshot context.Context
	select {
	case snapshot = <-holding:
	case <-time.After(5 * time.Second):
		t.Fatal("automatic anchor not reached")
	}
	id := h.newThread()
	reply := h.json(http.MethodPost, "/api/threads/"+id+"/deliver", map[string]any{"mode": "queue", "text": "first message"}, http.StatusAccepted)
	if snapshot.Err() != nil {
		t.Fatal("send did not complete while the graph read was held")
	}
	unblock()
	turn := h.waitTurnDone(id)
	if turn.Status != store.TurnDone || turn.ID != reply["turn"].(map[string]any)["id"] {
		t.Fatal("acknowledged turn did not finish")
	}
}
