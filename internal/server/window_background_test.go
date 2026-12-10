package server_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesktopWindowBackgroundUsesLoopbackSettingsConnection(t *testing.T) {
	h := newHarness(t)
	path := filepath.Join(h.app.Config.DataDir(), "window-bg.json")
	put := func(t *testing.T, origin, body string, want int) {
		t.Helper()
		req, err := http.NewRequest(http.MethodPut, h.srv.URL+"/api/desktop/window-background", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		res, err := h.srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("PUT returned %d, want %d", res.StatusCode, want)
		}
	}

	put(t, h.srv.URL, `{"colour":[4,12,32]}`, http.StatusNoContent)
	for _, tc := range []struct {
		name, origin, body string
		status             int
	}{
		{"missing origin", "", `{"colour":[255,255,255]}`, http.StatusForbidden},
		{"foreign origin", "http://other.example", `{"colour":[255,255,255]}`, http.StatusForbidden},
		{"foreign scheme", strings.Replace(h.srv.URL, "http:", "https:", 1), `{"colour":[255,255,255]}`, http.StatusForbidden},
		{"missing colour", h.srv.URL, `{}`, http.StatusBadRequest},
		{"short colour", h.srv.URL, `{"colour":[1,2]}`, http.StatusBadRequest},
		{"null channel", h.srv.URL, `{"colour":[1,null,3]}`, http.StatusBadRequest},
		{"negative channel", h.srv.URL, `{"colour":[-1,2,3]}`, http.StatusBadRequest},
		{"channel overflow", h.srv.URL, `{"colour":[1,2,256]}`, http.StatusBadRequest},
		{"trailing payload", h.srv.URL, `{"colour":[1,2,3]}{}`, http.StatusBadRequest},
		{"oversized payload", h.srv.URL, `{"colour":[1,2,3]}` + strings.Repeat(" ", 256), http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) { put(t, tc.origin, tc.body, tc.status) })
	}
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != `{"rgb":[4,12,32]}` {
		t.Fatalf("expected the desktop's original on-disk format, got %q (%v)", raw, err)
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	put(t, h.srv.URL, `{"colour":[255,255,255]}`, http.StatusInternalServerError)
}
