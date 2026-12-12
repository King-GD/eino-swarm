package app

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/server"
)

type metadataListener struct{ net.Listener }

func (metadataListener) Addr() net.Addr { return &net.TCPAddr{IP: net.IPv4zero} }

// Read actual advertised capabilities without listening on any interface
// or invoking an OS launcher. An omitted host is an explicit wildcard bind.
func TestDesktopHooksRequireALocalBindInMetadata(t *testing.T) {
	for _, tc := range []struct {
		mode      string
		addr      string
		inherited net.Listener
		want      bool
	}{
		{server.ModeEngine, "", nil, true},
		{server.ModeEngine, ":0", nil, false},
		{server.ModeDesktop, "[::]:0", nil, false},
		{server.ModeDesktop, "127.0.0.1:0", nil, true},
		{server.ModeEngine, "[::1]:0", nil, true},
		{server.ModeWeb, "127.0.0.1:0", nil, false},
		{server.ModeEngine, "127.0.0.1:0", metadataListener{}, false},
	} {
		t.Run(tc.mode+"-"+tc.addr, func(t *testing.T) {
			a, err := New(Options{Mode: tc.mode, DataDir: t.TempDir(), Addr: tc.addr, Mock: true, NoAssets: true, HostListener: tc.inherited})
			if err != nil {
				t.Fatal(err)
			}
			defer a.Shutdown(context.Background())
			w := httptest.NewRecorder()
			a.Server.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/meta", nil))
			var meta struct {
				Capabilities map[string]bool `json:"capabilities"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &meta); err != nil || w.Code != http.StatusOK {
				t.Fatalf("meta status=%d err=%v", w.Code, err)
			}
			for _, name := range []string{"reveal", "open_url"} {
				if got, ok := meta.Capabilities[name]; !ok || got != tc.want {
					t.Errorf("%s present=%v enabled=%v want=%v", name, ok, got, tc.want)
				}
			}
		})
	}
}
