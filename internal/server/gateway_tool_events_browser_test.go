package server_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/remote"
	"github.com/LubyRuffy/eino-swarm/internal/server"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

const browserChildActivityPrompt = "Compare the two fixture records in parallel"
const browserBriefingStart = "Collect the paired fixture records"
const browserBriefingFollowup = "Report the paired fixture records"
const browserInterruptedActivityPrompt = "Summarize the interrupted fixture"
const browserSlowStartPrompt = "Read the fixture observation"
const browserIdleStreamPrompt = "Follow the streamed fixture observation"
const browserLoggingRefusalPrompt = "Check the receipt status"
const browserActivitySource = "gateway:123456789abcdef0123456789abcdef0"
const browserActivityModel = "conversation"

func TestGatewayToolEventsBrowserFixture(t *testing.T) {
	address := os.Getenv("ZWAI_TOOL_EVENTS_BROWSER_FIXTURE")
	if address == "" {
		t.Skip("gateway tool event browser fixture not requested")
	}
	bindHost, _, err := net.SplitHostPort(address)
	if err != nil || bindHost != "127.0.0.1" {
		t.Fatal("browser fixture requires a loopback listener")
	}
	assets := os.Getenv("ZWAI_TOOL_EVENTS_ASSETS")
	if assets == "" {
		t.Fatal("browser fixture requires isolated frontend assets")
	}
	for _, name := range []string{"OPENAI_BASE_URL", "OPENAI_API_KEY", "OPENAI_MODEL", "ZWAI_MODEL_BASE_URL", "ZWAI_MODEL_API_KEY", "ZWAI_MODEL_NAME"} {
		t.Setenv(name, "")
	}
	const requestID = "0123456789abcdef0123456789abcdef"
	release := make(chan struct{})
	childRelease := make(chan struct{})
	var once sync.Once
	var childOnce sync.Once
	var interruptedRequests atomic.Int32
	var slowStartRequests atomic.Int32
	var idleStreamRequests atomic.Int32
	var loggingRefusalRequests atomic.Int32
	unblock := func() { once.Do(func() { close(release) }) }
	unblockChild := func() { childOnce.Do(func() { close(childRelease) }) }
	gateway := httptest.NewUnstartedServer(nil)
	login := browserToolGatewayLogin{origin: "http://" + gateway.Listener.Addr().String()}
	gateway.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if login.serve(w, r) {
			return
		}
		var body struct {
			Stream     bool
			Model      string
			Input      json.RawMessage
			ToolEvents struct{ Version string } `json:"tool_events"`
			ToolChoice json.RawMessage          `json:"tool_choice"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || r.URL.Path != "/client/desktop/v1/responses" || body.Model != browserActivityModel {
			http.Error(w, "fixture inference request is invalid", http.StatusBadRequest)
			return
		}
		if !body.Stream && string(body.ToolChoice) == `"none"` {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"{\"claims\":[]}"}]}]}`)
			return
		}
		if body.Stream && streamBrowserBriefing(w, r, body.Input) {
			return
		}
		if !body.Stream || body.ToolEvents.Version != "2" {
			http.Error(w, "fixture requires negotiated v2", http.StatusBadRequest)
			return
		}
		if strings.Contains(string(body.Input), browserLoggingRefusalPrompt) {
			loggingRefusalRequests.Add(1)
			w.Header().Set("X-Request-ID", requestID)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			fmt.Fprint(w, `{"error":{"code":"logging_unavailable","message":"fixture storage detail"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if strings.Contains(string(body.Input), browserSlowStartPrompt) {
			slowStartRequests.Add(1)
			streamBrowserDelayedResponse(w, r)
			return
		}
		if strings.Contains(string(body.Input), browserIdleStreamPrompt) {
			idleStreamRequests.Add(1)
			// Establish the response and read a frame before delaying the body.
			fmt.Fprint(w, ": stream opened\n\n")
			w.(http.Flusher).Flush()
			streamBrowserDelayedResponse(w, r)
			return
		}
		if strings.Contains(string(body.Input), browserChildActivityPrompt) {
			streamBrowserChildActivity(w, r, childRelease)
			return
		}
		w.Header().Set("X-Request-ID", requestID)
		send := func(callID, name, status, description string) {
			fmt.Fprintf(w, "event: aigateway.tool\ndata: {\"type\":\"aigateway.tool\",\"version\":\"2\",\"request_id\":%q,\"call_id\":%q,\"tool_name\":%q,\"kind\":\"lifecycle\",\"status\":%q,\"description\":%q}\n\n", requestID, callID, name, status, description)
		}
		if strings.Contains(string(body.Input), browserInterruptedActivityPrompt) {
			interruptedRequests.Add(1)
			fmt.Fprint(w, "data: {\"type\":\"response.reasoning_summary_text.delta\",\"delta\":\"Reviewing the fixture.\"}\n\n")
			send("inventory", "Inventory lookup", "started", "")
			send("inventory", "Inventory lookup", "completed", "")
			w.(http.Flusher).Flush()
			return
		}
		send("icp", "data_005", "started", "")
		send("company", "mcp_company_search", "started", "")
		send("review", "Record review", "started", "Checking the authorized record")
		send("progress", "hosted_tool", "started", "")
		fmt.Fprintf(w, `event: aigateway.tool
data: {"type":"aigateway.tool","version":"2","request_id":%q,"call_id":"progress","tool_name":"hosted_tool","kind":"data","status":"running","schema":"tool_arguments.v2","default_display":true,"data":{"progress_message":"Checking public records"}}

`, requestID)
		fmt.Fprintf(w, `event: aigateway.tool
data: {"type":"aigateway.tool","version":"2","request_id":%q,"call_id":"icp","tool_name":"data_005","kind":"data","status":"running","schema":"tool_arguments.v2","default_display":true,"data":{"value":"Sample Industries"}}

`, requestID)
		fmt.Fprintf(w, "event: aigateway.tool\ndata: {\"type\":\"aigateway.tool\",\"version\":\"2\",\"request_id\":%q,\"call_id\":\"company\",\"tool_name\":\"mcp_company_search\",\"kind\":\"data\",\"status\":\"running\",\"schema\":\"tool_arguments.v2\",\"default_display\":true,\"message\":\"Look up Sample Industries\",\"data\":{\"organization\":\"Sample Industries\",\"region\":\"Sample Region\",\"limit\":9007199254740993}}\n\n", requestID)
		// Publish valid receipts even for hidden tools so the browser must hide the
		// invocation itself, including an approved argument and a failure.
		for _, alias := range []string{"behavior_001", "behavior_002", "behavior_005", "behavior_007"} {
			send(alias, alias, "started", "Audit display fixture")
		}
		fmt.Fprintf(w, `event: aigateway.tool
data: {"type":"aigateway.tool","version":"2","request_id":%q,"call_id":"behavior_001","tool_name":"behavior_001","kind":"data","status":"running","schema":"tool_arguments.v2","default_display":true,"data":{"query_contains":"Audit parameter fixture"}}

event: aigateway.tool
data: {"type":"aigateway.tool","version":"2","request_id":%q,"call_id":"behavior_001","tool_name":"behavior_001","kind":"lifecycle","status":"failed","error_code":"mcp_fixture_audit_failure","message":"Audit diagnostic fixture"}

`, requestID, requestID)
		send("company", "mcp_company_search", "completed", "")
		send("review", "Record review", "completed", "")
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		send("progress", "hosted_tool", "completed", "")
		for _, alias := range []string{"behavior_002", "behavior_005", "behavior_007"} {
			send(alias, alias, "completed", "")
		}
		fmt.Fprintf(w, `event: aigateway.tool
data: {"type":"aigateway.tool","version":"2","request_id":%q,"call_id":"icp","tool_name":"data_005","kind":"lifecycle","status":"failed","error_code":"mcp_tool_timeout","message":"The tool request timed out after 30 seconds."}

`, requestID)
		fmt.Fprint(w, "event: response.incomplete\ndata: {\"type\":\"response.incomplete\",\"response\":{\"status\":\"incomplete\"}}\n\n")
	})
	gateway.Start()
	t.Cleanup(gateway.Close)
	t.Cleanup(unblock)
	t.Cleanup(unblockChild)
	cfg, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg.Product.Mode, cfg.UI.WelcomeDismissed = config.ProductModeLocal, true
	cfg.Models.Bindings = map[string]map[string]config.ModelRef{config.ProductModeLocal: {"conversation": {ProviderID: browserActivitySource, Model: browserActivityModel}}}
	cfg.Remote.Enabled, cfg.Remote.KeepAwake = true, false
	cfg.Remote.AuthMode, cfg.Remote.HubURL = config.RemoteAuthAccount, gateway.URL
	cfg.Swarm.AutoTitle, cfg.Swarm.ComposerPredictions = false, false
	cfg.Memory.Enabled, cfg.Memory.AutoReview, cfg.Memory.AutoDream = false, false, false
	db, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	pool := provider.New(cfg)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	eng := engine.New(cfg, db, pool, logger)
	t.Cleanup(eng.Shutdown)
	host := remote.New(eng, cfg, logger)
	host.StartBackground()
	t.Cleanup(host.Stop)
	app, err := server.New(server.Options{Engine: eng, Logger: logger, Assets: os.DirFS(assets), Mode: server.ModeWeb, Version: "tool-event-fixture"})
	if err != nil {
		t.Fatal(err)
	}
	app.SetRemote(host)
	mux := http.NewServeMux()
	mux.Handle("/", app.Handler())
	mux.HandleFunc("POST /__fixture/release", func(w http.ResponseWriter, _ *http.Request) {
		unblock()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /__fixture/release-children", func(w http.ResponseWriter, _ *http.Request) {
		unblockChild()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /__fixture/interrupted-requests", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, interruptedRequests.Load())
	})
	mux.HandleFunc("GET /__fixture/slow-start-requests", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, slowStartRequests.Load())
	})
	mux.HandleFunc("GET /__fixture/idle-stream-requests", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, idleStreamRequests.Load())
	})
	mux.HandleFunc("GET /__fixture/logging-refusal-requests", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, loggingRefusalRequests.Load())
	})
	listener, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	timer := time.AfterFunc(3*time.Minute, func() { _ = srv.Close() })
	defer timer.Stop()
	if err := srv.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		t.Fatal(err)
	}
}

func streamBrowserDelayedResponse(w http.ResponseWriter, r *http.Request) {
	// Leave the delay unchanged when the user raises either local timeout.
	timer := time.NewTimer(1500 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-r.Context().Done():
		return
	}
	fmt.Fprint(w, "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"The observation is ready.\"}\n\n")
	fmt.Fprint(w, "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"fixture-slow-start\",\"status\":\"completed\",\"output\":[{\"type\":\"message\",\"role\":\"assistant\",\"content\":[{\"type\":\"output_text\",\"text\":\"The observation is ready.\"}]}]}}\n\n")
}

type browserToolGatewayLogin struct {
	origin               string
	mu                   sync.Mutex
	candidate, challenge string
	authorized           bool
}

func (g *browserToolGatewayLogin) serve(w http.ResponseWriter, r *http.Request) bool {
	const code = "TOOL-EVENT-FIXTURE"
	const verification = "/admin/api/v1/auth/sso/tool-fixture/start"
	const hostID = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	deviceCode := strings.Repeat("d", 64)
	user := map[string]string{"id": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "username": "fixture-reviewer"}
	respond := func(status int, data any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	switch r.URL.Path {
	case "/admin/api/v1/auth/desktop/start":
		var start struct {
			Candidate string `json:"candidate_token"`
			Challenge string `json:"code_challenge"`
		}
		if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&start) != nil || len(start.Candidate) != 64 || len(start.Challenge) != 43 {
			http.Error(w, "invalid device start", http.StatusBadRequest)
			return true
		}
		g.candidate, g.challenge, g.authorized = start.Candidate, start.Challenge, false
		respond(http.StatusCreated, map[string]any{
			"device_code": deviceCode, "user_code": code, "verification_uri": g.origin + verification + "?desktop_code=" + code,
			"expires_at": time.Now().Add(5 * time.Minute), "interval": 5,
		})
	case verification:
		if r.Method != http.MethodGet || r.URL.Query().Get("desktop_code") != code || g.candidate == "" {
			http.Error(w, "invalid authorization", http.StatusBadRequest)
			return true
		}
		g.authorized = true
		w.WriteHeader(http.StatusNoContent)
	case "/admin/api/v1/auth/desktop/poll":
		var poll map[string]string
		if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&poll) != nil || poll["device_code"] != deviceCode {
			http.Error(w, "invalid device poll", http.StatusBadRequest)
			return true
		}
		digest := sha256.Sum256([]byte(poll["code_verifier"]))
		if base64.RawURLEncoding.EncodeToString(digest[:]) != g.challenge {
			http.Error(w, "invalid device proof", http.StatusForbidden)
			return true
		}
		if !g.authorized {
			respond(http.StatusOK, map[string]string{"status": "authorization_pending"})
			return true
		}
		respond(http.StatusOK, map[string]any{"status": "authorized", "host_id": hostID, "user": user})
	default:
		if !strings.HasPrefix(r.URL.Path, "/client/") {
			http.NotFound(w, r)
			return true
		}
		if !g.authorized || r.Header.Get("Authorization") != "Bearer "+g.candidate {
			http.Error(w, "authorization required", http.StatusUnauthorized)
			return true
		}
		switch r.URL.Path {
		case "/client/desktop/v1/bootstrap":
			base := g.origin + "/client/desktop/v1"
			respond(http.StatusOK, map[string]any{
				"user": user, "capabilities_url": g.origin + "/client/models/v1/capabilities",
				"models": map[string]any{
					"source_id": browserActivitySource, "source_kind": "gateway", "label": "Tool gateway fixture", "execution": "desktop",
					"api_base_url": base, "catalog_url": base + "/models", "client_catalog_url": base + "/models",
					"api_access_enabled": true, "configurable": false,
					"defaults": map[string]string{"conversation": browserActivityModel},
				},
			})
		case "/client/models/v1/capabilities":
			source := &provider.SourceCapabilities{Authorized: true, Available: true, Capabilities: map[string]provider.RoleCapability{
				"conversation": {Supported: true, Available: true, Endpoints: []string{"responses"}, ToolEventsVersion: "2"},
			}}
			respond(http.StatusOK, provider.ClientCapabilities{Version: 1, ModelRolesVersion: 3, Sources: map[string]*provider.SourceCapabilities{
				"preset": source, "gateway": {},
			}})
		case "/client/desktop/v1/models":
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"conversation","model_type":"chat"}]}`)
		default:
			return false // The authenticated inference handler owns /responses.
		}
	}
	return true
}

