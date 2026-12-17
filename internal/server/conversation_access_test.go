package server_test

import (
	"bytes"
	"net/http"
	"strings"
	"testing"
)

func TestConversationDocumentsRequireLoopbackAndSameOrigin(t *testing.T) {
	h := newHarness(t)
	id := h.newThread()
	for _, path := range []string{"/api/conversation-shares", "/api/threads/" + id + "/export", "/api/threads/" + id + "/shares"} {
		for _, variant := range []string{"cross-site", "foreign", "unexpected-host"} {
			method := "GET"
			if strings.HasSuffix(path, "/shares") {
				method = "POST"
			}
			req, err := http.NewRequest(method, h.srv.URL+path, bytes.NewReader([]byte("{}")))
			if err != nil {
				t.Fatal(err)
			}
			switch variant {
			case "cross-site":
				req.Header.Set("Sec-Fetch-Site", "cross-site")
			case "foreign":
				req.Header.Set("Origin", "https://other.invalid")
			case "unexpected-host":
				req.Host = "other.invalid"
			}
			resp, err := h.srv.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != 403 || resp.Header.Get("Access-Control-Allow-Origin") != "" {
				t.Errorf("unexpected %s %s: %d", variant, path, resp.StatusCode)
			}
		}
	}
	h.json("DELETE", "/api/conversation-shares/not-an-id", map[string]any{"account": "known"}, 400)
	h.json("DELETE", "/api/conversation-shares/not-an-id", map[string]any{"extra": "unknown"}, 400)
	h.json("POST", "/api/threads/missing/export", map[string]any{"format": "pdf", "locale": "en", "revision": "old", "indices": []int{0}}, 404)
	h.json("POST", "/api/threads/"+id+"/export", nil, 400)
}
