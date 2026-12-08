package server_test

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestWorkspaceHTTPSearchSeesExternalDirectoryReplacement(t *testing.T) {
	h := newHarness(t)
	id := h.newThread()
	root := h.app.Engine.WorkspaceDir(id)
	dir := filepath.Join(root, "output")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	oldFile := filepath.Join(dir, "report-old.md")
	if err := os.WriteFile(oldFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	search := func(want string) {
		t.Helper()
		response := h.json(http.MethodGet, "/api/threads/"+id+"/files?q=report", nil, http.StatusOK)
		files, ok := response["files"].([]any)
		if !ok || len(files) != 1 || files[0].(map[string]any)["path"] != want {
			t.Fatalf("search files = %+v, want %s", response["files"], want)
		}
	}
	search("work/output/report-old.md")
	// The workspace walker must detect ordinary filesystem activity even when
	// none of the API upload, delete, or root refresh operations were used.
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "report-current.md"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	search("work/output/report-current.md")
}
