//go:build unix

package server_test

import (
	"net/http"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestBackupReportsSkippedPipesForSaveDownloadAndPreview(t *testing.T) {
	h := newHarness(t)
	meta := h.json(http.MethodGet, "/api/meta", nil, http.StatusOK)
	dir := filepath.Join(meta["data_dir"].(string), "workspaces", "th_files")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, "events"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "archive.zwai-backup")
	saved := h.json(http.MethodPost, "/api/backup", map[string]any{"kind": "full", "output": out}, http.StatusOK)
	preview := h.json(http.MethodPost, "/api/backup/preview", map[string]any{"path": out}, http.StatusOK)
	for _, m := range []map[string]any{saved, preview["manifest"].(map[string]any)} {
		if m["skipped_special_files"] != float64(1) || m["skipped_symlinks"] != nil {
			t.Fatalf("incorrect backup counts: %v", m)
		}
	}
	resp := h.do(http.MethodPost, "/api/backup", map[string]any{"kind": "full"})
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("X-Zwai-Skipped-Special-Files") != "1" || resp.Header.Get("X-Zwai-Skipped-Symlinks") != "" {
		t.Fatalf("download: %d %v", resp.StatusCode, resp.Header)
	}
}

func TestBackupPermissionChoiceIsLimitedToWorkspaceFiles(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read mode 000")
	}
	h := newHarness(t)
	meta := h.json(http.MethodGet, "/api/meta", nil, http.StatusOK)
	dir := meta["data_dir"].(string)
	rel := "workspaces/th_files/restricted"
	name := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte("held"), 0); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "archive.zwai-backup")
	req := map[string]any{"kind": "full", "output": out}
	h.json(http.MethodPost, "/api/backup", req, http.StatusBadRequest)
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("unexpected file: %v", err)
	}
	req["skip_unreadable"] = true
	m := h.json(http.MethodPost, "/api/backup?summary=1", req, http.StatusOK)
	if entries := m["skipped_unreadable"].([]any); len(entries) != 1 || entries[0] != rel || m["format"] != float64(2) {
		t.Fatalf("summary %+v", m)
	}
	delete(req, "output")
	resp := h.do(http.MethodPost, "/api/backup", req)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("X-Zwai-Skipped-Unreadable") != "1" {
		t.Fatalf("download %d %v", resp.StatusCode, resp.Header)
	}
}
