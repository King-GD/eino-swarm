package engine

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/schema"
)

// A saved visible candidate plus a consumed reasoning_only_final receipt must
// resume verification without another manager generation.
func TestRestoredVisibleFinalCandidateContinuesWithoutAnotherModelRound(t *testing.T) {
	var managers, policies atomic.Int32
	var restoring atomic.Bool
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages   []*schema.Message `json:"messages"`
			Stream     bool              `json:"stream"`
			Tools      []any             `json:"tools"`
			ToolChoice string            `json:"tool_choice"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			http.Error(w, "invalid fixture request", http.StatusBadRequest)
			return
		}
		if len(req.Messages) == 0 || req.Messages[0] == nil {
			t.Error("missing model messages")
			http.Error(w, "missing model messages", http.StatusBadRequest)
			return
		}
		if req.Messages[0].Content == scheduleAnswerPrompt {
			if req.Stream || len(req.Tools) != 0 || len(req.Messages) != 2 || req.ToolChoice != "none" ||
				req.Messages[0].Role != schema.System || req.Messages[1] == nil || req.Messages[1].Role != schema.User {
				t.Errorf("classifier left the tool-free protocol")
				http.Error(w, "invalid classifier protocol", http.StatusBadRequest)
				return
			}
			var candidate struct {
				Messages      []string `json:"messages"`
				Now           string   `json:"now"`
				QuoteProtocol string   `json:"quote_protocol"`
			}
			dec := json.NewDecoder(strings.NewReader(req.Messages[1].Content))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&candidate); err != nil || dec.Decode(new(any)) != io.EOF ||
				len(candidate.Messages) != 1 || candidate.Messages[0] != timingFixtureAnswer ||
				candidate.QuoteProtocol != scheduleAnswerLiteralQuoteProtocol {
				t.Errorf("unexpected literal classifier candidate: %+v, %v", candidate, err)
				http.Error(w, "unknown classifier candidate", http.StatusBadRequest)
				return
			}
			if _, err := time.Parse(time.RFC3339, candidate.Now); err != nil {
				http.Error(w, "invalid classifier time", http.StatusBadRequest)
				return
			}
			n := policies.Add(1)
			if !restoring.Load() && n == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			writeContextFlowReply(w, false, map[string]any{"content": `{"claims":[]}`}, "stop")
			return
		}
		if restoring.Load() {
			t.Errorf("restore after reasoning_only_final made another manager request")
			http.Error(w, "unexpected manager request after restore", http.StatusBadRequest)
			return
		}
		managers.Add(1)
		writeContextFlowReply(w, req.Stream, map[string]any{"content": timingFixtureAnswer}, "stop")
	}))
	t.Cleanup(endpoint.Close)

	e := newTestEngine(t)
	e.cfg.Swarm.AutoTitle = false
	e.cfg.Memory.AutoReview = false
	e.cfg.Models.Providers[0].BaseURL = endpoint.URL
	e.cfg.Models.Providers[0].APIKey = ""
	e.cfg.Models.Providers[0].Model = "offline-visible-final-restore"
	e.cfg.Models.Providers[0].FirstByteTimeoutSeconds = 40
	e.cfg.Models.Providers[0].TimeoutSeconds = 1
	e.pool = provider.New(e.cfg)

	th, err := e.CreateThread("saved visible candidate", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := e.StartTurn(th.ID, "Inspect the current state.")
	if err != nil {
		t.Fatal(err)
	}
	var original *store.PendingScheduleAnswer
	var payload *pendingScheduleAnswer
	waitRestartState(t, func() bool {
		var failure *scheduleAnswerError
		original, payload, failure = e.restorePendingScheduleAnswer(turn)
		return failure == nil && original != nil && original.Attempts == 1 && original.State == "pending"
	})
	if managers.Load() != 1 || policies.Load() != 1 || payload == nil || len(payload.Events) != 1 {
		t.Fatalf("fixture did not park a pending answer: managers=%d policies=%d payload=%+v", managers.Load(), policies.Load(), payload)
	}
	messageID := payload.Events[0].MessageID
	if err := e.store.AppendEvent(&store.Event{
		ThreadID: th.ID, TurnID: turn.ID, Kind: KindModelRetry, AgentID: "manager",
		Text: `{"attempt":1,"cap":1,"reason":"reasoning_only_final"}`,
	}); err != nil {
		t.Fatal(err)
	}

	next := coldRestartReplayEngine(t, e)
	// A resumed turn can start an optional session briefing after publishing.
	// Keep the strict model-request assertion focused on manager recovery.
	next.sessions.stop()
	restoring.Store(true)
	if count, err := next.ResumeOrphanedTurns(); err != nil || count != 1 {
		t.Fatalf("saved candidate was not restored: count=%d err=%v", count, err)
	}
	got := waitPendingRecoveryTurn(t, next, turn.ID)
	if got.Status != store.TurnDone || got.Final != timingFixtureAnswer || managers.Load() != 1 || policies.Load() != 2 {
		t.Fatalf("restore replayed the manager or lost verification: turn=%+v managers=%d policies=%d", got, managers.Load(), policies.Load())
	}
	row, err := next.store.GetPendingScheduleAnswer(original.ID)
	if err != nil || row.State != "accepted" {
		t.Fatalf("saved candidate was not accepted: %+v %v", row, err)
	}
	assertOneRecoveredAnswer(t, next, turn, messageID)
	events, err := next.store.ListTurnEvents(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	repairs := 0
	for _, event := range events {
		var body struct{ Reason string }
		if event.Kind == KindModelRetry && json.Unmarshal([]byte(event.Text), &body) == nil && body.Reason == visibleFinalRetryReason {
			repairs++
		}
	}
	if repairs != 1 {
		t.Fatalf("restore minted another visible-final receipt: count=%d", repairs)
	}
}
