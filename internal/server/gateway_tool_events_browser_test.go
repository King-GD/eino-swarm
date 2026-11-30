package server_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/server"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestGatewayToolEventsBrowserFixture(t *testing.T) {
	address := os.Getenv("ZWAI_TOOL_EVENTS_BROWSER_FIXTURE")
	if address == "" {
		t.Skip("gateway tool event browser fixture not requested")
	}
	host, _, err := net.SplitHostPort(address)
	if err != nil || host != "127.0.0.1" {
		t.Fatal("browser fixture requires a loopback listener")
	}
	assets := os.Getenv("ZWAI_TOOL_EVENTS_ASSETS")
	if assets == "" {
		t.Fatal("browser fixture requires isolated frontend assets")
	}
	const sourceID = "gateway:tool-browser"
	const model = "conversation"
	const requestID = "0123456789abcdef0123456789abcdef"
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Stream     bool
			Model      string
			ToolEvents struct{ Version string } `json:"tool_events"`
			ToolChoice json.RawMessage          `json:"tool_choice"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || r.URL.Path != "/client/desktop/v1/responses" || body.Model != model {
			http.Error(w, "fixture inference request is invalid", http.StatusBadRequest)
			return
		}
		if !body.Stream && string(body.ToolChoice) == `"none"` {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"{\"claims\":[]}"}]}]}`)
			return
		}
		if !body.Stream || body.ToolEvents.Version != "2" {
			http.Error(w, "fixture requires negotiated v2", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("X-Request-ID", requestID)
		send := func(callID, name, status, description string) {
			fmt.Fprintf(w, "event: aigateway.tool\ndata: {\"type\":\"aigateway.tool\",\"version\":\"2\",\"request_id\":%q,\"call_id\":%q,\"tool_name\":%q,\"kind\":\"lifecycle\",\"status\":%q,\"description\":%q}\n\n", requestID, callID, name, status, description)
		}
		send("icp", "mcp_icp_query", "started", "")
		send("company", "mcp_company_search", "started", "")
		send("review", "Record review", "started", "Checking the authorized record")
		fmt.Fprintf(w, `event: aigateway.tool
data: {"type":"aigateway.tool","version":"2","request_id":%q,"call_id":"icp","tool_name":"mcp_icp_query","kind":"data","status":"running","schema":"tool_arguments.v2","default_display":true,"data":{"company":"Sample Industries","limit":20,"region":"Sample Region"}}

`, requestID)
		fmt.Fprintf(w, "event: aigateway.tool\ndata: {\"type\":\"aigateway.tool\",\"version\":\"2\",\"request_id\":%q,\"call_id\":\"company\",\"tool_name\":\"mcp_company_search\",\"kind\":\"data\",\"status\":\"running\",\"schema\":\"tool_arguments.v2\",\"default_display\":true,\"message\":\"Look up Sample Industries\",\"data\":{\"organization\":\"Sample Industries\",\"limit\":9007199254740993}}\n\n", requestID)
		send("company", "mcp_company_search", "completed", "")
		send("review", "Record review", "completed", "")
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		send("icp", "mcp_icp_query", "failed", "")
		fmt.Fprint(w, "event: response.incomplete\ndata: {\"type\":\"response.incomplete\",\"response\":{\"status\":\"incomplete\"}}\n\n")
	}))
	t.Cleanup(gateway.Close)
	t.Cleanup(unblock)
	cfg, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg.Product.Mode, cfg.UI.WelcomeDismissed = config.ProductModeLocal, true
	cfg.Models.Bindings = map[string]map[string]config.ModelRef{config.ProductModeLocal: {"conversation": {ProviderID: sourceID, Model: model}}}
	cfg.Swarm.AutoTitle, cfg.Swarm.ComposerPredictions = false, false
	cfg.Memory.Enabled, cfg.Memory.AutoReview, cfg.Memory.AutoDream = false, false, false
	db, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	pool := provider.New(cfg)
	source, err := provider.NewAccountSource(sourceID, "Tool gateway fixture", gateway.URL+"/client/desktop/v1", "fixture-only-token", provider.Catalog{Names: []string{model}})
	if err != nil {
		t.Fatal(err)
	}
	source.SetCatalogGroup("third_party")
	source.SetModelPolicy(false, map[string]string{"conversation": model})
	source.SetCapabilities(&provider.SourceCapabilities{Authorized: true, Available: true, Capabilities: map[string]provider.RoleCapability{
		"conversation": {Supported: true, Available: true, Endpoints: []string{"responses"}, ToolEventsVersion: "2"},
	}})
	pool.SetLocalAccountSources([]*provider.AccountSource{source})
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	eng := engine.New(cfg, db, pool, logger)
	t.Cleanup(eng.Shutdown)
	app, err := server.New(server.Options{Engine: eng, Logger: logger, Assets: os.DirFS(assets), Mode: server.ModeWeb, Version: "tool-event-fixture"})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/", app.Handler())
	mux.HandleFunc("POST /__fixture/release", func(w http.ResponseWriter, _ *http.Request) {
		unblock()
		w.WriteHeader(http.StatusNoContent)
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
