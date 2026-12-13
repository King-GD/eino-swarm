package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/schema"
)

// Startup must expose a failed parked recovery without inventing execution,
// losing its durable checkpoint, or taking ownership of the next manager turn.
func TestNewReportsParkedRecoveryFailureWithoutClaimingWorkResumed(t *testing.T) {
	for _, test := range []struct {
		name, providerID, reason string
		timeoutFailures          int
	}{
		{name: "removed provider", providerID: "removed-provider", reason: "unknown provider"},
		{name: "exhausted watchdog", reason: "automatic recovery is exhausted", timeoutFailures: swarm.MaxConsecutiveWorkerTimeouts},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, name := range []string{"OPENAI_BASE_URL", "OPENAI_API_KEY", "OPENAI_MODEL", "ZWAI_MODEL_BASE_URL", "ZWAI_MODEL_API_KEY", "ZWAI_MODEL_NAME"} {
				t.Setenv(name, "")
			}
			dir := t.TempDir()
			cfg, err := config.Load(dir)
			if err != nil {
				t.Fatal(err)
			}
			cfg.Memory.Enabled, cfg.Memory.AutoReview = false, false
			cfg.Swarm.AutoTitle = false
			cfg.Swarm.Graph = false
			if err := cfg.Save(); err != nil {
				t.Fatal(err)
			}
			st, err := store.Open(cfg.DBPath())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = st.Close() })
			th := &store.Thread{Title: "parked recovery", ProviderID: cfg.Models.Default}
			if err := st.CreateThread(th); err != nil {
				t.Fatal(err)
			}
			turn := &store.Turn{ThreadID: th.ID, ProviderID: th.ProviderID, UserText: "continue assigned work"}
			if test.providerID != "" {
				turn.ProviderID = test.providerID
			}
			if err := st.CreateTurn(turn); err != nil {
				t.Fatal(err)
			}
			if err := st.FinishTurn(turn.ID, store.TurnDone, "waiting for the next check", ""); err != nil {
				t.Fatal(err)
			}
			wake := &store.Schedule{Kind: store.ScheduleThread, ThreadID: th.ID, Title: "Future check", Prompt: "check progress",
				EveryS: 3600, NextRunAt: time.Now().UTC().Add(time.Hour), CreatedBy: store.ScheduleCreatedManager}
			if err := st.CreateSchedule(wake); err != nil {
				t.Fatal(err)
			}
			body, err := json.Marshal(map[string]any{"version": 1, "workers": []swarm.WorkerCheckpoint{{
				ID: "worker-7", Role: "verifier", Instruction: "Inspect assigned work.", Task: "continue assigned work",
				History: []*schema.Message{schema.UserMessage("continue assigned work")}, TimeoutFailures: test.timeoutFailures,
			}}})
			if err != nil {
				t.Fatal(err)
			}
			if err := st.AppendEvent(&store.Event{ThreadID: th.ID, TurnID: turn.ID, Kind: engine.KindRestartCheckpoint,
				AgentID: swarm.DefaultManagerID, Text: string(body)}); err != nil {
				t.Fatal(err)
			}
			before, err := st.ListTurnEvents(turn.ID)
			if err != nil {
				t.Fatal(err)
			}
			if err := st.Close(); err != nil {
				t.Fatal(err)
			}

			// A real file keeps concurrent log writes safe without a test-only
			// logger hook or a pipe that startup could fill and block on.
			logFile, err := os.CreateTemp(t.TempDir(), "startup-*.log")
			if err != nil {
				t.Fatal(err)
			}
			previousStderr := os.Stderr
			os.Stderr = logFile
			t.Cleanup(func() {
				os.Stderr = previousStderr
				_ = logFile.Close()
			})
			a, err := New(Options{DataDir: dir, Addr: "127.0.0.1:0", Mock: true, NoAssets: true})
			if err != nil {
				t.Fatalf("a parked-worker failure prevented startup: %v", err)
			}
			t.Cleanup(func() { a.Shutdown(context.Background()) })
			// Join the scheduler's startup pass before measuring ownership from
			// recovery. Its future wake stays durable in the fixture.
			a.Engine.StopScheduler()
			logs, err := os.ReadFile(logFile.Name())
			if err != nil {
				t.Fatal(err)
			}
			warned := false
			for _, line := range strings.Split(string(logs), "\n") {
				if !strings.Contains(line, " thread="+th.ID+" ") {
					continue
				}
				if strings.Contains(line, `msg="engine conversation restoration"`) &&
					strings.Contains(line, " phase=restored ") {
					t.Fatalf("failed recovery claimed success: %s", line)
				}
				if strings.Contains(line, " level=WARN ") && strings.Contains(line, " err=") &&
					strings.Contains(line, test.reason) {
					warned = true
				}
			}
			if !warned {
				t.Fatalf("startup did not warn for conversation %s with cause %q: %s", th.ID, test.reason, logs)
			}
			if status := a.Engine.Status(th.ID); status.Running || status.Workers != 0 || !status.Waiting || a.Engine.ActiveWork() != 0 {
				t.Fatalf("failed recovery claimed live work or lost the future wake: %+v", status)
			}
			if turns, err := a.Store.ListTurns(th.ID); err != nil || len(turns) != 1 || turns[0].Status != store.TurnDone || turns[0].Final != "waiting for the next check" || turns[0].Error != "" {
				t.Fatalf("failed worker recovery changed the manager lifecycle: %+v, %v", turns, err)
			}
			if after, err := a.Store.GetSchedule(wake.ID); err != nil || !reflect.DeepEqual(after, wake) {
				t.Fatalf("failed recovery changed the future wake: before=%+v after=%+v error=%v", wake, after, err)
			}
			if runs, err := a.Store.ListRuns(wake.ID); err != nil || len(runs) != 0 {
				t.Fatalf("failed recovery fired the future wake: %+v, %v", runs, err)
			}
			events, err := a.Store.ListTurnEvents(turn.ID)
			if err != nil {
				t.Fatal(err)
			}
			lifecycle := make([]store.Event, 0, len(events))
			diagnostics := 0
			for _, event := range events {
				if event.Kind != "engine_restore" {
					lifecycle = append(lifecycle, event)
					continue
				}
				diagnostics++
				var diagnostic struct {
					Phase    string `json:"phase"`
					Category string `json:"error_category"`
				}
				if err := json.Unmarshal([]byte(event.Text), &diagnostic); err != nil {
					t.Fatal(err)
				}
				if event.ThreadID != th.ID || event.TurnID != turn.ID || event.AgentID != swarm.DefaultManagerID || diagnostic.Phase != "failed" || diagnostic.Category != "restore_error" {
					t.Fatalf("recovery failure diagnostic misreported its cause or owner: %+v %s", event, event.Text)
				}
			}
			if diagnostics != 1 || !reflect.DeepEqual(lifecycle, before) {
				t.Fatalf("failed recovery fabricated lifecycle events or lost its checkpoint: %+v", events)
			}
			metaResponse := httptest.NewRecorder()
			a.Server.Handler().ServeHTTP(metaResponse, httptest.NewRequest(http.MethodGet, "/api/meta", nil))
			var meta struct {
				Startup string `json:"startup"`
				Restore struct {
					Failed int `json:"failed"`
				} `json:"restore"`
			}
			if err := json.Unmarshal(metaResponse.Body.Bytes(), &meta); err != nil {
				t.Fatal(err)
			}
			if metaResponse.Code != http.StatusOK || meta.Startup != "ready" || meta.Restore.Failed != 1 || a.Engine.ActiveWork() != 0 {
				t.Fatalf("partial recovery failure disabled the engine or hid the failure: %d %s", metaResponse.Code, metaResponse.Body.String())
			}
			if calls, err := a.Store.ListLLMCalls(turn.ID); err != nil || len(calls) != 0 {
				t.Fatalf("failed recovery executed a model call: %+v, %v", calls, err)
			}
			if _, err := os.Stat(filepath.Join(a.Engine.WorkspaceDir(th.ID), "notes", "verifier.md")); !os.IsNotExist(err) {
				t.Fatalf("failed recovery produced worker output: %v", err)
			}
			response := httptest.NewRecorder()
			a.Server.Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/threads/"+th.ID, nil))
			if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), th.ID) {
				t.Fatalf("startup left the saved conversation inaccessible: %d %s", response.Code, response.Body.String())
			}
			a.Shutdown(context.Background())
			if _, err := a.Store.ListTurns(th.ID); err == nil {
				t.Fatal("shutdown left the recovered application's database open")
			}
		})
	}
}
