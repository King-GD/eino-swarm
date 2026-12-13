package server

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

// Both admission paths must decide on one serialized origin. Use a no-op
// handler so even a regression cannot execute an application operation.
func TestOriginAdmissionAgreesOnBrowserRequests(t *testing.T) {
	router := gin.New()
	api := router.Group("/api", new(Server).rejectForeignOrigin())
	methods := []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}
	for _, method := range methods {
		api.Handle(method, "/check", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	}
	for _, tc := range []struct {
		name   string
		host   string
		origin []string
		secure bool
		want   bool
	}{
		{"local", "localhost", []string{"http://LOCALHOST"}, false, true},
		{"ipv6", "[::1]:8100", []string{"http://[::1]:8100"}, false, true},
		{"tls", "localhost", []string{"https://localhost"}, true, true},
		{"wrong protocol", "localhost", []string{"https://localhost"}, false, false},
		{"plain onto tls", "localhost", []string{"http://localhost"}, true, false},
		{"duplicate", "localhost", []string{"http://localhost", "http://localhost"}, false, false},
		{"empty value", "localhost", []string{""}, false, false},
		{"non-origin url", "localhost", []string{"http://localhost/path"}, false, false},
		{"query", "localhost", []string{"http://localhost?"}, false, false},
		{"fragment", "localhost", []string{"http://localhost#"}, false, false},
		{"userinfo", "localhost", []string{"http://name@localhost"}, false, false},
		{"invalid scheme", "localhost", []string{"file://localhost"}, false, false},
		{"port", "localhost:8100", []string{"http://localhost:8101"}, false, false},
		{"foreign", "example.invalid", []string{"http://example.invalid"}, false, false},
		{"opaque", "localhost", []string{"null"}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, method := range methods {
				req := httptest.NewRequest(method, "/api/check", nil)
				req.Host = tc.host
				req.Header["Origin"] = tc.origin
				if tc.secure {
					req.TLS = &tls.ConnectionState{}
				}
				w := httptest.NewRecorder()
				router.ServeHTTP(w, req)
				if (w.Code == http.StatusNoContent) != tc.want || (!tc.want && w.Code != http.StatusForbidden) ||
					sameOrigin(req) != tc.want || w.Header().Get("Access-Control-Allow-Origin") != "" {
					t.Fatalf("%s status=%d terminal=%v expected admission=%v", method, w.Code, sameOrigin(req), tc.want)
				}
			}
		})
	}
}
