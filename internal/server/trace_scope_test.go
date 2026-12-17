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

func TestScheduledToolProseTextIsAvailableOnlyInTrace(t *testing.T) {
	h := newHarness(t)
	thread := h.newThread()
	turn := &store.Turn{ThreadID: thread, Status: store.TurnError, ScheduleContinue: true}
	if err := h.app.Store.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	raw := "Checking.\n<function=inspect>\n<parameter=items>" + strings.Repeat("value\n", 4000) + "</parameter>\n</function>"
	ev := store.Event{ThreadID: thread, TurnID: turn.ID, AgentID: "manager", Kind: "scheduled_tool_prose_rejected", MessageID: "rejected-output", Text: raw}
	if err := h.app.Store.AppendEvent(&ev); err != nil {
		t.Fatal(err)
	}
	trace := "/api/trace/" + turn.ID
	base := "/api/threads/" + thread
	for _, path := range []string{trace, base + "/log", base + "/log?view=messages", base + "/agents/manager/log"} {
		page := historyResponse(t, h, path)
		if len(page.Events) != 1 {
			t.Fatalf("%s returned %d events", path, len(page.Events))
		}
		got := page.Events[0]
		want := ""
		if path == trace {
			want = raw
		}
		if got.TurnID != turn.ID || got.Kind != ev.Kind || got.MessageID != ev.MessageID || got.Seq != ev.Seq || got.Text != want {
			t.Errorf("%s changed the diagnostic identity or body (bytes=%d, want %d)", path, len(got.Text), len(want))
		}
	}
}
