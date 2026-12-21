package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// A rejected policy request may echo its entire private input. Even a 503
// mentioning 403 in that body must follow the actual transport status.
func TestScheduleAnswerHTTPForbiddenAndTransientDeferral(t *testing.T) {
	for _, tc := range []struct {
		name     string
		statuses []int
		body     string
		waits    []time.Duration
	}{
		{"security guard", []int{403}, "guard", nil},
		{"forbidden", []int{403}, "json", nil},
		{"empty", []int{403}, "", nil},
		{"html", []int{403}, "html", nil},
		{"transient then forbidden", []int{503, 403}, "json", []time.Duration{5 * time.Second}},
		{"transient", []int{503, 503, 503}, "json", []time.Duration{5 * time.Second, 10 * time.Second}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const secret = "private-policy-echo"
			e, managers, checks := newScheduleAnswerTimingFixture(t, 5, 5, func(w http.ResponseWriter, r *http.Request, n int32) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.statuses[min(int(n), len(tc.statuses))-1])
				switch tc.body {
				case "guard":
					_, _ = w.Write([]byte(`{"error":{"message":"Request blocked by the integration security guard."}}`))
				case "json":
					_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"message": "403 Forbidden " + secret + " " + timingFixtureAnswer + " " + scheduleAnswerPrompt}})
				case "html":
					_, _ = w.Write([]byte("<html>" + secret + "</html>"))
				}
			})
			useEngineBackoffClock(t, e)
			th, err := e.CreateThread("private review", "", "")
			if err != nil {
				t.Fatal(err)
			}
			turn, err := e.StartTurn(th.ID, "Inspect the current state.")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = e.Interrupt(th.ID) }()
			attempts := len(tc.statuses)
			blocked := tc.statuses[attempts-1] == http.StatusForbidden
			waitRestartState(t, func() bool {
				if blocked {
					return !e.Status(th.ID).Running
				}
				events, _ := e.store.ListTurnEvents(turn.ID)
				return slices.ContainsFunc(events, func(ev store.Event) bool { return ev.Kind == KindMaxIterations }) || !e.Status(th.ID).Running
			})
			if blocked {
				got := waitForTurn(t, e, turn.ID)
				if got.Status != store.TurnError || got.Error != modelRequestBlocked || got.Final != "" || e.Status(th.ID).AwaitingContinue || managers.Load() != 1 || int(checks.Load()) != attempts {
					t.Fatalf("blocked turn=%+v manager=%d policy=%d want=%d status=%+v", got, managers.Load(), checks.Load(), attempts, e.Status(th.ID))
				}
			} else if !e.Status(th.ID).AwaitingContinue || managers.Load() != 1 || int(checks.Load()) != attempts {
				t.Fatalf("manager=%d policy=%d want=%d status=%+v", managers.Load(), checks.Load(), attempts, e.Status(th.ID))
			}
			assertFixtureBackoffWaits(t, e, tc.waits...)
			rows, err := e.store.ListPendingScheduleAnswers(turn.ID)
			if err != nil || len(rows) != 1 || rows[0].Attempts != attempts {
				t.Fatalf("private deferral missing: %v", err)
			}
			if blocked {
				if rows[0].State != "rejected" || rows[0].Payload != "" {
					t.Fatalf("blocked terminal turn retained draft: %+v", rows[0])
				}
			} else if rows[0].State != "deferred" || !strings.Contains(rows[0].Payload, timingFixtureAnswer) {
				t.Fatalf("private deferral missing: %v", err)
			}
			detail, last := "unavailable", "classification_unavailable"
			if blocked {
				detail, last = "forbidden", "classification_blocked"
				if tc.body == "guard" {
					detail = "security_guard"
				}
				if !rows[0].RetryAt.IsZero() || rows[0].ClassificationFailures != 0 || rows[0].ClassificationInvalids != 0 {
					t.Error("forbidden left a retry or a consecutive failure budget")
				}
			} else if rows[0].ClassificationFailures != attempts {
				t.Error("lost request failure count")
			}
			events, err := e.store.ListTurnEvents(turn.ID)
			if err != nil {
				t.Fatal(err)
			}
			calls, err := e.store.ListLLMCalls(turn.ID)
			if err != nil {
				t.Fatal(err)
			}
			trace, _ := json.Marshal([]any{events, calls})
			for _, s := range []string{timingFixtureAnswer, secret, "## Schedule answer claims"} {
				if strings.Contains(string(trace), s) || strings.Contains(replayDump(t, e, th.ID), s) {
					t.Error("private classifier input leaked through Trace or replay")
				}
			}
			policy := 0
			for _, call := range calls {
				if call.AgentID == scheduleAnswerAgentID {
					if policy >= attempts || !strings.Contains(call.Err, http.StatusText(tc.statuses[policy])) {
						t.Errorf("missing safe HTTP error at %d", policy)
					}
					policy++
				}
			}
			backoffs, pauses := 0, 0
			for _, ev := range events {
				if ev.Kind != KindModelBackoff && ev.Kind != KindMaxIterations {
					continue
				}
				var body struct {
					Reason, Code, Detail string
					Attempt              int
					WaitMS               *int64 `json:"wait_ms"`
					CandidateID          string `json:"candidate_id"`
					Last                 struct {
						Code       string
						HTTPStatus int `json:"http_status"`
					} `json:"last_failure"`
				}
				if err := json.Unmarshal([]byte(ev.Text), &body); err != nil {
					t.Fatal(err)
				}
				if ev.Kind == KindMaxIterations {
					pauses++
					if body.Reason != "classification_deferred" || body.Detail != detail {
						t.Errorf("missing pause reason: %s", ev.Text)
					}
					continue
				}
				backoffs++
				if ev.AgentID != scheduleAnswerAgentID || body.CandidateID != rows[0].ID || body.Attempt != backoffs || body.WaitMS == nil {
					t.Fatalf("incorrect receipt: %s", ev.Text)
				}
				if backoffs < attempts {
					if body.Code != "classification_unavailable" || *body.WaitMS != tc.waits[backoffs-1].Milliseconds() {
						t.Errorf("wrong transient receipt: %s", ev.Text)
					}
				} else if body.Code != "classification_deferred" || body.Detail != detail || *body.WaitMS != 0 || body.Last.Code != last || last == "classification_blocked" && body.Last.HTTPStatus != 403 {
					t.Errorf("wrong deferral receipt: %s", ev.Text)
				}
			}
			wantPauses := 1
			if blocked {
				wantPauses = 0
			}
			if policy != attempts || backoffs != attempts || pauses != wantPauses {
				t.Fatalf("calls=%d backoffs=%d pauses=%d wantPauses=%d", policy, backoffs, pauses, wantPauses)
			}
			if !blocked {
				if err := e.ContinueTurn(th.ID, false); err != nil {
					t.Fatal(err)
				}
				if got := waitForTurn(t, e, turn.ID); got.Status != store.TurnCancelled || got.Final != "" || got.Error != "interrupted" {
					t.Fatalf("unexpected stop: %s", got.Status)
				}
			}
		})
	}
}

