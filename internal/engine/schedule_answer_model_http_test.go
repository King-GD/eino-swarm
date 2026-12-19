package engine

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/schema"
)

// Verify request routing through the actual manager and HTTP adapters, and keep
// a possible claim private until the existing persisted-evidence check passes.
func TestScheduleAnswerCheckModelRoutesRealRequests(t *testing.T) {
	for _, tc := range []struct {
		name, mode, outcome     string
		enabled, mounted, claim bool
		decisions, extractions  int32
	}{
		{name: "automatic with Gateway", mode: config.ScheduleAnswerAuto, enabled: true, mounted: true, decisions: 1},
		{name: "automatic without Gateway role", mode: config.ScheduleAnswerAuto, enabled: true, extractions: 1},
		{name: "follow chat despite Gateway role", mode: config.ScheduleAnswerChat, enabled: true, mounted: true, extractions: 1},
		{name: "explicit decision model", mode: config.ScheduleAnswerDecision, enabled: true, mounted: true, decisions: 1},
		{name: "explicit decision role is missing", mode: config.ScheduleAnswerDecision, enabled: true, outcome: "decision_model_unavailable"},
		{name: "possible unsupported claim stays private", mode: config.ScheduleAnswerDecision, enabled: true, mounted: true, claim: true, decisions: 2, extractions: 2, outcome: "no_matching_schedule"},
		{name: "disabled still publishes the manager answer", mode: config.ScheduleAnswerDecision, mounted: true, claim: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			answer, probability := timingFixtureAnswer, "0.01"
			if tc.claim {
				answer, probability = fixtureScheduleClaim, "0.1"
			}
			e, decisions, extractions := newScheduleAnswerModelFixture(t, tc.mode, tc.enabled, tc.mounted, answer, probability)
			th, err := e.CreateThread("Configure answer checking", "", "")
			if err != nil {
				t.Fatal(err)
			}
			turn, err := e.StartTurn(th.ID, "Describe the current state.")
			if err != nil {
				t.Fatal(err)
			}
			got := waitForTurn(t, e, turn.ID)
			if tc.outcome == "" {
				if got.Status != store.TurnDone || got.Final != answer {
					t.Fatalf("expected the candidate answer, got %+v", got)
				}
			} else if got.Status != store.TurnError || got.Final != "" || !strings.Contains(got.Error, tc.outcome) || strings.Contains(replayDump(t, e, th.ID), answer) {
				t.Fatalf("expected %s with the answer withheld, got %+v", tc.outcome, got)
			}
			if decisions.Load() != tc.decisions || extractions.Load() != tc.extractions {
				t.Fatalf("decisions=%d extractions=%d, want %d/%d", decisions.Load(), extractions.Load(), tc.decisions, tc.extractions)
			}
			calls, err := e.store.ListLLMCalls(turn.ID)
			if err != nil {
				t.Fatal(err)
			}
			var traced int32
			for _, call := range calls {
				if call.AgentID == scheduleAnswerAgentID && call.Model == "fixture-decision" && call.ProviderID == accountCatalogID && call.Err == "" {
					traced++
				}
			}
			if traced != tc.decisions {
				t.Fatalf("recorded %d decision calls in Trace, want %d", traced, tc.decisions)
			}
		})
	}
}

