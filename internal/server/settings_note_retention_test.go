package server_test

import (
	"net/http"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
)

func TestNoteRetentionSettingsPreserveLegacyEditsAndRejectInvalidThresholds(t *testing.T) {
	h := newHarness(t)
	read := func() map[string]any {
		return h.json(http.MethodGet, "/api/settings", nil, http.StatusOK)["settings"].(map[string]any)["memory"].(map[string]any)
	}
	put := func(memory map[string]any, status int) {
		h.json(http.MethodPut, "/api/settings", map[string]any{"memory": memory}, status)
	}
	assert := func(memory map[string]any, enabled bool, days, uses int) {
		t.Helper()
		if memory["auto_prune_notes"] != enabled || memory["note_prune_inactive_days"] != float64(days) || memory["note_prune_max_uses"] != float64(uses) {
			t.Fatalf("retention settings=%v, want enabled=%v days=%d uses=%d", memory, enabled, days, uses)
		}
	}
	memory := read()
	assert(memory, false, config.DefaultNotePruneDays, 0)
	memory["auto_prune_notes"], memory["note_prune_inactive_days"], memory["note_prune_max_uses"] = true, 30, 4
	put(memory, http.StatusOK)
	assert(read(), true, 30, 4)

	delete(memory, "auto_prune_notes")
	delete(memory, "note_prune_inactive_days")
	delete(memory, "note_prune_max_uses")
	memory["char_limit"] = 3000
	put(memory, http.StatusOK)
	updated := read()
	assert(updated, true, 30, 4)
	if updated["char_limit"] != float64(3000) {
		t.Fatalf("legacy change did not reach memory settings: %v", updated)
	}

	memory["note_prune_inactive_days"] = 0
	put(memory, http.StatusBadRequest)
	delete(memory, "note_prune_inactive_days")
	memory["note_prune_max_uses"] = -1
	put(memory, http.StatusBadRequest)
	memory["note_prune_max_uses"] = 1.5
	put(memory, http.StatusBadRequest)
	assert(read(), true, 30, 4)

	memory["auto_prune_notes"], memory["note_prune_max_uses"] = false, 0
	put(memory, http.StatusOK)
	assert(read(), false, 30, 0)
	reloaded, err := config.Load(h.app.Config.DataDir())
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.Memory.NoteRetention(); got != (config.NoteRetentionPolicy{InactiveDays: 30}) {
		t.Fatalf("reloaded retention=%+v", got)
	}
}
