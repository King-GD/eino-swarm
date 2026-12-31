package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestRealtimeDeviceTicketNegotiatedSourceAndRevocation(t *testing.T) {
	cfg, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	pool := provider.New(cfg)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	eng := engine.New(cfg, st, pool, log)
	defer eng.Shutdown()
	srv, err := New(Options{Engine: eng, Logger: log})
	if err != nil {
		t.Fatal(err)
	}
	const credential = "host-credential-never-visible"
	var calls atomic.Int32
	ticket := "ek_" + strings.Repeat("1", 64)
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var body struct{ Session struct{ Type, Model string } }
		if r.Method != "POST" || r.URL.Path != "/client/desktop/v1/realtime/client_secrets" || r.Header.Get("Authorization") != "Bearer "+credential || json.NewDecoder(r.Body).Decode(&body) != nil || body.Session.Type != "realtime" || body.Session.Model != "omni" {
			t.Error("gateway ticket did not use the negotiated source and typed public model")
		}
		json.NewEncoder(w).Encode(map[string]any{"value": ticket, "expires_at": time.Now().Unix() + 45, "session": map[string]string{"type": "realtime", "model": "omni"}, "ignored": credential})
	}))
	defer gateway.Close()
	const id = "gateway:0123456789abcdef0123456789abcdef"
	publish := func(endpoint string, fixed bool) {
		src, e := provider.NewAccountSource(id, "Gateway", gateway.URL+"/client/desktop/v1", credential, provider.Catalog{
			Names: []string{"chat", "omni", "omni2"}, Types: map[string]string{"chat": "chat", "omni": "realtime", "omni2": "realtime"},
		})
		if e != nil {
			t.Fatal(e)
		}
		src.SetModelPolicy(!fixed, map[string]string{"realtime": "omni"})
		src.SetCapabilities(&provider.SourceCapabilities{Authorized: true, Available: true, Configurable: !fixed, Capabilities: map[string]provider.RoleCapability{
			"realtime": {Supported: true, Available: true, Configurable: !fixed, Endpoints: []string{endpoint}},
		}})
		pool.SetAccountSource(src)
	}
	request := func(path, body string, status int) string {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, "/api/realtime/"+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		srv.Handler().ServeHTTP(w, r)
		if w.Code != status || strings.Contains(w.Body.String(), credential) {
			t.Fatalf("unexpected response %d, expected %d or credential disclosure", w.Code, status)
		}
		if status == 200 && !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
			t.Error("ticket response cacheable")
		}
		return w.Body.String()
	}
	selections := func(count int) []struct {
		ID, Model    string
		Configurable bool
	} {
		t.Helper()
		var out struct {
			Models []struct {
				ID, Model    string
				Configurable bool
			}
		}
		if json.Unmarshal([]byte(request("models", "", 200)), &out) != nil || len(out.Models) != count {
			t.Fatalf("invalid model projection, wanted %d choices", count)
		}
		return out.Models
	}
	publish("audio_speech", false)
	selections(0)
	publish("realtime", false)
	rows := selections(2)
	if !rows[0].Configurable || rows[0].Model != "omni" || rows[0].ID == "" {
		t.Fatal("default realtime projection")
	}
	body := "{\"id\":\"" + rows[0].ID + "\"}"
	extra := "{\"id\":\"" + rows[1].ID + "\"}"
	request("client_secrets", strings.Replace(body, "}", ",\"url\":\"https://invalid.example\"}", 1), 400)
	request("client_secrets", "{\"id\":\"chat\"}", 403)
	got := request("client_secrets", body, 200)
	if !strings.Contains(got, ticket) || !strings.Contains(got, strings.Replace(gateway.URL, "http", "ws", 1)+"/client/desktop/v1/realtime?model=omni") {
		t.Fatal("missing socket ticket")
	}
	publish("realtime", true)
	if selections(1)[0].Configurable {
		t.Fatal("managed role can switch models")
	}
	request("client_secrets", extra, 403)
	publish("unknown", false)
	request("client_secrets", body, 403)
	pool.SetAccountSource(nil)
	selections(0)
	if calls.Load() != 1 {
		t.Fatal("denied or revoked selection reached gateway")
	}
}
