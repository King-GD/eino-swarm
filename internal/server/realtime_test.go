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
	cfg.Personality.Instructions = "Always reply in French."
	if err := st.CreateProject(&store.Project{ID: "live-project", Name: "Live", SystemPrompt: "Answer in Italian here."}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateThread(&store.Thread{ID: "live-thread", ProjectID: "live-project", Title: "PRIVATE TITLE"}); err != nil {
		t.Fatal(err)
	}
	withScope := func(scope string) string { return strings.TrimSuffix(body, "}") + "," + scope + "}" }
	request("client_secrets", withScope(`"thread_id":"gone"`), 400)
	request("client_secrets", withScope(`"project_id":"gone"`), 400)
	request("client_secrets", withScope(`"thread_id":"live-thread","project_id":"live-project"`), 400)
	request("client_secrets", withScope(`"instructions":"override"`), 400)
	got := request("client_secrets", withScope(`"thread_id":"live-thread"`), 200)
	var scoped struct{ Instructions string }
	if json.Unmarshal([]byte(got), &scoped) != nil || !strings.Contains(scoped.Instructions, cfg.Personality.Instructions) || strings.Index(scoped.Instructions, "Answer in Italian here.") < strings.Index(scoped.Instructions, cfg.Personality.Instructions) || strings.Contains(got, "PRIVATE TITLE") {
		t.Error("missing ordered account preferences or project scope")
	}
	newCall := request("client_secrets", withScope(`"project_id":"live-project"`), 200)
	if !strings.Contains(newCall, "Answer in Italian here.") {
		t.Error("new project call missing guidance")
	}
	home := request("client_secrets", body, 200)
	if !strings.Contains(home, "Always reply in French.") || strings.Contains(home, "Answer in Italian here.") {
		t.Error("wrong home scope")
	}
	cfg.Personality.Instructions = strings.Repeat("中", 1400)
	request("client_secrets", body, 422)
	cfg.Personality.Instructions = ""
	if !strings.Contains(got, ticket) || !strings.Contains(got, strings.Replace(gateway.URL, "http", "ws", 1)+"/client/desktop/v1/realtime?model=omni") {
		t.Fatal("missing socket ticket")
	}
	turn := &store.Turn{ThreadID: "live-thread", UserText: "private task"}
	if err := st.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	result := "threads/live-thread/turns/" + turn.ID
	if raw := request(result, "", 200); strings.Contains(raw, "private") || !strings.Contains(raw, "running") {
		t.Error("leaked pending input")
	}
	request("threads/different/turns/"+turn.ID, "", 404)
	if err := st.FinishTurn(turn.ID, store.TurnDone, "public result", "private failure"); err != nil {
		t.Fatal(err)
	}
	if raw := request(result, "", 200); !strings.Contains(raw, "public result") || strings.Contains(raw, "private") {
		t.Error("incorrect answer projection")
	}
	publish("realtime", true)
	if selections(1)[0].Configurable {
		t.Fatal("managed role can switch models")
	}
	request("client_secrets", extra, 403)
	publish("unknown", false)
	request("client_secrets", body, 403)
	profile, err := provider.NewAccountProfile(id, gateway.URL+"/client/desktop/v1", credential,
		provider.AccountProfile{Label: "Managed", Instruction: "Official account rule."})
	if err != nil {
		t.Fatal(err)
	}
	profile.SetRoles([]provider.AccountRole{{ID: "realtime", Enabled: true}})
	profile.SetCapabilities(&provider.SourceCapabilities{Authorized: true, Available: true, Capabilities: map[string]provider.RoleCapability{
		"realtime": {Supported: true, Available: true, Endpoints: []string{"realtime"}},
	}})
	pool.SetAccountSource(profile)
	rule, err := pool.RealtimeInstruction(selections(1)[0].ID)
	if err != nil || rule != "Official account rule." {
		t.Fatal("wrong source instruction")
	}
	cfg.Personality.Instructions = "Personal rule."
	ordered, err := srv.callInstructions("live-thread", "", rule)
	if err != nil || !strings.Contains(ordered, rule) || strings.Index(ordered, rule) >= strings.Index(ordered, "Personal rule.") || strings.Index(ordered, "Personal rule.") >= strings.Index(ordered, "Answer in Italian here.") {
		t.Fatal("call guidance out of order")
	}
	pool.SetAccountSource(nil)
	selections(0)
	if calls.Load() != 3 {
		t.Fatal("denied or revoked selection reached gateway")
	}
}
