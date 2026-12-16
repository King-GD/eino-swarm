package server_test

import (
	"net/http"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestRetryWithoutAFailedTurnIsConflict(t *testing.T) {
	h := newHarness(t)
	id := h.newThread()
	got := h.json(http.MethodPost, "/api/threads/"+id+"/retry", map[string]any{"turn_id": "tn_missing"}, http.StatusConflict)
	if got["code"] != "no_failed_turn" {
		t.Fatalf("missing failure: %+v", got)
	}
	h.json(http.MethodPost, "/api/threads/"+id+"/retry", map[string]any{}, http.StatusBadRequest)
	h.json(http.MethodPost, "/api/threads/"+id+"/retry", map[string]any{"turn_id": "   "}, http.StatusBadRequest)
}

// A client can submit a turn id without going through the Retry button.
// Older implementation events may be the only surviving source marker.
func TestHTTPRetryCannotReissueAnImplementationAsAHumanTurn(t *testing.T) {
	h := newHarness(t)
	id := h.newThread()
	turn := &store.Turn{ThreadID: id, UserText: engine.PlanImplementText()}
	st := h.app.Store
	if err := st.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	if err := st.AppendEvent(&store.Event{ThreadID: id, TurnID: turn.ID, Kind: engine.KindPlanImplemented}); err != nil {
		t.Fatal(err)
	}
	if err := st.FinishTurn(turn.ID, store.TurnError, "", "original failure"); err != nil {
		t.Fatal(err)
	}
	got := h.json(http.MethodPost, "/api/threads/"+id+"/retry", map[string]any{"turn_id": turn.ID}, http.StatusConflict)
	if got["code"] != "no_failed_turn" {
		t.Fatalf("retry response: %+v", got)
	}
	if saved, err := st.GetTurn(turn.ID); err != nil || saved.Status != store.TurnError || saved.Error != "original failure" {
		t.Fatal("reopened failure", err)
	}
}
