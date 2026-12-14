package server_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestTraceUsesBothTheTurnAndConversationIdentity(t *testing.T) {
	h := newHarness(t)
	owner, other := h.newThread(), h.newThread()
	turn := &store.Turn{ThreadID: owner, Status: store.TurnDone, GraphTools: true}
	if err := h.app.Store.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	for _, thread := range []string{owner, other} {
		if err := h.app.Store.AppendEvent(&store.Event{ThreadID: thread, TurnID: turn.ID, Kind: "tool_result", Text: "event-" + thread}); err != nil {
			t.Fatal(err)
		}
		if err := h.app.Store.AppendLLMCall(&store.LLMCall{ThreadID: owner, TurnID: turn.ID, Model: "model-" + thread}); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.app.Store.DB().Model(&store.LLMCall{}).Where("model = ?", "model-"+other).Update("thread_id", other).Error; err != nil {
		t.Fatal(err)
	}
	body := h.json(http.MethodGet, "/api/trace/"+turn.ID, nil, http.StatusOK)
	raw, err := json.Marshal(body)
	if err != nil || strings.Contains(string(raw), other) || !strings.Contains(string(raw), "event-"+owner) ||
		!strings.Contains(string(raw), "model-"+owner) || body["graph_unrecorded"] != float64(1) {
		t.Errorf("trace included unrelated events or miscounted the graph: %v", err)
	}
}