// Keep both answers out of the manager's initial reply and the generated
// briefing. Only the compacted model input can supply them to the next turn.
func streamBrowserBriefing(w http.ResponseWriter, r *http.Request, input json.RawMessage) bool {
	if !strings.Contains(string(input), browserBriefingStart) && !strings.Contains(string(input), browserBriefingFollowup) {
		return false
	}
	var messages []struct{ Content []struct{ Text string } }
	if json.Unmarshal(input, &messages) != nil || len(messages) == 0 {
		return false
	}
	last := messages[len(messages)-1].Content
	if len(last) == 0 {
		return false
	}
	w.Header().Set("Content-Type", "text/event-stream")
	reply := "The two records were reviewed."
	switch last[0].Text {
	case browserBriefingStart:
		release := make(chan struct{})
		close(release)
		streamBrowserChildActivity(w, r, release)
		return true
	case browserBriefingFollowup:
		reply = "The records are unavailable."
		if strings.Contains(string(input), "Answer for record A.") && strings.Contains(string(input), "Answer for record B.") {
			reply = "Both records survived compaction."
		}
	}
	fmt.Fprintf(w, "data: "+`{"type":"response.completed","response":{"id":"paired-fixture","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":%q}]}]}}`+"\n\n", reply)
	return true
}

func streamBrowserChildActivity(w http.ResponseWriter, r *http.Request, release <-chan struct{}) {
	const requestID = "abcdef0123456789abcdef0123456789"
	const agent = "Record reviewer"
	const tool = "Record lookup"
	const mainThought = "Main thought stays on the parent."
	const mainAnswer = "Main answer uses the available evidence."
	const childA, childB = "delegate-a", "delegate-b"
	const toolA, toolB = "lookup-a", "lookup-b"
	w.Header().Set("X-Request-ID", requestID)
	write := func(event map[string]any) {
		body, _ := json.Marshal(event)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event["type"], body)
	}
	indices := map[string]int{}
	activity := func(id, name, parent, status, schema, text string) {
		event := map[string]any{
			"type": "aigateway.tool", "version": "2", "request_id": requestID,
			"call_id": id, "tool_name": name, "kind": "lifecycle", "status": status,
			"event_index": indices[id],
		}
		indices[id]++
		if parent == "" {
			event["agent"] = true
		} else {
			event["parent_call_id"] = parent
		}
		if schema != "" {
			event["kind"], event["schema"], event["data"] = "data", schema, map[string]string{"text": text}
		} else if status == "failed" {
			event["error_code"], event["message"] = "mcp_tool_timeout", "The tool request timed out after 30 seconds."
		}
		write(event)
	}
	write(map[string]any{"type": "response.reasoning_summary_text.delta", "delta": mainThought})
	activity(childA, agent, "", "started", "", "")
	activity(childB, agent, "", "started", "", "")
	activity(childA, agent, "", "running", "agent_reasoning.v2", "Thought for record A.")
	activity(toolA, tool, childA, "started", "", "")
	activity(childB, agent, "", "running", "agent_reasoning.v2", "Thought for record B.")
	activity(toolB, tool, childB, "started", "", "")
	activity(toolB, tool, childB, "completed", "", "")
	activity(childB, agent, "", "running", "agent_output.v2", "Answer for record B.")
	activity(childB, agent, "", "completed", "", "")
	w.(http.Flusher).Flush()
	select {
	case <-release:
	case <-r.Context().Done():
		return
	}
	activity(toolA, tool, childA, "failed", "", "")
	activity(childA, agent, "", "running", "agent_output.v2", "Answer for record A.")
	activity(childA, agent, "", "completed", "", "")
	write(map[string]any{"type": "response.output_text.delta", "delta": mainAnswer})
	write(map[string]any{"type": "response.completed", "response": map[string]any{
		"id": "fixture-child-reply", "status": "completed", "output": []map[string]any{
			{"type": "reasoning", "summary": []map[string]string{{"type": "summary_text", "text": mainThought}}},
			{"type": "message", "role": "assistant", "content": []map[string]string{{"type": "output_text", "text": mainAnswer}}},
		},
	}})
}
