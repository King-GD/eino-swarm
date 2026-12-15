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

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// The manager receives a successful receipt and still sends another report.
// A finite script makes a missing guard fail with actual request/write counts.
func TestScheduledReportLoopSettlesBeforeAnotherModelRequest(t *testing.T) {
	for _, tc := range []struct {
		name                                   string
		quiet, vary, reuseID, atLimit, noRearm bool
		wantRequests, wantReports              int
	}{
		{name: "new call IDs", wantRequests: 2, wantReports: 1},
		{name: "replayed call ID", reuseID: true, wantRequests: 2, wantReports: 1},
		{name: "quiet without rearm", quiet: true, noRearm: true, wantRequests: 2, wantReports: 1},
		{name: "findings without rearm", noRearm: true, wantRequests: 2, wantReports: 1},
		{name: "changing findings without rearm", vary: true, noRearm: true, wantRequests: 4, wantReports: 4},
		{name: "changing findings", vary: true, wantRequests: 4, wantReports: 4},
		{name: "duplicate at iteration limit", atLimit: true, wantRequests: 2, wantReports: 1},
	} {
		for _, trigger := range []string{"automatic", "run now"} {
			t.Run(trigger+"/"+tc.name, func(t *testing.T) {
				e, fixture := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, req scheduleCompletionRequest) {
					if step > 8 {
						writeContextFlowReply(w, req.Stream, map[string]any{"content": ""}, "stop")
						return
					}
					if step == 2 {
						var first struct {
							OK      bool `json:"ok"`
							Pending bool `json:"report_pending"`
							Armed   bool `json:"armed_this_turn"`
						}
						body := scriptedToolReceipt(req, "report-1")
						if json.Unmarshal([]byte(body), &first) != nil || !first.OK || !first.Pending || first.Armed == tc.noRearm {
							t.Errorf("the second HTTP request did not see the successful receipt: %s", body)
						}
					}
					id := fmt.Sprintf("report-%d", step)
					if tc.reuseID {
						id = "report-1"
					}
					args := map[string]any{"findings": "Observation 1"}
					if !tc.noRearm {
						args["next_in_s"] = 90
					}
					switch {
					case tc.quiet:
						args["findings"] = ""
					case tc.vary:
						args["findings"] = fmt.Sprintf("Observation %d", step)
					case step > 1:
						args["keep"], args["findings"] = true, " Observation 1 "
					}
					body, _ := json.Marshal(args)
					scriptedToolReply(w, req, id, ToolReportSchedule, string(body))
				})
				e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false
				if tc.atLimit {
					e.cfg.Swarm.ManagerMaxIterations = 2
				}
				auditReportCadence(t, e)
				schedule, turn := startScheduleCompletionTurn(t, e, trigger)
				waitForTurn(t, e, turn.ID)
				run := waitForScheduleRun(t, e, turn.ScheduleRunID)
				waitSettled(t, e, turn.ThreadID)
				got, err := e.store.GetTurn(turn.ID)
				if err != nil {
					t.Fatal(err)
				}
				if got.Status != store.TurnDone || len(scheduleRuns(t, e, schedule.ID)) != 1 {
					t.Fatalf("loop did not settle its original turn/run: %+v %+v", got, run)
				}
				events, err := e.store.ListTurnEvents(turn.ID)
				if err != nil {
					t.Fatal(err)
				}
				counts := make(map[string]int)
				for _, ev := range events {
					counts[ev.Kind]++
				}
				actions := reportCadenceWrites(t, e)
				wantActions := 1
				if tc.noRearm {
					wantActions = 0
				}
				requests := len(fixture.snapshot())
				if requests != tc.wantRequests || actions != wantActions || counts[KindScheduleReport] != tc.wantReports {
					t.Fatalf("manager requests=%d, rearm writes=%d, published reports=%d; want %d/%d/%d", requests, actions, counts[KindScheduleReport], tc.wantRequests, wantActions, tc.wantReports)
				}
				if counts[swarm.NotifyToolCall.String()] != requests || counts[swarm.NotifyToolResult.String()] != requests ||
					counts[swarm.NotifyGenerationStarted.String()] != requests || counts[swarm.NotifyGenerationCompleted.String()] != requests ||
					counts[KindModelRetry]+counts[KindMaxIterations]+counts[swarm.NotifyError.String()] != 0 || counts[swarm.NotifyDone.String()] != 1 {
					t.Fatalf("unpaired report or extra model/terminal activity: %v", counts)
				}
				assertReportDecisions(t, e, turn, tc.wantReports, tc.quiet)
				initial := fixture.snapshot()[0]
				explained := false
				for _, tool := range initial.Tools {
					if tool.Function.Name == ToolReportSchedule {
						explained = strings.Contains(tool.Function.Description, "report_pending")
					}
				}
				if !explained || !strings.Contains(initial.Messages[0].Content, "report_pending") {
					t.Fatal("report acknowledgement is unexplained at the manager HTTP boundary")
				}
				if tc.quiet {
					if run.Status != store.ScheduleRunQuiet || run.Unread || got.Quiet != (trigger == "automatic") {
						t.Fatalf("quiet report changed visibility: turn=%+v run=%+v", got, run)
					}
				} else if run.Status != store.ScheduleRunFindings || !run.Unread || run.Summary != fmt.Sprintf("Observation %d", tc.wantReports) {
					t.Fatalf("scheduled findings were lost: %+v", run)
				}
			})
		}
	}
}

