package remote

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/LubyRuffy/eino-swarm/internal/timing/timingtest"
)

// A failed catalog read during the first origin cooldown must not consume the
// scheduled check's model retries or replace their transport failure.
func TestScheduledGatewayRetrySurvivesCatalogFailureDuringCooldown(t *testing.T) {
	g := newAccountGateway(t)
	var modelRequests, catalogReads atomic.Int32
	var breakCatalog atomic.Bool
	catalog := g.catalog
	g.catalog = func(w http.ResponseWriter, r *http.Request) {
		catalogReads.Add(1)
		if breakCatalog.Load() {
			w.Header().Set("Content-Length", "20")
			_, _ = io.WriteString(w, "{")
			return
		}
		catalog(w, r)
	}
	g.extra = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/client/desktop/v1/responses" {
			return false
		}
		var body struct {
			Model  string `json:"model"`
			Stream bool   `json:"stream"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !body.Stream || body.Model != "server-model" ||
			r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer "+accountModelsToken {
			t.Errorf("unexpected Gateway model request: %s %s body=%+v err=%v", r.Method, r.URL.Path, body, err)
			w.WriteHeader(http.StatusBadRequest)
			return true
		}
		n := modelRequests.Add(1)
		if n > 1 && catalogReads.Load() != 3 {
			t.Error("retry reached Gateway without the one fresh discovery")
		}
		w.Header().Set("X-Request-ID", fmt.Sprintf("%032x", n))
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Content-Length", "1000")
		_, _ = io.WriteString(w, "data: "+`{"type":"response.reasoning_summary_text.delta","delta":"Checking."}`+"\n\n")
		w.(http.Flusher).Flush()
		return true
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
	account.Start()
	t.Cleanup(account.Stop)
	waitFor(t, func() bool { return account.State().State == AccountReady }, "initial Gateway catalog")
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	e := engine.New(cfg, st, pool, account.log)
	t.Cleanup(e.Shutdown)
	th, err := e.CreateThread("Scheduled inspection", accountModelsSourceID, "")
	if err != nil {
		t.Fatal(err)
	}
	schedule, err := e.CreateSchedule(engine.ScheduleInput{Kind: store.ScheduleThread, ThreadID: th.ID,
		Title: "Periodic inspection", Prompt: "Inspect the current state.", EveryS: 3600, CreatedBy: store.ScheduleCreatedHuman})
	if err != nil {
		t.Fatal(err)
	}
	if schedule.TitleAuto {
		t.Fatal("the lifecycle fixture must not start a background namer")
	}
	turn, err := e.RunScheduleNow(schedule.ID)
	if err != nil {
		t.Fatal(err)
	}

	for i, delay := range []time.Duration{config.DefaultModelBackoffInitial, 2 * config.DefaultModelBackoffInitial} {
		waitFor(t, func() bool {
			current, err := st.GetTurn(turn.ID)
			if err != nil {
				t.Fatal(err)
			}
			if current.Status != store.TurnRunning {
				t.Fatalf("turn ended before cooldown %d: requests=%d catalog reads=%d error=%q",
					i+1, modelRequests.Load(), catalogReads.Load(), current.Error)
			}
			return len(clock.Scheduled()) > i
		}, "model retry cooldown")
		if got := clock.Scheduled()[i]; got != delay || modelRequests.Load() != int32(i+1) {
			t.Fatalf("cooldown %d: delay=%v requests=%d", i+1, got, modelRequests.Load())
		}
		if i == 0 {
			breakCatalog.Store(true)
			state := account.Refresh(t.Context())
			if state.State != AccountReady || pool.FeatureAvailable(accountModelsSourceID, "conversation") || catalogReads.Load() != 2 {
				t.Fatalf("catalog failure did not interrupt the still-signed-in account: state=%+v reads=%d", state, catalogReads.Load())
			}
			breakCatalog.Store(false)
		}
		if !clock.AdvanceNext() {
			t.Fatal("the recorded cooldown had no active timer")
		}
	}
	var finished *store.Turn
	var run *store.ScheduleRun
	waitFor(t, func() bool {
		finished, err = st.GetTurn(turn.ID)
		if err != nil {
			t.Fatal(err)
		}
		run, err = st.GetRun(turn.ScheduleRunID)
		if err != nil {
			t.Fatal(err)
		}
		return finished.Status != store.TurnRunning && run.Status != store.ScheduleRunRunning
	}, "durable scheduled turn and run results")
	const wantError = "the connection to the model service dropped"
	if finished.Status != store.TurnError || finished.Error != wantError || modelRequests.Load() != 3 {
		t.Fatalf("scheduled turn=%+v requests=%d", finished, modelRequests.Load())
	}
	if run.Status != store.ScheduleRunError || run.Summary != wantError {
		t.Fatalf("scheduled run lost the transport failure: %+v", run)
	}
	events, err := st.ListTurnEvents(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	retries := 0
	for _, event := range events {
		if event.Kind == engine.KindModelRetry {
			retries++
			want := fmt.Sprintf(`{"attempt":%d,"cap":2,"reason":"model_transport"}`, retries)
			if event.Text != want {
				t.Errorf("retry=%s, want %s", event.Text, want)
			}
		}
	}
	if retries != 2 || catalogReads.Load() != 3 {
		t.Fatalf("model retries=%d catalog reads=%d", retries, catalogReads.Load())
	}
	calls, err := st.ListLLMCalls(turn.ID)
	if err != nil || len(calls) != 3 {
		t.Fatalf("model call receipts=%+v err=%v", calls, err)
	}
	for i, call := range calls {
		if want := fmt.Sprintf("unexpected EOF request_id=%032x ", i+1); !strings.HasPrefix(call.Err, want) {
			t.Errorf("trace lost the wire cause or request identity: %q, want prefix %q", call.Err, want)
		}
	}
}