// A cold restart can have a durable decision and a backoff receipt without
// having reached the human pause or terminal write yet. With no retained
// worker, a blocked ordinary turn finishes cleanly; with a pending worker, it
// pauses so the human can choose to continue or stop.
func TestScheduleAnswerBlockedColdResume(t *testing.T) {
	t.Run("no pending workers ends blocked", func(t *testing.T) {
		e, managers, checks := newScheduleAnswerTimingFixture(t, 5, 5, func(w http.ResponseWriter, _ *http.Request, _ int32) {
			writeContextFlowReply(w, false, map[string]any{"content": `{"claims":[]}`}, "stop")
		})
		th, _ := e.CreateThread("cold policy refusal", "", "")
		turn := mustStoredTurn(t, e, th.ID, store.Turn{})
		reg := swarm.NewRegistry()
		_, release := ownManagerTestFixture(t.Context(), e.runtimeFor(th.ID), turn.ID, reg)
		const id = "blocked-candidate"
		row, failure := e.savePendingScheduleAnswer(turn, "answer", id, pendingScheduleAnswer{AnswerID: id, Text: []string{"withheld original"}})
		release()
		reg.Close()
		if failure != nil {
			t.Fatal(failure)
		}
		row.Attempts = 1
		if err := e.store.SetScheduleAnswerRecovery(row.ID, row.Attempts, 0, 0, time.Time{}, true); err != nil {
			t.Fatal(err)
		}
		e.recordScheduleAnswerBackoff(turn, row, "classification_deferred", "security_guard", 0, &scheduleAnswerFailureReason{Code: "classification_blocked", HTTPStatus: 403})
		row.ID = "another-candidate"
		e.recordScheduleAnswerBackoff(turn, row, "classification_deferred", "forbidden", 0, &scheduleAnswerFailureReason{Code: "classification_blocked", HTTPStatus: 403})
		e.Shutdown()
		if err := e.store.Close(); err != nil {
			t.Fatal(err)
		}
		next := openRestartReplayEngine(t, e.cfg)
		if count, err := next.ResumeOrphanedTurns(); err != nil || count != 1 {
			t.Fatalf("resume=%d error=%v", count, err)
		}
		if got := waitForTurn(t, next, turn.ID); got.Status != store.TurnError || got.Error != modelRequestBlocked || got.Final != "" || managers.Load() != 0 || checks.Load() != 0 {
			t.Fatalf("expected clean blocked finish: %+v managers=%d checks=%d", got, managers.Load(), checks.Load())
		}
	})

	t.Run("pending worker pauses with refusal detail", func(t *testing.T) {
		e, managers, checks := newScheduleAnswerTimingFixture(t, 5, 5, func(w http.ResponseWriter, _ *http.Request, _ int32) {
			writeContextFlowReply(w, false, map[string]any{"content": `{"claims":[]}`}, "stop")
		})
		th, _ := e.CreateThread("cold policy refusal with worker", "", "")
		turn := mustStoredTurn(t, e, th.ID, store.Turn{})
		if err := e.store.AppendEvent(&store.Event{ThreadID: th.ID, TurnID: turn.ID, Kind: "spawned", AgentID: "worker-1", Role: "worker", Text: "check"}); err != nil {
			t.Fatal(err)
		}
		if err := e.store.AppendEvent(&store.Event{ThreadID: th.ID, TurnID: turn.ID, Kind: "finished", AgentID: "worker-1", Role: "worker", Text: "done"}); err != nil {
			t.Fatal(err)
		}
		reg := swarm.NewRegistry()
		_, release := ownManagerTestFixture(t.Context(), e.runtimeFor(th.ID), turn.ID, reg)
		const id = "blocked-candidate-worker"
		row, failure := e.savePendingScheduleAnswer(turn, "answer", id, pendingScheduleAnswer{AnswerID: id, Text: []string{"withheld original"}})
		release()
		reg.Close()
		if failure != nil {
			t.Fatal(failure)
		}
		row.Attempts = 1
		if err := e.store.SetScheduleAnswerRecovery(row.ID, row.Attempts, 0, 0, time.Time{}, true); err != nil {
			t.Fatal(err)
		}
		e.recordScheduleAnswerBackoff(turn, row, "classification_deferred", "security_guard", 0, &scheduleAnswerFailureReason{Code: "classification_blocked", HTTPStatus: 403})
		e.Shutdown()
		if err := e.store.Close(); err != nil {
			t.Fatal(err)
		}
		next := openRestartReplayEngine(t, e.cfg)
		if count, err := next.ResumeOrphanedTurns(); err != nil || count != 1 {
			t.Fatalf("resume=%d error=%v", count, err)
		}
		defer func() { _ = next.Interrupt(th.ID) }()
		var pause iterationPause
		waitRestartState(t, func() bool {
			events, _ := next.store.ListTurnEvents(turn.ID)
			for _, event := range events {
				if event.Kind == KindMaxIterations && json.Unmarshal([]byte(event.Text), &pause) == nil {
					return true
				}
			}
			return !next.Status(th.ID).Running
		})
		if pause.Reason != "classification_deferred" || pause.Detail != "security_guard" || pause.PauseID == "" || managers.Load() != 0 || checks.Load() != 0 {
			t.Fatalf("lost refusal or requested model: %+v", pause)
		}
		if err := next.ContinueTurnTarget(th.ID, false, ContinueTarget{TurnID: turn.ID, PauseID: pause.PauseID}); err != nil {
			t.Fatal(err)
		}
		if got := waitForTurn(t, next, turn.ID); got.Status != store.TurnCancelled || got.Error != "interrupted" {
			t.Fatalf("unexpected stop: %+v", got)
		}
	})
}