func assertReportDecisions(t *testing.T, e *Engine, turn *store.Turn, want int, quiet bool) {
	t.Helper()
	decisions, err := e.store.ListPendingScheduleAnswers(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	reports := 0
	for _, decision := range decisions {
		if decision.Kind == "report" {
			reports++
			if decision.State != "accepted" || decision.Payload != "" {
				t.Errorf("unsettled report decision %s (%s)", decision.ID, decision.State)
			}
		}
	}
	calls, err := e.store.ListLLMCalls(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	policies := 0
	for _, call := range calls {
		if call.AgentID == scheduleAnswerAgentID {
			policies++
		}
	}
	wantPolicies := want
	if quiet {
		wantPolicies = 0
	}
	if reports != want || policies != wantPolicies {
		t.Fatalf("report decisions=%d verification requests=%d, want %d/%d", reports, policies, want, wantPolicies)
	}
}

// Concurrent calls can win in either order. Each ID still needs a real
// result, but there is only one scheduled action and one verified report.
func TestParallelDuplicateReportsKeepBothReceiptsAndOneAction(t *testing.T) {
	e, fixture := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, req scheduleCompletionRequest) {
		if step > 1 {
			writeContextFlowReply(w, req.Stream, map[string]any{"content": ""}, "stop")
			return
		}
		var calls []any
		for i, id := range []string{"first", "second"} {
			calls = append(calls, map[string]any{"index": i, "id": id, "type": "function", "function": map[string]any{
				"name": ToolReportSchedule, "arguments": `{"findings":"An observation.","next_in_s":90}`,
			}})
		}
		writeContextFlowReply(w, req.Stream, map[string]any{"tool_calls": calls}, "tool_calls")
	})
	auditReportCadence(t, e)
	_, turn := startScheduleCompletionTurn(t, e, "automatic")
	got := waitForTurn(t, e, turn.ID)
	waitForScheduleRun(t, e, turn.ScheduleRunID)
	waitSettled(t, e, turn.ThreadID)
	if got.Status != store.TurnDone || len(fixture.snapshot()) != 1 || reportCadenceWrites(t, e) != 1 {
		t.Fatalf("parallel duplicate repeated work: %+v requests=%d actions=%d", got, len(fixture.snapshot()), reportCadenceWrites(t, e))
	}
	assertReportDecisions(t, e, turn, 1, false)
	events, err := e.store.ListTurnEvents(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	var original, alias, target string
	var results, reports int
	for _, ev := range events {
		switch ev.Kind {
		case KindScheduleReport:
			reports++
		case swarm.NotifyToolResult.String():
			results++
			var result struct {
				OK          bool   `json:"ok"`
				Pending     bool   `json:"report_pending"`
				Armed       bool   `json:"armed_this_turn"`
				DuplicateOf string `json:"duplicate_of"`
				Next        string `json:"next_run_at"`
			}
			if err := json.Unmarshal([]byte(ev.Text), &result); err != nil || !result.OK || !result.Pending || strings.Contains(ev.Text, "An observation.") {
				t.Fatalf("unexpected result for %s: %s", ev.ToolCallID, ev.Text)
			}
			if result.Armed && result.Next != "" && result.DuplicateOf == "" {
				original = ev.ToolCallID
			} else if !result.Armed && result.Next == "" {
				alias, target = ev.ToolCallID, result.DuplicateOf
			}
		}
	}
	if reports != 1 || results != 2 || original == "" || original != target || alias == "" || original == alias {
		t.Fatalf("parallel call receipts: reports=%d results=%d original=%q alias=%q target=%q", reports, results, original, alias, target)
	}
}

// The ticker must fire at the exact time in the original receipt. A new
// check is allowed to report the very same observation and interval again.
func TestDuplicateReportKeepsTheFirstDeadlineAndAllowsTheNextCheck(t *testing.T) {
	e, fixture := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, req scheduleCompletionRequest) {
		if step > 4 {
			writeContextFlowReply(w, req.Stream, map[string]any{"content": ""}, "stop")
			return
		}
		scriptedToolReply(w, req, fmt.Sprintf("report-%d", step), ToolReportSchedule, `{"findings":"Inspection completed.","next_in_s":90}`)
	})
	auditReportCadence(t, e)
	clk := &fakeClock{t: time.Now().UTC()}
	e.now = clk.Now
	th, err := e.CreateThread("deadline", "", "")
	if err != nil {
		t.Fatal(err)
	}
	schedule := armDueWake(t, e, clk, th.ID, 60)
	e.fireDueSchedules()
	first := onlyContextFlowTurn(t, e, th.ID)
	waitForTurn(t, e, first.ID)
	waitForScheduleRun(t, e, first.ScheduleRunID)
	waitSettled(t, e, th.ID)
	requests := fixture.snapshot()
	if len(requests) != 2 {
		t.Fatalf("first scheduled check consumed %d model requests", len(requests))
	}
	var receipt struct {
		Next time.Time `json:"next_run_at"`
	}
	if err := json.Unmarshal([]byte(scriptedToolReceipt(requests[1], "report-1")), &receipt); err != nil || receipt.Next.IsZero() {
		t.Fatalf("missing deadline: %v", err)
	}
	current, err := e.store.GetSchedule(schedule.ID)
	if err != nil || !current.NextRunAt.Equal(receipt.Next) || current.ArmedTurnID != first.ID {
		t.Fatalf("deadline moved after acknowledgement: receipt=%v schedule=%+v err=%v", receipt, current, err)
	}
	clk.Advance(receipt.Next.Sub(clk.Now()) - time.Millisecond)
	e.fireDueSchedules()
	if got := scheduleRuns(t, e, schedule.ID); len(got) != 1 {
		t.Fatalf("early tick fired: %+v", got)
	}
	clk.Advance(time.Millisecond)
	e.fireDueSchedules()
	runs := scheduleRuns(t, e, schedule.ID)
	if len(runs) != 2 || runs[1].TurnID == first.ID || runs[1].TurnID == "" {
		t.Fatalf("no new check at acknowledged time: %+v", runs)
	}
	next := waitForTurn(t, e, runs[1].TurnID)
	run := waitForScheduleRun(t, e, runs[1].ID)
	waitSettled(t, e, th.ID)
	if run.Status != store.ScheduleRunFindings || next.Status != store.TurnDone || len(fixture.snapshot()) != 4 || reportCadenceWrites(t, e) != 2 {
		t.Fatalf("new turn lost its independent report: run=%+v requests=%d actions=%d", run, len(fixture.snapshot()), reportCadenceWrites(t, e))
	}
	assertReportDecisions(t, e, first, 1, false)
	assertReportDecisions(t, e, next, 1, false)
}

