package remote

import (
	"encoding/json"
	"fmt"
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

func TestPhoneRetriesTheFailedTurnOverPairlink(t *testing.T) {
	const original = "Inspect the latest observation."
	const answer = "The observation is confirmed."
	var calls atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			http.NotFound(w, r)
			return
		}
		var req struct {
			Stream   bool
			Messages []struct{ Role, Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if !req.Stream {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"{\"claims\":[]}"}}]}`)
			return
		}
		users := 0
		for _, m := range req.Messages {
			if m.Role == "user" && strings.Contains(m.Content, original) {
				users++
			}
		}
		if users != 1 {
			t.Errorf("original model input appeared %d times", users)
		}
		if calls.Add(1) == 1 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"error":{"message":"fixture failure","type":"invalid_request_error"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":%q},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", answer)
	}))
	t.Cleanup(model.Close)
	cfg, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg.Models.Default = "retry-fixture"
	cfg.Models.Providers = []config.Provider{{ID: "retry-fixture", BaseURL: model.URL, Model: "fixture"}}
	cfg.Swarm.AutoTitle, cfg.Swarm.ComposerPredictions = false, false
	cfg.Memory.Enabled, cfg.Memory.AutoReview = false, false
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	e := engine.New(cfg, st, provider.New(cfg), slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(e.Shutdown)
	th, err := e.CreateThread("Phone retry", "", "")
	if err != nil {
		t.Fatal(err)
	}
	relay := newFollowupRelay(t, e)
	watch := Request{ID: "watch", Op: OpWatch, ThreadID: th.ID, IncludeDetail: true}
	if got := relay.rpc(t, watch); !got.OK || got.Status == nil || got.Status.RetryableTurnID != "" {
		t.Fatalf("initial watch: %+v", got)
	}
	if got := relay.rpc(t, Request{ID: "send", Op: OpSend, ThreadID: th.ID, Text: original}); !got.OK {
		t.Fatalf("send: %+v", got)
	}
	user := relay.userEvent(t, original)
	event := func(kind string) Response {
		t.Helper()
		deadline := time.After(5 * time.Second)
		scanned := 0
		for {
			for _, got := range relay.seen[scanned:] {
				if got.Event != nil && got.Event.TurnID == user.TurnID && got.Event.Kind == kind {
					return got
				}
			}
			scanned = len(relay.seen)
			relay.receive(t, deadline)
		}
	}
	fail := event("error")
	if fail.Status == nil || fail.Status.RetryableTurnID != user.TurnID || !strings.Contains(fail.Event.Err, "fixture failure") {
		t.Fatalf("phone did not receive retry eligibility with the live failure: %+v", fail)
	}
	waitStatus := func(status string) {
		t.Helper()
		for limit := time.Now().Add(5 * time.Second); time.Now().Before(limit); time.Sleep(time.Millisecond) {
			turn, err := st.GetTurn(user.TurnID)
			if err == nil && turn.Status == status {
				return
			}
		}
		t.Fatalf("turn did not reach %s", status)
	}
	waitStatus(store.TurnError)
	read := Request{ID: "read-error", Op: OpRead, ThreadID: th.ID, CompletedSeq: fail.Event.Seq}
	if got := relay.rpc(t, read); !got.OK || got.Detail == nil || got.Detail.RetryableTurnID != user.TurnID {
		t.Fatalf("read did not recover retry eligibility: %+v", got)
	}
	watch.ID = "reopen"
	if got := relay.rpc(t, watch); !got.OK || got.Status == nil || got.Status.RetryableTurnID != user.TurnID {
		t.Fatalf("reopened failed turn: %+v", got)
	}
	retry := Request{ID: "missing-turn", Op: OpRetryFailed, ThreadID: th.ID}
	if got := relay.rpc(t, retry); got.OK || got.Code != "bad_request" {
		t.Fatalf("missing expected turn: %+v", got)
	}
	retry.ID, retry.ExpectedTurn = "wrong-turn", "earlier-turn"
	if got := relay.rpc(t, retry); got.OK || got.Code != "no_failed_turn" {
		t.Fatalf("wrong turn: %+v", got)
	}
	retry.ID, retry.ExpectedTurn = "retry", user.TurnID
	if got := relay.rpc(t, retry); !got.OK || got.TurnID != user.TurnID {
		t.Fatalf("retry did not reopen the same turn: %+v", got)
	}
	if continued := event(engine.KindFailureContinued); continued.Event.Seq <= fail.Event.Seq {
		t.Fatalf("continuation did not follow its failure: %+v", continued)
	}
	event("done")
	waitStatus(store.TurnDone)
	read.ID = "late-read"
	if got := relay.rpc(t, read); !got.OK || got.Detail == nil || got.Detail.RetryableTurnID != "" {
		t.Fatalf("old read revived a completed retry: %+v", got)
	}
	retry.ID = "duplicate-retry"
	if got := relay.rpc(t, retry); got.OK || got.Code != "no_failed_turn" {
		t.Fatalf("completed turn was retried: %+v", got)
	}
	watch.ID = "reopen-completed"
	if got := relay.rpc(t, watch); !got.OK || got.Status == nil || got.Status.RetryableTurnID != "" {
		t.Fatalf("reopened completed turn: %+v", got)
	}
	turns, err := st.ListTurns(th.ID)
	if err != nil || len(turns) != 1 || turns[0].Final != answer || calls.Load() != 2 {
		t.Fatalf("retry changed the turn or sent extra model requests: %+v, calls=%d, err=%v", turns, calls.Load(), err)
	}
}

// A stale phone action goes straight to the same admission check even
// if a later visible user event would otherwise qualify this turn.
func TestPhoneRetryCannotReissueAnImplementationAsAHumanTurn(t *testing.T) {
	e := testEngine(t)
	th, err := e.CreateThread("Retry identity", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := &store.Turn{ThreadID: th.ID, UserText: engine.PlanImplementText()}
	st := e.Store()
	if err := st.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	if err := st.AppendMessages(th.ID, turn.ID, []store.Message{{Role: "user", Content: turn.UserText, Source: "plan"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.AppendEvent(&store.Event{ThreadID: th.ID, TurnID: turn.ID, Kind: engine.KindUser, Text: "Later input."}); err != nil {
		t.Fatal(err)
	}
	if err := st.FinishTurn(turn.ID, store.TurnError, "", "original failure"); err != nil {
		t.Fatal(err)
	}
	relay := newFollowupRelay(t, e)
	if got := relay.rpc(t, Request{ID: "watch", Op: OpWatch, ThreadID: th.ID, IncludeDetail: true}); !got.OK || got.Status == nil || got.Status.RetryableTurnID != "" {
		t.Errorf("implementation retry advertised: %+v", got.Status)
	}
	if got := relay.rpc(t, Request{ID: "retry", Op: OpRetryFailed, ThreadID: th.ID, ExpectedTurn: turn.ID}); got.OK || got.Code != "no_failed_turn" {
		t.Fatalf("implementation retried: ok=%t code=%s", got.OK, got.Code)
	}
	if saved, err := st.GetTurn(turn.ID); err != nil || saved.Status != store.TurnError || saved.Error != "original failure" {
		t.Fatal("reopened failure", err)
	}
}
