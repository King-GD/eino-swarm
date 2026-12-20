package remote

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/LubyRuffy/eino-swarm/internal/timing/timingtest"
)

// Lose discovery while a tool request is in flight. Both the periodic read
// and the first on-demand renewal fail before connectivity returns.
func TestGatewayTurnRenewsDiscoveryAfterSettledTool(t *testing.T) {
	for _, tc := range []struct {
		name, status   string
		reads, streams int32
	}{
		{"restored", store.TurnDone, 4, 2},
		{"revoked", store.TurnError, 4, 1},
		{"stop", store.TurnCancelled, 3, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newAccountGateway(t)
			var bootstraps, streams atomic.Int32
			boot := g.bootstrap
			g.bootstrap = func(w http.ResponseWriter, r *http.Request) {
				switch n := bootstraps.Add(1); n {
				case 2:
					// A truncated HTTP body is a transport failure even with status 200.
					w.Header().Set("Content-Length", "20")
					fmt.Fprint(w, "{")
				case 3:
					w.WriteHeader(http.StatusServiceUnavailable)
				default:
					if n >= 4 && tc.status == store.TurnError {
						w.WriteHeader(http.StatusForbidden)
						return
					}
					boot(w, r)
				}
			}
			clock := timingtest.New(time.Now())
			account, pool, cfg := accountModelsFixtureWithClock(t, g, clock)
			if err := cfg.Update(func(c *config.Config) error {
				c.Product.Mode = config.ProductModeFOFA
				c.Swarm.AutoTitle = false
				c.Memory.Enabled = false
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			g.extra = func(w http.ResponseWriter, r *http.Request) bool {
				if r.URL.Path != "/client/desktop/v1/responses" {
					return false
				}
				var req struct {
					Model  string
					Stream bool
					Input  json.RawMessage
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Model != "server-model" || r.Header.Get("Authorization") != "Bearer "+accountModelsToken {
					t.Errorf("unexpected model binding: model=%s err=%v", req.Model, err)
					w.WriteHeader(http.StatusBadRequest)
					return true
				}
				if !req.Stream {
					fmt.Fprint(w, `{"id":"claims","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"{\"claims\":[]}"}]}]}`)
					return true
				}
				w.Header().Set("Content-Type", "text/event-stream")
				switch streams.Add(1) {
				case 1:
					if err := pool.RefreshCapabilities(r.Context()); err != nil || pool.FeatureAvailable(accountModelsSourceID, "conversation") {
						t.Errorf("discovery did not suspend admission: %v", err)
					}
					fmt.Fprint(w, `data: {"type":"response.completed","response":{"id":"resp_action","status":"completed","output":[{"type":"function_call","call_id":"save","name":"write","arguments":"{\"file_path\":\"receipt.txt\",\"content\":\"verified\"}"}]}}`+"\n\n")
				case 2:
					if bootstraps.Load() != 4 || strings.Count(string(req.Input), `"type":"function_call_output"`) != 1 || !strings.Contains(string(req.Input), `"call_id":"save"`) {
						t.Errorf("continuation sent without renewed discovery and exactly one result: reads=%d", bootstraps.Load())
					}
					fmt.Fprint(w, `data: {"type":"response.completed","response":{"id":"resp_done","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Saved."}]}]}}`+"\n\n")
				default:
					t.Error("unexpected model replay")
					w.WriteHeader(http.StatusBadRequest)
				}
				return true
			}
			account.Start()
			t.Cleanup(account.Stop)
			waitFor(t, func() bool { return account.State().State == AccountReady }, "initial catalog")
			st, err := store.Open(cfg.DBPath())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = st.Close() })
			e := engine.New(cfg, st, pool, account.log)
			t.Cleanup(e.Shutdown)
			th, err := e.CreateThread("Receipt", accountModelsSourceID, "")
			if err != nil {
				t.Fatal(err)
			}
			turn, err := e.StartTurn(th.ID, "Save a receipt.")
			if err != nil {
				t.Fatal(err)
			}
			current := func() *store.Turn {
				saved, err := st.GetTurn(turn.ID)
				if err != nil {
					t.Fatal(err)
				}
				return saved
			}
			waitFor(t, func() bool {
				if saved := current(); saved.Status != store.TurnRunning {
					t.Fatalf("turn ended before recovery: %s %q, reads=%d streams=%d", saved.Status, saved.Error, bootstraps.Load(), streams.Load())
				}
				return len(clock.Scheduled()) > 0
			}, "discovery retry")
			if bootstraps.Load() != 3 || streams.Load() != 1 {
				t.Fatal("missing discovery wait before the second model request")
			}
			if tc.status == store.TurnCancelled {
				if err := e.Interrupt(th.ID); err != nil {
					t.Fatal(err)
				}
			} else if !clock.AdvanceNext() {
				t.Fatal("missing live discovery timer")
			}
			waitFor(t, func() bool { return current().Status != store.TurnRunning }, "continued turn")
			saved := current()
			if saved.Status != tc.status || streams.Load() != tc.streams || bootstraps.Load() != tc.reads || clock.AdvanceNext() {
				t.Fatalf("status=%s final=%q err=%q streams=%d reads=%d", saved.Status, saved.Final, saved.Error, streams.Load(), bootstraps.Load())
			}
			if tc.status == store.TurnDone && saved.Final != "Saved." || tc.status != store.TurnDone && saved.Final != "" {
				t.Fatalf("unexpected final %q", saved.Final)
			}
			events, err := st.ListTurnEvents(turn.ID)
			if err != nil {
				t.Fatal(err)
			}
			results := 0
			for _, event := range events {
				if event.Kind == engine.KindModelRetry {
					t.Error("discovery spent a model retry")
				}
				if event.Kind == swarm.NotifyToolResult.String() && event.ToolCallID == "save" {
					results++
				}
			}
			data, err := os.ReadFile(filepath.Join(e.WorkspaceDir(th.ID), "receipt.txt"))
			if err != nil || string(data) != "verified" || results != 1 {
				t.Fatalf("artifact=%q err=%v receipts=%d", data, err, results)
			}
		})
	}
}
