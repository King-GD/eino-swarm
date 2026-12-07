package engine

import (
	"encoding/json"
	"fmt"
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

func TestScheduleConfirmationUsesOnlyItsOwnCurrentReceipt(t *testing.T) {
	const callID = "report-with-confirmation"
	const findings = "The local check produced its expected file."
	const correction = "The local check is complete."
	const extraClaim = "A second independent job repeating every 91 seconds is armed with ID sch_missing."
	const scopeQuote = "on this conversation"
	for _, tc := range []struct {
		name        string
		findings    string
		legacy      bool
		wrongScope  bool
		mixed       bool
		stale       bool
		hosted      bool
		repeatedID  bool
		wantChecks  int32
		wantRewrite bool
	}{
		{name: "exact-confirmation"},
		{name: "exact-confirmation-does-not-bypass-report-findings", findings: findings, wantChecks: 1},
		{name: "legacy-receipt-does-not-authorize-fast-path", legacy: true, wantChecks: 1},
		{name: "wrong-scope-still-corrected", wrongScope: true, wantChecks: 2, wantRewrite: true},
		{name: "mixed-prose-still-corrected", mixed: true, wantChecks: 2, wantRewrite: true},
		{name: "retimed-receipt-stays-private", stale: true, wantChecks: 1, wantRewrite: true},
		{name: "hosted-tool-result-cannot-authorize-confirmation", hosted: true, wantChecks: 2, wantRewrite: true},
		{name: "repeated-call-id-uses-ordinary-classification", repeatedID: true, wantChecks: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newTestEngine(t)
			var managers, policies atomic.Int32
			var originalAnswer, sentConfirmation atomic.Value
			endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					Messages []*schema.Message `json:"messages"`
					Stream   bool              `json:"stream"`
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
					t.Errorf("invalid local provider request: %v", err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				switch system := req.Messages[0].Content; {
				case system == scheduleAnswerPrompt:
					policies.Add(1)
					var body scheduleAnswerInput
					if err := json.Unmarshal([]byte(req.Messages[1].Content), &body); err != nil || len(body.Messages) != 1 {
						t.Errorf("incomplete schedule policy body: %v", err)
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					candidate := body.Messages[0]
					claims := []scheduleAnswerClaim{}
					if candidate != findings && candidate != correction {
						confirmation := strings.TrimSuffix(candidate, "\n"+extraClaim)
						_, tail, _ := strings.Cut(confirmation, "(ID: ")
						id, _, ok := strings.Cut(tail, ")")
						if !ok || id == "" {
							t.Error("fixture final lacks a schedule ID")
							w.WriteHeader(http.StatusBadRequest)
							return
						}
						statementScope, witness := "thread", scopeQuote
						if tc.wrongScope {
							statementScope, witness = "independent", "in a separate conversation"
						}
						fresh := true
						claims = append(claims, scheduleAnswerClaim{Quote: confirmation, ScopeQuote: witness, Scope: statementScope,
							New: &fresh, Stance: "affirmed", Temporal: "current", Attribution: "assistant", ScheduleID: id, EveryS: 90})
						if tc.mixed {
							claims = append(claims, scheduleAnswerClaim{Quote: extraClaim, ScopeQuote: "independent job", Scope: "independent",
								New: &fresh, Stance: "affirmed", Temporal: "current", Attribution: "assistant", ScheduleID: "sch_missing", EveryS: 91})
						}
					}
					out, _ := json.Marshal(map[string]any{"claims": claims})
					writeContextFlowReply(w, false, map[string]any{"content": string(out)}, "stop")
				case strings.HasPrefix(system, "## Thread wake authorization classification"):
					writeContextFlowReply(w, false, map[string]any{"content": `{"decision":"unchanged","quote":""}`}, "stop")
				case strings.Contains(system, "## Waiting"):
					switch managers.Add(1) {
					case 1:
						args, _ := json.Marshal(map[string]any{"next_in_s": 90, "findings": tc.findings})
						writeContextFlowReply(w, req.Stream, map[string]any{"tool_calls": []any{map[string]any{
							"index": 0, "id": callID, "type": "function",
							"function": map[string]any{"name": ToolReportSchedule, "arguments": string(args)},
						}}}, "tool_calls")
					case 2:
						var receipt struct {
							ID           string            `json:"id"`
							Next         string            `json:"next_run_at"`
							Confirmation map[string]string `json:"confirmation"`
						}
						for _, msg := range req.Messages {
							if msg.Role == schema.Tool && msg.ToolCallID == callID {
								if err := json.Unmarshal([]byte(msg.Content), &receipt); err != nil {
									t.Error(err)
								}
							}
						}
						if receipt.ID == "" || receipt.Next == "" {
							t.Error("manager did not receive the actual committed rearm receipt")
							w.WriteHeader(http.StatusBadRequest)
							return
						}
						sentConfirmation.Store(receipt.Confirmation["en"])
						// Construct the planned answer independently so the baseline can
						// still measure its classifier request before this field exists.
						answer := fmt.Sprintf("Armed a check on this conversation (ID: %s). Cadence: every 90 seconds. Next run: %s.", receipt.ID, receipt.Next)
						if tc.wrongScope {
							answer = strings.Replace(answer, scopeQuote, "in a separate conversation", 1)
						}
						if tc.mixed {
							answer += "\n" + extraClaim
						}
						if tc.repeatedID {
							row, err := e.store.GetSchedule(receipt.ID)
							if err == nil {
								err = e.store.AppendEvent(&store.Event{ThreadID: row.ThreadID, TurnID: row.ArmedTurnID, AgentID: "manager",
									Kind: "tool_call", ToolCallID: callID, Text: `mcp_list_reminders({})`})
							}
							if err != nil {
								t.Error(err)
								w.WriteHeader(http.StatusBadRequest)
								return
							}
						}
						if tc.stale {
							old, err := time.Parse(time.RFC3339Nano, receipt.Next)
							if err != nil {
								t.Error(err)
								w.WriteHeader(http.StatusBadRequest)
								return
							}
							// This is still within prose's one-minute tolerance. A
							// host receipt asserts the precise previously read time.
							if err := e.store.UpdateSchedule(receipt.ID, map[string]any{"next_run_at": old.Add(10 * time.Second)}); err != nil {
								t.Error(err)
								w.WriteHeader(http.StatusBadRequest)
								return
							}
						}
						originalAnswer.Store(answer)
						writeContextFlowReply(w, req.Stream, map[string]any{"content": answer}, "stop")
					case 3:
						writeContextFlowReply(w, req.Stream, map[string]any{"content": correction}, "stop")
					default:
						t.Error("a single rearm exhausted the manager response fixture")
						w.WriteHeader(http.StatusBadRequest)
					}
				default:
					t.Errorf("unexpected policy request: %q", system)
					w.WriteHeader(http.StatusBadRequest)
				}
			}))
			defer endpoint.Close()
			e.cfg.Swarm.AutoTitle, e.cfg.Memory.AutoReview = false, false
			e.cfg.Models.Providers[0].BaseURL, e.cfg.Models.Providers[0].Model = endpoint.URL, "offline-schedule-confirmation"
			e.pool = provider.New(e.cfg)
			th, err := e.CreateThread("schedule confirmation", "", "")
			if err != nil {
				t.Fatal(err)
			}
			schedule, err := e.CreateSchedule(ScheduleInput{Kind: store.ScheduleThread, ThreadID: th.ID,
				EveryS: 120, Title: "Schedule confirmation", Prompt: "Inspect the local state.", CreatedBy: store.ScheduleCreatedManager})
			if err != nil {
				t.Fatal(err)
			}
			if tc.legacy {
				query := `CREATE TRIGGER old_schedule_receipt AFTER INSERT ON events
					WHEN NEW.kind = 'tool_result' AND NEW.tool_call_id = '` + callID + `'
					BEGIN UPDATE events SET text = json_remove(text, '$.confirmation') WHERE rowid = NEW.rowid; END`
				if err := e.store.DB().Exec(query).Error; err != nil {
					t.Fatal(err)
				}
			}
			if tc.hosted {
				// Give an unrelated provider tool the exact same result body in
				// the durable call/result pair. Its text cannot prove an arm.
				query := `CREATE TRIGGER hosted_schedule_receipt AFTER INSERT ON events
					WHEN NEW.kind = 'tool_call' AND NEW.tool_call_id = '` + callID + `'
					BEGIN UPDATE events SET text = 'mcp_list_reminders({})' WHERE rowid = NEW.rowid; END`
				if err := e.store.DB().Exec(query).Error; err != nil {
					t.Fatal(err)
				}
			}
			turn, err := e.RunScheduleNow(schedule.ID)
			if err != nil {
				t.Fatal(err)
			}
			got := waitForTurn(t, e, turn.ID)
			waitSettled(t, e, th.ID)
			t.Logf("classifier requests = %d, manager requests = %d", policies.Load(), managers.Load())
			if policies.Load() != tc.wantChecks {
				t.Fatalf("schedule classifier requests = %d, want %d", policies.Load(), tc.wantChecks)
			}
			answer, _ := originalAnswer.Load().(string)
			want, retries, managerRequests := answer, 0, int32(2)
			if tc.wantRewrite {
				want, retries, managerRequests = correction, 1, 3
			}
			if answer == "" || got.Status != store.TurnDone || got.Final != want || managers.Load() != managerRequests || scheduleAnswerRetryCount(t, e, turn.ID) != retries {
				t.Fatalf("wrong outcome after schedule confirmation: %+v, managers=%d", got, managers.Load())
			}
			if tc.wantRewrite && strings.Contains(replayDump(t, e, th.ID), answer) {
				t.Fatal("rejected scheduling prose entered replay")
			}
			if !tc.wantRewrite && !tc.legacy && sentConfirmation.Load() != answer {
				t.Fatal("manager model did not receive the host-rendered answer in its receipt")
			}
			calls, err := e.store.ListLLMCalls(turn.ID)
			if err != nil {
				t.Fatal(err)
			}
			var traced int32
			for _, call := range calls {
				if call.AgentID == scheduleAnswerAgentID {
					traced++
				}
			}
			if traced != policies.Load() {
				t.Fatalf("HTTP schedule policy requests disagree with durable Trace: %d vs %d", policies.Load(), traced)
			}
			if tc.findings != "" {
				run := waitForScheduleRun(t, e, turn.ScheduleRunID)
				if run.Summary != tc.findings {
					t.Fatalf("classified report findings were lost: %+v", run)
				}
			}
			row, err := e.store.GetSchedule(schedule.ID)
			if err != nil || row.Status != store.ScheduleActive || row.EveryS != 90 || row.ArmedTurnID != turn.ID {
				t.Fatalf("admission changed the real rearm: %+v, %v", row, err)
			}
			if tc.stale && strings.Contains(answer, row.NextRunAt.Format(time.RFC3339Nano)) {
				t.Fatal("manager correction reverted the independently retimed schedule")
			}
		})
	}
}