func TestScheduleAnswerResponsesBlocked(t *testing.T) {
	for _, tc := range []struct {
		detail string
		status int
		body   string
	}{
		{"security_guard", 403, `{"error":{"message":"Request blocked by the integration security guard."}}`},
		{"content_filter", 200, `{"status":"incomplete","incomplete_details":{"reason":"content_filter"},"output":[]}`},
	} {
		t.Run(tc.detail, func(t *testing.T) {
			var checks atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					Stream bool
					Tools  []any
					Input  []answerResponsesItem
				}
				if r.URL.Path != "/responses" || json.NewDecoder(r.Body).Decode(&req) != nil || req.Stream || len(req.Tools) != 0 || len(req.Input) != 2 || len(req.Input[0].Content) != 1 || req.Input[0].Content[0].Text != scheduleAnswerPrompt || len(req.Input[1].Content) != 1 || !strings.Contains(req.Input[1].Content[0].Text, timingFixtureAnswer) {
					t.Error("unexpected Responses policy request")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				checks.Add(1)
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			t.Cleanup(upstream.Close)
			e := newTestEngine(t)
			e.cfg.Models.Providers[0].BaseURL = upstream.URL
			e.cfg.Models.Providers[0].APIMode = config.APIModeResponses
			e.cfg.Models.Providers[0].Model = "offline-answer-verification"
			useEngineBackoffClock(t, e)
			th, _ := e.CreateThread("responses refusal", "", "")
			turn := mustStoredTurn(t, e, th.ID, store.Turn{})
			row := &store.PendingScheduleAnswer{ID: "responses-answer", ThreadID: th.ID, TurnID: turn.ID, Kind: "answer", Payload: "{}"}
			if err := e.store.SavePendingScheduleAnswer(row); err != nil {
				t.Fatal(err)
			}
			_, failure := e.runtimeFor(th.ID).verifyPendingScheduleAnswer(t.Context(), turn, row, &pendingScheduleAnswer{Text: []string{timingFixtureAnswer}})
			if failure == nil || failure.Code != "classification_deferred" || failure.Detail != tc.detail || row.State != "deferred" || row.Attempts != 1 || checks.Load() != 1 {
				t.Fatalf("Responses refusal=%+v checks=%d", failure, checks.Load())
			}
			assertFixtureBackoffWaits(t, e)
			events, err := e.store.ListTurnEvents(turn.ID)
			if err != nil {
				t.Fatal(err)
			}
			backoffs := 0
			for _, ev := range events {
				if ev.Kind != KindModelBackoff {
					continue
				}
				backoffs++
				var receipt struct {
					Code, Detail string
					Last         scheduleAnswerFailureReason `json:"last_failure"`
				}
				if json.Unmarshal([]byte(ev.Text), &receipt) != nil || receipt.Code != "classification_deferred" || receipt.Detail != tc.detail || receipt.Last.Code != "classification_blocked" || (tc.status == 403 && receipt.Last.HTTPStatus != 403) || (tc.status == 200 && strings.Contains(ev.Text, "http_status")) {
					t.Errorf("wrong refusal receipt: %s", ev.Text)
				}
			}
			if backoffs != 1 {
				t.Fatalf("expected one deferral, got %d", backoffs)
			}
		})
	}
}

func TestScheduleAnswerTraceRejectsUntypedPrivateDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{errors.New("403 Forbidden private candidate"), "answer verification request failed"},
		{fmt.Errorf("private: %w", context.Canceled), "context canceled"},
		{fmt.Errorf("private: %w", context.DeadlineExceeded), "context deadline exceeded"},
	} {
		if got := scheduleAnswerTraceError(tc.err).Error(); got != tc.want {
			t.Errorf("trace error=%q", got)
		}
	}
}
