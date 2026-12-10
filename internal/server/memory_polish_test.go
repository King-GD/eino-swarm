package server_test

import (
	"net/http"
	"reflect"
	"testing"
)

func TestMemoryPolishPreviewChecksRevisionAndLeavesSavedNotesIntact(t *testing.T) {
	h := newHarness(t)
	id := h.newProject(map[string]any{"name": "Polish existing notes"})["id"].(string)
	path := "/api/projects/" + id + "/memory"
	current := h.json(http.MethodGet, path, nil, http.StatusOK)["memory"].(map[string]any)["memory"].(map[string]any)
	rev := current["rev"]
	empty := h.json(http.MethodPost, path+"/polish", map[string]any{"rev": rev}, http.StatusOK)
	if empty["rev"] != rev || len(empty["entries"].([]any)) != 0 {
		t.Fatalf("empty preview = %v", empty)
	}
	h.json(http.MethodPost, path+"/polish", map[string]any{}, http.StatusBadRequest)
	saved := h.json(http.MethodPut, path, map[string]any{"rev": rev, "text": "Only publish approved notes."}, http.StatusOK)["memory"]
	conflict := h.json(http.MethodPost, path+"/polish", map[string]any{"rev": rev}, http.StatusConflict)
	if conflict["code"] != "conflict" || !reflect.DeepEqual(conflict["memory"], saved) {
		t.Fatalf("conflict hid the newer notes: %v", conflict)
	}
	savedRev := saved.(map[string]any)["rev"]
	failed := h.json(http.MethodPost, path+"/polish", map[string]any{"rev": savedRev}, http.StatusUnprocessableEntity)
	if failed["code"] != "note_polish_invalid" {
		t.Fatalf("invalid offline model response was not identified: %v", failed)
	}
	thread, err := h.app.Engine.CreateThread("Source conversation", "", id)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.app.Store.UpdateThread(thread.ID, map[string]any{"provider_id": "removed-polish-provider", "model": "removed-model"}); err != nil {
		t.Fatal(err)
	}
	unavailable := h.json(http.MethodPost, path+"/polish", map[string]any{"rev": savedRev}, http.StatusBadGateway)
	if unavailable["code"] != "note_polish_failed" {
		t.Fatalf("unavailable review model returned %v", unavailable)
	}
	got := h.json(http.MethodGet, path, nil, http.StatusOK)["memory"].(map[string]any)["memory"]
	if !reflect.DeepEqual(got, saved) {
		t.Fatalf("a preview altered the live snapshot: %v", got)
	}
	h.json(http.MethodPut, path, map[string]any{"rev": savedRev, "text": "", "ordered_rewrite": true}, http.StatusBadRequest)
	h.json(http.MethodPut, path, map[string]any{"rev": savedRev, "text": "Publish notes only after approval.", "ordered_rewrite": true}, http.StatusOK)
	h.json(http.MethodPatch, "/api/projects/"+id, map[string]any{"memory_enabled": false}, http.StatusOK)
	disabled := h.json(http.MethodPost, path+"/polish", map[string]any{"rev": savedRev}, http.StatusConflict)
	if disabled["code"] != "note_polish_disabled" {
		t.Fatalf("disabled memory generated a model preview: %v", disabled)
	}
	h.json(http.MethodPost, "/api/projects/pj_absent/memory/polish", map[string]any{"rev": rev}, http.StatusNotFound)
}
