package server_test

import (
	"encoding/json"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

// The HTTP body and both reads in StartTurnInput can agree on planning
// and still be stale by the time the replacement is ready to commit.
func TestEditResendKeepsTheOriginalTimelineOnALateModeChange(t *testing.T) {
	h := newHarness(t, func(c *config.Config) {
		c.Swarm.AutoTitle = false
		c.Memory.AutoReview = false
		c.Memory.AutoDream = false
	})
	th, err := h.app.Engine.CreateThread("Edit on two devices", "", "")
	if err != nil {
		t.Fatal(err)
	}
	id := th.ID
	path := "/api/threads/" + id + "/turns"
	s := h.app.Store
	for _, text := range []string{"Primary input", "Later input"} {
		h.json(http.MethodPost, path, map[string]any{"text": text}, http.StatusAccepted)
		h.waitTurnDone(id)
	}
	if err := h.app.Engine.SetPlanMode(id, true); err != nil {
		t.Fatal(err)
	}
	cut := firstUserSeq(t, s, id)
	before, err := s.ListTurns(id)
	if err != nil || len(before) != 2 {
		t.Fatal("missing original turns", err)
	}
	waiting, err := s.EnqueueFollowupInput(id, "Waiting input", nil, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	var reads atomic.Int32
	var changed atomic.Bool
	if err := s.DB().Callback().Query().After("gorm:query").Register("test:mode_after_replacement_preparation", func(tx *gorm.DB) {
		row, ok := tx.Statement.Dest.(*store.Thread)
		if !ok || row.ID != id || !row.PlanMode || reads.Add(1) != 3 {
			return
		}
		if err := h.app.Engine.SetPlanMode(id, false); err != nil {
			_ = tx.AddError(err)
			return
		}
		changed.Store(true)
	}); err != nil {
		t.Fatal(err)
	}
	resp := h.do(http.MethodPost, path, map[string]any{"text": "Replacement from the old view", "from_event_seq": cut, "planning_only": true})
	defer resp.Body.Close()
	var result struct{ Code string }
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	after, err := s.ListTurns(id)
	if err != nil {
		t.Fatal(err)
	}
	pending, err := s.ListFollowups(id)
	if err != nil {
		t.Fatal(err)
	}
	events, err := s.ListEvents(id, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	markers := 0
	for _, event := range events {
		if event.Kind == engine.KindRewound {
			markers++
		}
	}
	if !changed.Load() || resp.StatusCode != http.StatusConflict || result.Code != "plan_changed" || markers != 0 || len(after) != 2 || after[0].ID != before[0].ID || after[1].ID != before[1].ID || len(pending) != 1 || pending[0].ID != waiting.ID {
		t.Fatalf("changed=%t reads=%d status=%d code=%q turns=%d queue=%d rewinds=%d", changed.Load(), reads.Load(), resp.StatusCode, result.Code, len(after), len(pending), markers)
	}
	if got, err := s.GetEvent(id, cut); err != nil || got.Text != "Primary input" {
		t.Fatal("original input lost", err)
	}
}
