package server_test

import (
	"io"
	"net/http"
	"runtime"
	"strings"
	"testing"
)

func TestUntaggedBuildDoesNotOfferAnUpdate(t *testing.T) {
	h := newHarness(t)
	res := h.do(http.MethodGet, "/api/update", nil)
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	body := string(raw)
	if res.StatusCode != http.StatusOK || !strings.Contains(body, `"status":"unsupported"`) {
		t.Fatalf("status %d body %s", res.StatusCode, raw)
	}
	if (runtime.GOOS == "darwin" || runtime.GOOS == "windows") && !strings.Contains(body, `"reason":"development"`) {
		t.Fatalf("untagged desktop build must report development reason: %s", raw)
	}
	res = h.do(http.MethodPost, "/api/update", map[string]any{"version": "1.2.4"})
	defer res.Body.Close()
	raw, _ = io.ReadAll(res.Body)
	if res.StatusCode != http.StatusConflict {
		t.Fatalf("install %d %s", res.StatusCode, raw)
	}
}

func TestUpdateProgressRouteIsAvailable(t *testing.T) {
	h := newHarness(t)
	res := h.do(http.MethodGet, "/api/update/progress", nil)
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"stage":"idle"`) || !strings.Contains(string(raw), `"downloaded_bytes":0`) {
		t.Fatalf("progress %d %s", res.StatusCode, raw)
	}
}
