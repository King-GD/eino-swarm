package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/mcpclient"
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
	// A native call owns its tool selection. No chat turn or language
	// model is required to read an actual file in this conversation.
	voiceThread, err := eng.CreateThread("Call", "", "")
	if err != nil {
		t.Fatal(err)
	}
	dir := cfg.WorkspaceDir(voiceThread.ID)
	if voiceThread.TaskWorkspace != "" {
		dir = filepath.Join(cfg.DataDir(), voiceThread.TaskWorkspace, "work")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "note.txt"), []byte("voice evidence"), 0600); err != nil {
		t.Fatal(err)
	}
	dial := func() string {
		raw := request("client_secrets", withScope(`"direct_tools":true,"thread_id":"`+voiceThread.ID+`"`), 200)
		var offer struct {
			Session string `json:"tool_session"`
			Tools   []struct {
				Name       string
				Type       string
				Parameters map[string]any
			}
		}
		if json.Unmarshal([]byte(raw), &offer) != nil || offer.Session == "" || strings.Contains(raw, "ask_agent") || strings.Contains(raw, "voice evidence") {
			t.Fatal("missing or unsafe offer")
		}
		names := map[string]bool{}
		for _, d := range offer.Tools {
			if d.Type != "function" || d.Parameters["type"] != "object" {
				t.Fatal("invalid tool")
			}
			names[d.Name] = true
		}
		if !names[mcpclient.DirectToolName("reports", "lookup")] || strings.Contains(raw, "local-credential") || strings.Contains(raw, "/mcp") {
			t.Fatal("invalid direct catalog", names)
		}
		if !names["read"] || !names["web_search"] || names["query_history"] || strings.Contains(raw, `"env":`) {
			t.Fatal(names)
		}
		return offer.Session
	}
	remote := config.MCPServer{ID: "reports", Enabled: true, Transport: "streamable_http", URL: gateway.URL + "/mcp", Headers: map[string]string{"X-Key": "local-credential"}}
	catalog := mcpclient.Catalog{ServerID: remote.ID, Tools: []mcpclient.ToolDescriptor{{Name: "lookup", OriginalName: "lookup", Description: "Find report", InputSchema: map[string]any{"type": "object", "properties": map[string]any{}}}}}
	if err := mcpclient.SaveCatalog(cfg.DataDir(), remote, catalog); err != nil {
		t.Fatal(err)
	}
	cfg.MCP.Servers = []config.MCPServer{remote}
	session := dial()
	invoke := func(id, name, thread, args string, status int) string {
		data, _ := json.Marshal(map[string]any{"tool_session": session, "thread_id": thread, "call_id": id, "name": name, "arguments": args})
		return request("tools/invoke", string(data), status)
	}
	const args = `{"file_path":"note.txt"}`
	if got := invoke("call_ok", "read", voiceThread.ID, args, 200); !strings.Contains(got, "voice evidence") {
		t.Fatal("did not return real read result")
	}
	const writeArgs = `{"file_path":"from_voice.txt","content":"confirmed"}`
	if err := st.UpdateThread(voiceThread.ID, map[string]any{"plan_mode": true}); err != nil {
		t.Fatal(err)
	}
	invoke("call_plan", "write", voiceThread.ID, writeArgs, 403)
	if _, err := os.Stat(filepath.Join(dir, "from_voice.txt")); !os.IsNotExist(err) {
		t.Fatal("wrote in plan mode")
	}
	if err := st.UpdateThread(voiceThread.ID, map[string]any{"plan_mode": false}); err != nil {
		t.Fatal(err)
	}
	invoke("call_confirmed", "write", voiceThread.ID, writeArgs, 200)
	if b, err := os.ReadFile(filepath.Join(dir, "from_voice.txt")); err != nil || string(b) != "confirmed" {
		t.Fatal("missing tool side effect")
	}
	if turns, err := srv.engine.Store().ListTurns(voiceThread.ID); err != nil || len(turns) != 0 {
		t.Fatal("tool invocation started a conversation turn")
	}
	invoke("call_ok", "read", voiceThread.ID, args, 403)
	invoke("call_scope", "read", "live-thread", args, 403)
	invoke("call_bad", "ask_agent", voiceThread.ID, args, 403)
	invoke("call_args", "read", voiceThread.ID, `{"file_path":"note.txt","extra":true}`, 403)
	invoke("call_type", "read", voiceThread.ID, `{"file_path":12}`, 403)
	remoteName := mcpclient.DirectToolName("reports", "lookup")
	cfg.MCP.Servers[0].DisabledTools = []string{"lookup"}
	invoke("remote_disabled", remoteName, voiceThread.ID, `{}`, 403)
	cfg.MCP.Servers[0].DisabledTools = nil
	changed := remote
	changed.URL += "/replacement"
	if err := mcpclient.SaveCatalog(cfg.DataDir(), changed, catalog); err != nil {
		t.Fatal(err)
	}
	cfg.MCP.Servers[0] = changed
	invoke("remote_changed", remoteName, voiceThread.ID, `{}`, 403)
	cfg.MCP.Servers[0] = remote
	cfg.Tools.Disabled = []string{"read"}
	invoke("call_off", "read", voiceThread.ID, args, 403)
	cfg.Tools.Disabled = nil
	request("tools/close", `{"tool_session":"`+session+`"}`, 200)
	invoke("call_closed", "read", voiceThread.ID, args, 403)
	var draft struct {
		Session string `json:"tool_session"`
	}
	if json.Unmarshal([]byte(request("client_secrets", withScope(`"direct_tools":true`), 200)), &draft) != nil || draft.Session == "" {
		t.Fatal("missing draft session")
	}
	session = draft.Session
	if res := invoke("call_from_draft", "read", voiceThread.ID, args, 200); !strings.Contains(res, "voice evidence") {
		t.Fatal(res)
	}
	invoke("call_other_thread", "read", "live-thread", args, 403)
	session = dial()
	publish("realtime", true)
	if selections(1)[0].Configurable {
		t.Fatal("managed role can switch models")
	}
	request("client_secrets", extra, 403)
	publish("unknown", false)
	invoke("call_revoked", "read", voiceThread.ID, args, 403)
	request("client_secrets", body, 403)
	profile, err := provider.NewAccountProfile(id, gateway.URL+"/client/desktop/v1", credential,
		provider.AccountProfile{Label: "Managed", Instruction: "Official account rule.", RestrictTools: true, Tools: []string{"read"}})
	if err != nil {
		t.Fatal(err)
	}
	profile.SetRoles([]provider.AccountRole{{ID: "realtime", Enabled: true}})
	profile.SetCapabilities(&provider.SourceCapabilities{Authorized: true, Available: true, Capabilities: map[string]provider.RoleCapability{
		"realtime": {Supported: true, Available: true, Endpoints: []string{"realtime"}},
	}})
	pool.SetAccountSource(profile)
	allowed, err := eng.VoiceTools(t.Context(), selections(1)[0].ID, voiceThread.ID, "")
	if err != nil || len(allowed) != 1 || allowed[0].Name != "read" {
		t.Fatal("call exceeded account tool policy")
	}
	rule, err := pool.RealtimeInstruction(selections(1)[0].ID)
	if err != nil || rule != "Official account rule." {
		t.Fatal("wrong source instruction")
	}
	cfg.Personality.Instructions = "Personal rule."
	ordered, scope, err := srv.callInstructions("live-thread", "", rule)
	if err != nil || scope != "live-project" || !strings.Contains(ordered, rule) || strings.Index(ordered, rule) >= strings.Index(ordered, "Personal rule.") || strings.Index(ordered, "Personal rule.") >= strings.Index(ordered, "Answer in Italian here.") {
		t.Fatal("call guidance out of order")
	}
	pool.SetAccountSource(nil)
	selections(0)
	if calls.Load() != 6 {
		t.Fatal("denied or revoked selection reached gateway")
	}
}
