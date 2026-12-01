package server_test

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestWorkspaceMediaPreviewSupportsRangesAndKeepsDownloadsSafe(t *testing.T) {
	h := newHarness(t)
	id := h.newThread()
	name := "中文朗读.M4A"
	contents := "0123456789"
	upload := h.upload(id, map[string]string{name: contents, "page.html": "<script>alert(1)</script>", "clip.mp4": contents})
	upload.Body.Close()
	if upload.StatusCode != http.StatusCreated {
		t.Fatalf("upload status %d", upload.StatusCode)
	}
	base := h.srv.URL + "/api/threads/" + id + "/download/uploads/"
	for _, tc := range []struct {
		name, method, requested, contentType, contentRange, want string
		status                                                   int
	}{
		{name, http.MethodHead, "", "audio/mp4", "", "", http.StatusOK},
		{name, http.MethodGet, "bytes=0-1", "audio/mp4", "bytes 0-1/10", "01", http.StatusPartialContent},
		{name, http.MethodGet, "bytes=-3", "audio/mp4", "bytes 7-9/10", "789", http.StatusPartialContent},
		{"clip.mp4", http.MethodGet, "bytes=3-", "video/mp4", "bytes 3-9/10", "3456789", http.StatusPartialContent},
		{name, http.MethodGet, "bytes=10-", "", "bytes */10", "", http.StatusRequestedRangeNotSatisfiable},
		{"page.html", http.MethodGet, "", "", "", "", http.StatusUnsupportedMediaType},
	} {
		req, err := http.NewRequest(tc.method, base+url.PathEscape(tc.name)+"?preview=media", nil)
		if err != nil {
			t.Fatal(err)
		}
		if tc.requested != "" {
			req.Header.Set("Range", tc.requested)
		}
		response, err := h.srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(response.Body)
		response.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != tc.status || response.Header.Get("Content-Range") != tc.contentRange {
			t.Fatalf("%s %s %s: %d %v", tc.method, tc.name, tc.requested, response.StatusCode, response.Header)
		}
		if tc.contentType == "" {
			continue
		}
		if string(body) != tc.want || response.Header.Get("Content-Type") != tc.contentType ||
			response.Header.Get("Accept-Ranges") != "bytes" || response.Header.Get("X-Content-Type-Options") != "nosniff" ||
			!strings.HasPrefix(response.Header.Get("Content-Disposition"), "attachment") {
			t.Fatalf("%s %s %s: %q %v", tc.method, tc.name, tc.requested, body, response.Header)
		}
	}
}