func TestScheduleAnswerDecisionErrorsUseTheExistingRetryBudget(t *testing.T) {
	for _, tc := range []struct{ name, probability, code, detail string }{
		{"invalid probability", "null", "classification_invalid", "decision_response"},
		{"HTTP failure", "", "classification_unavailable", ""},
		{"HTTP forbidden", "forbidden", "classification_blocked", "forbidden"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, decisions, extractions := newScheduleAnswerModelFixture(t, config.ScheduleAnswerAuto, true, true, timingFixtureAnswer, tc.probability)
			e.answerRecoveryClock = newBackoffFixtureClock(t)
			th, err := e.CreateThread("Decision retry budget", "", "")
			if err != nil {
				t.Fatal(err)
			}
			turn, err := e.StartTurn(th.ID, "Describe the current state.")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = e.Interrupt(th.ID) }()
			invalid := tc.code == "classification_invalid"
			waitRestartState(t, func() bool {
				status := e.Status(th.ID)
				return !status.Running || status.AwaitingContinue || decisions.Load() > 6
			})
			if status := e.Status(th.ID); invalid {
				if status.Running || status.AwaitingContinue {
					t.Fatalf("invalid decision needed human continuation: %+v", status)
				}
				if got := waitForTurn(t, e, turn.ID); got.Status != store.TurnDone || strings.TrimSpace(got.Final) == "" || strings.Contains(got.Final, timingFixtureAnswer) {
					t.Fatalf("invalid decision published unverified prose or failed to answer: %+v", got)
				}
			} else if tc.code == "classification_blocked" {
				got := waitForTurn(t, e, turn.ID)
				if status.Running || status.AwaitingContinue || got.Status != store.TurnError ||
					got.Error != modelRequestBlocked || got.Final != "" || e.RetryableFailureID(th.ID, nil) != "" {
					t.Fatalf("blocked decision must terminate without an answer or retry: %+v, %+v", status, got)
				}
			} else if !status.AwaitingContinue {
				t.Fatalf("unavailable transport did not use its existing continuation: %+v", status)
			}
			events, err := e.store.ListTurnEvents(turn.ID)
			if err != nil {
				t.Fatal(err)
			}
			var retries, deferrals int
			var originalID string
			for _, event := range events {
				if event.Kind != KindModelBackoff || event.AgentID != scheduleAnswerAgentID {
					continue
				}
				var body struct {
					Code, Detail string
					CandidateID  string                         `json:"candidate_id"`
					LastFailure  *struct{ Code, Detail string } `json:"last_failure"`
				}
				if err := json.Unmarshal([]byte(event.Text), &body); err != nil {
					t.Fatal(err)
				}
				if originalID == "" {
					originalID = body.CandidateID
				}
				if body.CandidateID != originalID {
					continue
				}
				switch body.Code {
				case tc.code:
					if body.Detail != tc.detail {
						t.Fatalf("wrong retry reason: %s", event.Text)
					}
					retries++
				case "classification_deferred":
					if tc.code == "classification_blocked" {
						if body.Detail != "forbidden" || body.LastFailure == nil || body.LastFailure.Code != tc.code {
							t.Fatalf("unexpected decision refusal: %s", event.Text)
						}
					} else if body.LastFailure == nil || body.LastFailure.Code != tc.code || body.LastFailure.Detail != tc.detail {
						t.Fatalf("wrong final failure reason: %s", event.Text)
					}
					deferrals++
				}
			}
			minDecisions, maxDecisions, wantRetries := int32(3), int32(3), 2
			if tc.code == "classification_blocked" {
				minDecisions, maxDecisions, wantRetries = 1, 1, 0
				assertFixtureBackoffWaits(t, e)
			} else if invalid {
				minDecisions, maxDecisions, wantRetries = 4, 6, 3
			}
			if decisions.Load() < minDecisions || decisions.Load() > maxDecisions || extractions.Load() != 0 || retries != wantRetries || deferrals != 1 ||
				originalID == "" || strings.Contains(replayDump(t, e, th.ID), timingFixtureAnswer) || scheduleAnswerRetryCount(t, e, turn.ID) != 0 {
				t.Fatalf("bad decision response changed recovery or published the answer: decisions=%d extractions=%d retries=%d deferrals=%d", decisions.Load(), extractions.Load(), retries, deferrals)
			}
		})
	}
}

func newScheduleAnswerModelFixture(t *testing.T, mode string, enabled, mounted bool, answer, probability string) (*Engine, *atomic.Int32, *atomic.Int32) {
	t.Helper()
	return scheduleAnswerModelRoute(t, mode, enabled, mounted, answer, probability, "")
}

