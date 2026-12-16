package server_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// Even valid restore confirmations cannot turn a preview endpoint into a restore.
func TestPreviewCannotApplyAnApprovedRestore(t *testing.T) {
	for _, kind := range []string{"full", "project"} {
		t.Run(kind, func(t *testing.T) {
			h := newHarness(t)
			id := h.json(http.MethodPost, "/api/projects", map[string]any{"name": "saved"}, http.StatusCreated)["project"].(map[string]any)["id"].(string)
			out := filepath.Join(t.TempDir(), "saved.zwai-backup")
			payload := map[string]any{"kind": kind, "output": out}
			expected := "replace-all"
			if kind == "project" {
				payload["project_id"] = id
				expected = "replace-project"
			}
			h.json(http.MethodPost, "/api/backup", payload, http.StatusOK)
			raw, err := os.ReadFile(out)
			if err != nil {
				t.Fatal(err)
			}
			h.json(http.MethodPatch, "/api/projects/"+id, map[string]any{"name": "ongoing"}, http.StatusOK)
			check := func(name string, generation float64) {
				t.Helper()
				p := h.json(http.MethodGet, "/api/projects/"+id, nil, http.StatusOK)["project"].(map[string]any)
				m := h.json(http.MethodGet, "/api/meta", nil, http.StatusOK)
				if p["name"] != name || m["data_generation"] != generation {
					t.Fatalf("got name %v generation %v", p["name"], m["data_generation"])
				}
			}
			approved := map[string]any{"path": out, "confirm": true, "replace": true, "replace_project": true}
			check("ongoing", 0)
			preview := h.json(http.MethodPost, "/api/backup/preview", approved, http.StatusOK)
			if preview["action"] != expected {
				t.Fatalf("preview %v", preview["action"])
			}
			check("ongoing", 0)
			req, err := http.NewRequest(http.MethodPost, h.srv.URL+"/api/backup/preview?confirm=1&replace=1&replace_project=1", bytes.NewReader(raw))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/octet-stream")
			res, err := h.srv.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			var response map[string]any
			if json.NewDecoder(res.Body).Decode(&response) != nil || res.StatusCode != http.StatusOK || response["action"] != expected {
				t.Fatalf("stream preview %d %v", res.StatusCode, response["action"])
			}
			check("ongoing", 0)
			status, code := http.StatusBadRequest, "confirmation_required"
			if kind == "project" {
				status, code = http.StatusConflict, "backup_conflict"
			}
			blocked := h.json(http.MethodPost, "/api/backup/restore", map[string]any{"path": out, "confirm": true}, status)
			if blocked["code"] != code {
				t.Fatalf("expected %s got %v", code, blocked["code"])
			}
			check("ongoing", 0)
			h.json(http.MethodPost, "/api/backup/restore", approved, http.StatusOK)
			check("saved", 1)
		})
	}
}
