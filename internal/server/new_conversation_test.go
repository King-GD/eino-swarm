package server_test

import (
	"net/http"
	"testing"
)

// The first Send needs the complete selection in the create response. A
// subsequent PATCH can fail and leave a conversation using another model.
func TestFirstSendCreatesConversationWithItsDraftModel(t *testing.T) {
	h := newHarness(t)
	h.json(http.MethodPost, "/api/threads", map[string]any{"model": false}, http.StatusBadRequest)
	for field, value := range map[string]string{"reasoning_effort": "unknown-level", "provider_id": "missing-provider"} {
		h.json(http.MethodPost, "/api/threads", map[string]string{field: value, "model": "alternate"}, http.StatusBadRequest)
	}
	if got := h.json(http.MethodGet, "/api/threads", nil, http.StatusOK)["threads"].([]any); len(got) != 0 {
		t.Fatalf("invalid draft created conversations: %v", got)
	}
	got := h.json(http.MethodPost, "/api/threads", map[string]string{
		"model": "alternate", "reasoning_effort": "high",
	}, http.StatusCreated)["thread"].(map[string]any)
	reloaded := h.json(http.MethodGet, "/api/threads/"+got["id"].(string), nil, http.StatusOK)["thread"].(map[string]any)
	for _, row := range []map[string]any{got, reloaded} {
		if row["model"] != "alternate" || row["reasoning_effort"] != "high" || row["title_auto"] != true {
			t.Fatalf("first send lost its model or title policy: %v", row)
		}
	}
}