func scheduleAnswerModelRoute(t *testing.T, mode string, enabled, mounted bool, answer, probability, result string) (*Engine, *atomic.Int32, *atomic.Int32) {
	t.Helper()
	question, prompt := scheduleAnswerDecisionQuestion, scheduleAnswerPrompt
	if result != "" {
		question, prompt = scheduledResultDecisionQuestion, scheduledResultPrompt
	}
	decisions, extractions := new(atomic.Int32), new(atomic.Int32)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/decisions":
			decisions.Add(1)
			var req struct {
				Model, Input string
				Questions    []struct{ Type, Name, Instructions string }
			}
			var input struct {
				Messages []string
				Task     string `json:"scheduled_task"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || json.Unmarshal([]byte(req.Input), &input) != nil ||
				req.Model != "fixture-decision" || len(input.Messages) != 1 || input.Messages[0] != answer ||
				len(req.Questions) != 1 || req.Questions[0].Type != "predicate" || req.Questions[0].Name != scheduleAnswerDecisionName ||
				(result != "") != (input.Task != "") || req.Questions[0].Instructions != question || r.Header.Get("Authorization") != "Bearer token" {
				t.Error("unexpected Gateway predicate wire request")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if probability == "forbidden" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			if probability == "" {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"answers":[{"name":%q,"probability":%s}]}`, scheduleAnswerDecisionName, probability)
		case "/v1/chat/completions":
			var req struct {
				Model    string
				Messages []*schema.Message
				Stream   bool
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 || req.Model != "fixture-chat" {
				t.Error("unexpected chat model wire request")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if req.Messages[0].Content == prompt {
				extractions.Add(1)
				claims := `{"claims":[]}`
				if result != "" {
					claims = fmt.Sprintf(`{"claims":[],"scheduled_result":%q}`, result)
				}
				if answer == fixtureScheduleClaim {
					claims = `{"claims":[{"stance":"affirmed","temporal":"current","attribution":"assistant","quote":"` + fixtureScheduleClaim + `","scope":"thread","scope_quote":"on this conversation","new":true,"every_s":90}]}`
				}
				writeContextFlowReply(w, req.Stream, map[string]any{"content": claims}, "stop")
				return
			}
			writeContextFlowReply(w, req.Stream, map[string]any{"content": answer}, "stop")
		default:
			t.Errorf("unexpected Gateway endpoint %q", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(upstream.Close)
	e := newAccountEngine(t, upstream.URL+"/v1", "fixture-chat")
	if err := e.cfg.Update(func(cfg *config.Config) error {
		cfg.Swarm.ScheduleAnswerModel, cfg.Swarm.ScheduleAnswerCheck = mode, enabled
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	source := accountCatalog(t, upstream.URL+"/v1", "fixture-chat", "fixture-decision")
	source.SetModelPolicy(true, map[string]string{"conversation": "fixture-chat", "decisions": "fixture-decision"})
	source.SetCapabilities(&provider.SourceCapabilities{Authorized: true, Available: true, Configurable: true, Capabilities: map[string]provider.RoleCapability{
		"conversation": {Available: true, Supported: true, Configurable: true, Endpoints: []string{"chat_completions"}},
		"decisions":    {Available: mounted, Supported: mounted, Endpoints: []string{"decisions"}},
	}})
	e.pool.SetAccountSource(source)
	return e, decisions, extractions
}

func TestScheduledResultDecisionRouteOnlyCountsExplicitClassification(t *testing.T) {
	for _, tc := range []struct {
		mode, probability, result string
		extractions               int32
		rejected                  bool
	}{
		{config.ScheduleAnswerAuto, "0.01", "answer", 0, false},
		{config.ScheduleAnswerDecision, "0.90", "answer", 1, false},
		{config.ScheduleAnswerAuto, "0.10", "preamble_only", 1, true},
	} {
		t.Run(tc.mode+"/"+tc.probability, func(t *testing.T) {
			e, decisions, extractions := scheduleAnswerModelRoute(t, tc.mode, true, true, "The response is available.", tc.probability, tc.result)
			_, turn := startScheduleCompletionTurn(t, e, "run now")
			got := waitForTurn(t, e, turn.ID)
			run := waitForScheduleRun(t, e, turn.ScheduleRunID)
			if (got.Status == store.TurnError) != tc.rejected || (run.PreambleStreak > 0) != tc.rejected || (got.Status == store.TurnDone) == tc.rejected || decisions.Load() != 1 || extractions.Load() != tc.extractions {
				t.Fatalf("decisions=%d extractions=%d status=%s err=%s streak=%d", decisions.Load(), extractions.Load(), got.Status, got.Error, run.PreambleStreak)
			}
		})
	}
}
