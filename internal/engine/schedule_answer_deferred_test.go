package engine

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"
)

func TestLegacyClassifierFailureBudgetCannotBlockAgainAfterUpgrade(t *testing.T) {
	for _, tc := range []struct {
		name                         string
		codes                        []string
		attempts, failures, invalids int
		detail                       string
		deferred                     bool
	}{
		{"exhausted", []string{"classification_unavailable", "classification_unavailable", "classification_unavailable"}, 3, 3, 0, "unavailable", true},
		{"invalid-breaks-streak", []string{"classification_unavailable", "classification_invalid", "classification_unavailable"}, 3, 1, 0, "", false},
		{"invalid-latest", []string{"classification_unavailable", "classification_invalid"}, 2, 0, 1, "", false},
		{"gap", []string{"classification_unavailable"}, 2, 0, 0, "", false},
		{"invalid-exhausted", []string{"classification_invalid", "classification_invalid", "classification_invalid"}, 3, 0, 3, "invalid", true},
		{"unavailable-breaks-invalid", []string{"classification_invalid", "classification_unavailable"}, 2, 1, 0, "", false},
		{"alternating-exhausted", []string{"classification_invalid", "classification_unavailable", "classification_invalid", "classification_unavailable", "classification_invalid", "classification_unavailable"}, 6, 1, 0, "attempts", true},
		{"attempts-without-tail", nil, 6, 0, 0, "attempts", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newTestEngine(t)
			th, _ := e.CreateThread("legacy verification budget", "", "")
			turn := mustStoredTurn(t, e, th.ID, store.Turn{})
			row := &store.PendingScheduleAnswer{ID: "legacy-candidate", ThreadID: th.ID, TurnID: turn.ID, Kind: "answer", Payload: `{"version":1,"answer_id":"legacy-candidate"}`}
			if err := e.store.SavePendingScheduleAnswer(row); err != nil {
				t.Fatal(err)
			}
			row.Attempts = tc.attempts
			row.RetryAt = time.Now().Add(time.Hour)
			if err := e.store.SetScheduleAnswerRetry(row.ID, row.Attempts, row.RetryAt); err != nil {
				t.Fatal(err)
			}
			wantLast := map[string]any{}
			for i, code := range tc.codes {
				detail := "private-fragment"
				wantLast = map[string]any{"code": code}
				if code == "classification_invalid" && i == tc.attempts-1 {
					detail = "scope_quote"
					wantLast["detail"] = detail
				}
				body, _ := json.Marshal(map[string]any{"candidate_id": row.ID, "attempt": i + 1, "code": code, "detail": detail})
				e.record(store.Event{ThreadID: th.ID, TurnID: turn.ID, AgentID: scheduleAnswerAgentID, Kind: KindModelBackoff, Text: string(body)})
			}
			// Another candidate, malformed telemetry and a generic gate wait
			// cannot establish or erase this candidate's consumed allowance.
			for _, text := range []string{`{"candidate_id":"different","code":"classification_invalid"}`, `{`, `{"attempt":99}`} {
				e.record(store.Event{ThreadID: th.ID, TurnID: turn.ID, AgentID: scheduleAnswerAgentID, Kind: KindModelBackoff, Text: text})
			}
			if failure := e.restoreScheduleAnswerFailureBudget(turn, row); failure != nil {
				t.Fatal(failure)
			}
			got, err := e.store.GetPendingScheduleAnswer(row.ID)
			if err != nil || got.ClassificationFailures != tc.failures || got.ClassificationInvalids != tc.invalids || (got.State == "deferred") != tc.deferred || !got.RetryAt.Equal(row.RetryAt) || got.Attempts != tc.attempts {
				t.Fatalf("budget=%+v error=%v", got, err)
			}
			events, _ := e.store.ListTurnEvents(turn.ID)
			deferrals := 0
			for _, event := range events {
				var body map[string]any
				if event.Kind == KindModelBackoff && json.Unmarshal([]byte(event.Text), &body) == nil && body["code"] == "classification_deferred" {
					deferrals++
					if body["detail"] != tc.detail || body["wait_ms"] != float64(0) {
						t.Fatalf("wrong deferral detail: %s", event.Text)
					}
					if len(tc.codes) == 0 {
						if _, ok := body["last_failure"]; ok {
							t.Fatalf("invented missing final attempt: %s", event.Text)
						}
					} else {
						last, ok := body["last_failure"].(map[string]any)
						if !ok || len(last) != len(wantLast) || last["code"] != wantLast["code"] || last["detail"] != wantLast["detail"] {
							t.Fatalf("wrong restored last failure: %s", event.Text)
						}
					}
				}
			}
			if (deferrals == 1) != tc.deferred || deferrals > 1 {
				t.Fatalf("deferrals=%d", deferrals)
			}
			if tc.deferred {
				_, failure := e.runtimeFor(th.ID).verifyPendingScheduleAnswer(context.Background(), turn, row, &pendingScheduleAnswer{})
				if failure == nil || failure.Code != "classification_deferred" {
					t.Fatalf("exhausted candidate regained execution: %v", failure)
				}
			}
		})
	}
}