// An independent schedule owns a separate run conversation. It must keep
// that identity and the same reporting boundary as a thread wake.
func TestDuplicateReportKeepsTheIndependentJobAndRunConversation(t *testing.T) {
	e, fixture := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, req scheduleCompletionRequest) {
		if step > 2 {
			writeContextFlowReply(w, req.Stream, map[string]any{"content": ""}, "stop")
			return
		}
		scriptedToolReply(w, req, fmt.Sprintf("independent-%d", step), ToolReportSchedule, `{"findings":"The inspection completed.","next_in_s":90}`)
	})
	origin, err := e.CreateThread("independent origin", "", "")
	if err != nil {
		t.Fatal(err)
	}
	schedule, err := e.CreateSchedule(ScheduleInput{
		Kind: store.ScheduleStandalone, OriginThreadID: origin.ID, EveryS: 120, Title: "Independent inspection",
		Prompt: "Inspect the current work.", CreatedBy: store.ScheduleCreatedManager,
	})
	if err != nil {
		t.Fatal(err)
	}
	auditReportCadence(t, e)
	turn, err := e.RunScheduleNow(schedule.ID)
	if err != nil {
		t.Fatal(err)
	}
	got := waitForTurn(t, e, turn.ID)
	run := waitForScheduleRun(t, e, turn.ScheduleRunID)
	waitSettled(t, e, turn.ThreadID)
	after, err := e.store.GetSchedule(schedule.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != store.TurnDone || run.Status != store.ScheduleRunFindings || run.ThreadID != turn.ThreadID ||
		turn.ThreadID == origin.ID || after.OriginThreadID != origin.ID || after.ArmedTurnID != turn.ID ||
		after.EveryS != 90 || len(fixture.snapshot()) != 2 || reportCadenceWrites(t, e) != 1 {
		t.Fatalf("independent repetition changed run or owner: schedule=%+v run=%+v requests=%d actions=%d", after, run, len(fixture.snapshot()), reportCadenceWrites(t, e))
	}
	assertReportDecisions(t, e, turn, 1, false)
}

