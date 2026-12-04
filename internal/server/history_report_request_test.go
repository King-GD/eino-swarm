package server_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestHTTPHistoryReportChoiceReachesDurableTurnState(t *testing.T) {
	h := newHarness(t)
	project := h.json(http.MethodPost, "/api/projects", map[string]any{"name": "Original history", "memory_enabled": false}, http.StatusCreated)["project"].(map[string]any)["id"].(string)
	thread := h.json(http.MethodPost, "/api/threads", map[string]any{"title": "Explicit source report", "project_id": project}, http.StatusCreated)["thread"].(map[string]any)["id"].(string)
	turn := h.json(http.MethodPost, "/api/threads/"+thread+"/turns", map[string]any{"text": "Review the original project records", "history_report": true}, http.StatusAccepted)["turn"].(map[string]any)["id"].(string)
	// An injection must preserve the meaning of the existing turn.
	h.json(http.MethodPost, "/api/threads/"+thread+"/steer", map[string]any{"text": "Another request", "history_report": true}, http.StatusBadRequest)
	h.waitTurnDone(thread)
	events, err := h.app.Store.ListTurnEvents(turn)
	if err != nil {
		t.Fatal(err)
	}
	var marker, user int64
	for _, event := range events {
		switch event.Kind {
		case engine.KindHistoryReportRequested:
			if marker != 0 || event.ThreadID != thread || event.TurnID != turn {
				t.Fatalf("report request has a duplicate or foreign marker: %+v", event)
			}
			marker = event.Seq
		case engine.KindUser:
			user = event.Seq
		}
	}
	if marker == 0 || user <= marker {
		t.Fatalf("report mode must be durable before its user input is published: marker=%d user=%d", marker, user)
	}
}

func TestHistoryModeStorageFailureStopsBeforeModelInput(t *testing.T) {
	for _, tc := range []struct{ name, refusal string }{
		{"rejected", "RAISE(ABORT, 'history mode write refused')"},
		{"zero rows", "RAISE(IGNORE)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			thread := h.json(http.MethodPost, "/api/threads", map[string]any{"title": "Request storage refusal"}, http.StatusCreated)["thread"].(map[string]any)["id"].(string)
			if err := h.app.Store.DB().Exec(fmt.Sprintf(`CREATE TRIGGER refuse_report_mode BEFORE INSERT ON events
				WHEN NEW.kind = '%s' BEGIN SELECT %s; END`, engine.KindHistoryReportRequested, tc.refusal)).Error; err != nil {
				t.Fatal(err)
			}
			h.json(http.MethodPost, "/api/threads/"+thread+"/turns",
				map[string]any{"text": "Review original records", "history_report": true}, http.StatusBadRequest)
			var calls int64
			if err := h.app.Store.DB().Model(&store.LLMCall{}).Where("thread_id = ?", thread).Count(&calls).Error; err != nil || calls != 0 {
				t.Fatalf("model ran without durable report mode: calls=%d err=%v", calls, err)
			}
			if turns, err := h.app.Store.ListTurns(thread); err != nil || len(turns) != 0 {
				t.Fatalf("failed request left a turn: %+v, %v", turns, err)
			}
			if messages, err := h.app.Store.ListMessages(thread); err != nil || len(messages) != 0 {
				t.Fatalf("failed request entered model history: %+v, %v", messages, err)
			}
		})
	}
}