func TestClassifierBudgetRecoveryCannotGrantWorkWhenStorageFails(t *testing.T) {
	for _, boundary := range []string{"read", "write"} {
		t.Run(boundary, func(t *testing.T) {
			e := newTestEngine(t)
			th, _ := e.CreateThread("budget persistence", "", "")
			turn := mustStoredTurn(t, e, th.ID, store.Turn{})
			row := &store.PendingScheduleAnswer{ID: "restore-budget", ThreadID: th.ID, TurnID: turn.ID, Kind: "answer", Payload: `{}`}
			if err := e.store.SavePendingScheduleAnswer(row); err != nil {
				t.Fatal(err)
			}
			row.Attempts = 1
			if err := e.store.SetScheduleAnswerRetry(row.ID, 1, time.Time{}); err != nil {
				t.Fatal(err)
			}
			e.record(store.Event{ThreadID: th.ID, TurnID: turn.ID, AgentID: scheduleAnswerAgentID, Kind: KindModelBackoff, Text: `{"candidate_id":"restore-budget","attempt":1,"code":"classification_unavailable"}`})
			if boundary == "read" {
				if err := e.store.DB().Exec("ALTER TABLE events RENAME TO unavailable_budget_events").Error; err != nil {
					t.Fatal(err)
				}
			} else {
				if err := e.store.DB().Exec("CREATE TRIGGER refuse_budget_restore BEFORE UPDATE ON pending_schedule_answers BEGIN SELECT RAISE(ABORT, 'budget write unavailable'); END").Error; err != nil {
					t.Fatal(err)
				}
			}
			failure := e.restoreScheduleAnswerFailureBudget(turn, row)
			if failure == nil || failure.Code != "answer_storage_failed" {
				t.Fatalf("unreadable budget allowed work: %v", failure)
			}
		})
	}
}

// Without an executable goal/wake the classifier cannot invent permission to
// rerun the user's tools. Preserve the turn and use its existing human pause.
func TestDeferredOrdinaryAnswerRequiresHumanContinuation(t *testing.T) {
	for _, action := range []string{"continue", "already-approved", "already-steered", "decline", "stop", "already-stopped"} {
		t.Run(action, func(t *testing.T) {
			e := newTestEngine(t)
			th, _ := e.CreateThread("deferred human continuation", "", "")
			turn := mustStoredTurn(t, e, th.ID, store.Turn{})
			rt := e.runtimeFor(th.ID)
			reg := swarm.NewRegistry()
			defer reg.Close()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			_, release := ownManagerTestFixture(ctx, rt, turn.ID, reg)
			defer release()
			if action == "already-stopped" {
				cancel()
			}
			if action == "already-steered" {
				reg.SteerManager("Continue with the updated inspection.")
			}
			type outcome struct {
				messages []adk.Message
				budget   int
				err      error
			}
			result := make(chan outcome, 1)
			go func() {
				messages, budget, err := rt.continueAfterDeferredAnswer(ctx, turn, reg, swarm.RunResult{}, []adk.Message{schema.UserMessage("Inspect current state.")}, 20, 900, action == "already-approved", "unavailable")
				result <- outcome{messages, budget, err}
			}()
			if action != "already-stopped" && action != "already-approved" && action != "already-steered" {
				waitRestartState(t, func() bool { rt.mu.Lock(); defer rt.mu.Unlock(); return rt.continueCh != nil })
				switch action {
				case "continue":
					if err := e.ContinueTurn(th.ID, true); err != nil {
						t.Fatal(err)
					}
				case "decline":
					if err := e.ContinueTurn(th.ID, false); err != nil {
						t.Fatal(err)
					}
				case "stop":
					cancel()
				}
			}
			select {
			case got := <-result:
				events, err := e.store.ListTurnEvents(turn.ID)
				if err != nil {
					t.Fatal(err)
				}
				var pause *store.Event
				for i := range events {
					if events[i].Kind == KindMaxIterations {
						pause = &events[i]
					}
				}
				if action == "already-approved" || action == "already-stopped" {
					// Stop that already landed, or a continuation already granted,
					// must not paint another pause over the turn.
					if pause != nil {
						t.Fatalf("%s paused again: %s", action, pause.Text)
					}
				} else {
					var body struct {
						Limit  int    `json:"limit"`
						Extend int    `json:"extend_by"`
						Reason string `json:"reason"`
					}
					if pause == nil || json.Unmarshal([]byte(pause.Text), &body) != nil || body.Reason != "classification_deferred" || body.Limit != 20 || body.Extend != e.cfg.SwarmSnapshot().ManagerIterations() {
						t.Fatalf("deferred pause was labeled as the round cap: %+v", pause)
					}
				}
				switch action {
				case "continue", "already-approved", "already-steered":
					if got.err != nil || got.budget != e.cfg.SwarmSnapshot().ManagerIterations() || len(got.messages) < 2 || got.messages[len(got.messages)-1].Content != scheduleAnswerDeferredCue {
						t.Fatalf("wrong human continuation: %+v", got)
					}
				case "decline":
					if !isLimitStop(got.err) {
						t.Fatalf("decline=%v", got.err)
					}
				default:
					if !errors.Is(got.err, context.Canceled) {
						t.Fatalf("Stop=%v", got.err)
					}
				}
			case <-time.After(time.Second):
				t.Fatal("deferred pause ignored human input")
			}
		})
	}
}
