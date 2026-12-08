package server_test

import (
	"net/http"
	"testing"
)

func TestProjectNoteViewsCountOnlyExplicitOpens(t *testing.T) {
	h := newHarness(t)
	id := h.newProject(map[string]any{"name": "Project note activity"})["id"].(string)
	other := h.newProject(map[string]any{"name": "Independent notes"})["id"].(string)
	mem := h.app.Engine.ProjectMemory(id)
	const body = "Use the local ledger to reconcile totals."
	written, _, err := mem.Add(body)
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/projects/" + id + "/memory"
	var noteID string
	for range 2 {
		view := h.json(http.MethodGet, path, nil, http.StatusOK)["memory"].(map[string]any)
		snapshot := view["memory"].(map[string]any)
		note := snapshot["records"].([]any)[0].(map[string]any)
		if note["text"] != body || note["generated"] != true || note["created_at"] == nil ||
			note["updated_at"] == nil || note["views"] != float64(0) || note["activations"] != float64(0) ||
			snapshot["rev"] != written.Rev {
			t.Fatalf("unexpected note metadata: %v", note)
		}
		noteID = note["id"].(string)
	}
	h.json(http.MethodPost, "/api/projects/"+other+"/memory/notes/"+noteID+"/view", nil, http.StatusNotFound)
	h.json(http.MethodPost, "/api/projects/missing/memory/notes/"+noteID+"/view", nil, http.StatusNotFound)
	open := path + "/notes/" + noteID + "/view"
	for count := 1; count <= 2; count++ {
		note := h.json(http.MethodPost, open, nil, http.StatusOK)["note"].(map[string]any)
		if note["id"] != noteID || note["views"] != float64(count) || note["last_viewed_at"] == nil {
			t.Fatalf("open %d returned %v", count, note)
		}
	}
	view := h.json(http.MethodGet, path, nil, http.StatusOK)["memory"].(map[string]any)
	snapshot := view["memory"].(map[string]any)
	if snapshot["rev"] != written.Rev || snapshot["text"] != body {
		t.Fatalf("a view changed the open editor's revision or text: %v", snapshot)
	}
	if _, _, err := mem.Remove(body); err != nil {
		t.Fatal(err)
	}
	h.json(http.MethodPost, open, nil, http.StatusNotFound)
}