// Responses transports tool and reasoning items separately. Both original
// items and the tool output must survive the trip to the second request.
func TestDuplicateReportWithRawResponsesItemsStopsAfterTheSecondCall(t *testing.T) {
	const finding = "The inspection has finished."
	var managers, checks atomic.Int32
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Input  []answerResponsesItem `json:"input"`
			Stream bool                  `json:"stream"`
			Tools  []json.RawMessage     `json:"tools"`
			Choice string                `json:"tool_choice"`
		}
		if r.URL.Path != "/responses" || r.Header.Get("Authorization") != "" || json.NewDecoder(r.Body).Decode(&req) != nil ||
			len(req.Input) == 0 || req.Input[0].Role != "system" || len(req.Input[0].Content) == 0 {
			t.Error("invalid isolated Responses request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		system := req.Input[0].Content[0].Text
		if system == scheduleAnswerPrompt {
			var candidate struct {
				Messages []string `json:"messages"`
			}
			if req.Stream || len(req.Tools) != 0 || req.Choice != "none" || len(req.Input) != 2 ||
				req.Input[1].Role != "user" || len(req.Input[1].Content) != 1 ||
				json.Unmarshal([]byte(req.Input[1].Content[0].Text), &candidate) != nil || len(candidate.Messages) != 1 || candidate.Messages[0] != finding {
				t.Error("unexpected report verification")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			checks.Add(1)
			writeAnswerResponses(w, false, []map[string]any{{"type": "message", "role": "assistant", "content": []map[string]any{{"type": "output_text", "text": `{"claims":[]}`}}}})
			return
		}
		step := managers.Add(1)
		if !req.Stream || len(req.Tools) == 0 || !strings.Contains(system, "## Waiting") || step > 2 {
			t.Error("unexpected request outside the two report calls")
			writeAnswerResponses(w, req.Stream, []map[string]any{{"type": "message", "role": "assistant", "content": []map[string]any{{"type": "output_text", "text": ""}}}})
			return
		}
		if step == 2 {
			var thought, call, receipt bool
			for _, item := range req.Input {
				thought = thought || item.Type == "reasoning" && item.EncryptedContent == "first-state"
				call = call || item.Type == "function_call" && item.CallID == "call-1" && item.Name == ToolReportSchedule
				receipt = receipt || item.Type == "function_call_output" && item.CallID == "call-1" && strings.Contains(item.Output, `"report_pending":true`)
			}
			if !thought || !call || !receipt {
				t.Errorf("incomplete Responses input: reasoning=%v call=%v receipt=%v", thought, call, receipt)
			}
		}
		args, _ := json.Marshal(map[string]string{"findings": finding})
		writeAnswerResponses(w, true, []map[string]any{
			{"type": "reasoning", "id": fmt.Sprintf("reason-%d", step), "encrypted_content": "first-state", "summary": []any{}},
			{"type": "function_call", "id": fmt.Sprintf("item-%d", step), "call_id": fmt.Sprintf("call-%d", step), "name": ToolReportSchedule, "arguments": string(args)},
		})
	}))
	t.Cleanup(endpoint.Close)
	e := newTestEngine(t)
	e.cfg.Swarm.AutoTitle, e.cfg.Memory.AutoReview = false, false
	e.cfg.Models.Providers[0] = config.Provider{ID: e.cfg.Models.Default, BaseURL: endpoint.URL, Model: "offline-schedule-responses", APIMode: config.APIModeResponses, ContextWindow: 128000}
	e.pool = provider.New(e.cfg)
	_, turn := startScheduleCompletionTurn(t, e, "automatic")
	got := waitForTurn(t, e, turn.ID)
	run := waitForScheduleRun(t, e, turn.ScheduleRunID)
	waitSettled(t, e, turn.ThreadID)
	if got.Status != store.TurnDone || run.Status != store.ScheduleRunFindings || run.Summary != finding || managers.Load() != 2 || checks.Load() != 1 {
		t.Fatalf("duplicate Responses report: status=%s error=%s managers=%d checks=%d", got.Status, got.Error, managers.Load(), checks.Load())
	}
	assertReportDecisions(t, e, turn, 1, false)
}

func auditReportCadence(t *testing.T, e *Engine) {
	t.Helper()
	if err := e.store.DB().Exec("CREATE TABLE report_rearms (next_run_at TEXT NOT NULL)").Error; err != nil {
		t.Fatal(err)
	}
	if err := e.store.DB().Exec("CREATE TRIGGER audit_rearms AFTER UPDATE OF every_s ON schedules BEGIN INSERT INTO report_rearms VALUES (NEW.next_run_at); END").Error; err != nil {
		t.Fatal(err)
	}
}

func reportCadenceWrites(t *testing.T, e *Engine) int {
	t.Helper()
	var count int64
	if err := e.store.DB().Table("report_rearms").Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	return int(count)
}
