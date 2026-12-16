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

// Each report is an independent publication candidate. One false scheduling
// claim cannot hide another completed inspection or replay its committed rearm.
func TestScheduledReportsAreAdmittedIndependentlyOfOtherClaims(t *testing.T) {
	const finding = "The inspection found an updated state."
	const falseReportA = "A new check missing-report-a is armed every 77 seconds."
	const falseReportB = "A new check missing-report-b is armed every 77 seconds."
	const falseFinal = "A new check missing-final is armed every 77 seconds."
	const safeFinal = "The current inspection is complete."
	const armedFinal = "The current inspection is complete. I rearmed the check in this conversation every 90 seconds."
	for _, tc := range []struct {
		name                 string
		reports              []string
		final                string
		wantReport           bool
		wantStatus           string
		finalChecks          int32
		corrections          int
		duplicate            bool
		refuseRejectionWrite bool
	}{
		{name: "findings-survive-final-refusal", reports: []string{finding}, final: falseFinal, wantReport: true, wantStatus: store.TurnError, finalChecks: 2, corrections: 1},
		{name: "unsupported-report-cannot-discard-an-independent-safe-final", reports: []string{falseReportA}, final: safeFinal, wantStatus: store.TurnDone, finalChecks: 1},
		{name: "unsupported-report-cannot-discard-a-final-supported-by-its-committed-action", reports: []string{falseReportA}, final: armedFinal, wantStatus: store.TurnDone, finalChecks: 1},
		{name: "findings-survive-two-report-refusals", reports: []string{falseReportA, falseReportB, finding}, final: falseFinal, wantReport: true, wantStatus: store.TurnError, finalChecks: 2, corrections: 1},
		{name: "duplicate-cannot-bypass-report-verification", reports: []string{falseReportA, falseReportA}, duplicate: true, final: safeFinal, wantStatus: store.TurnDone, finalChecks: 1, corrections: 1},
		{name: "report-storage-failure-blocks-publication", reports: []string{falseReportA}, final: safeFinal, wantStatus: store.TurnError, refuseRejectionWrite: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var managers, policies, finalChecks atomic.Int32
			endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					Messages []*schema.Message `json:"messages"`
					Stream   bool              `json:"stream"`
					Tools    []any             `json:"tools"`
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
					t.Errorf("invalid offline request: %v", err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				system := req.Messages[0].Content
				if system == scheduleAnswerPrompt {
					policies.Add(1)
					if req.Stream || len(req.Tools) != 0 || len(req.Messages) != 2 {
						t.Error("report classifier escaped the tool-free HTTP boundary")
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					var input struct {
						Messages []string `json:"messages"`
					}
					if err := json.Unmarshal([]byte(req.Messages[1].Content), &input); err != nil || len(input.Messages) != 1 {
						t.Errorf("invalid report candidate: %+v %v", input, err)
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					claims := []any{}
					text := input.Messages[0]
					id := ""
					switch text {
					case falseReportA:
						id = "missing-report-a"
					case falseReportB:
						id = "missing-report-b"
					case falseFinal:
						id = "missing-final"
						finalChecks.Add(1)
					case armedFinal:
						claims = append(claims, map[string]any{"quote": "I rearmed the check in this conversation every 90 seconds.",
							"stance": "affirmed", "temporal": "current", "attribution": "assistant", "scope": "thread",
							"scope_quote": "in this conversation", "new": true, "every_s": 90})
						finalChecks.Add(1)
					case safeFinal:
						finalChecks.Add(1)
					case finding:
					default:
						t.Errorf("unrecognized private report candidate: %q", text)
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					if id != "" {
						claims = append(claims, map[string]any{"quote": text, "stance": "affirmed", "temporal": "current",
							"attribution": "assistant", "scope": "unspecified", "new": true, "schedule_id": id, "every_s": 77})
					}
					body, _ := json.Marshal(map[string]any{"claims": claims})
					writeContextFlowReply(w, false, map[string]any{"content": string(body)}, "stop")
					return
				}
				if strings.HasPrefix(system, "## Thread wake authorization classification") {
					writeContextFlowReply(w, false, map[string]any{"content": `{"decision":"unchanged","quote":""}`}, "stop")
					return
				}
				if !strings.Contains(system, "## Waiting") {
					t.Errorf("unexpected auxiliary model request: %q", system)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				step := int(managers.Add(1))
				if step <= len(tc.reports) {
					args, _ := json.Marshal(map[string]any{"findings": tc.reports[step-1], "next_in_s": 90})
					writeContextFlowReply(w, req.Stream, map[string]any{"tool_calls": []any{map[string]any{
						"index": 0, "id": fmt.Sprintf("report-%d", step), "type": "function", "function": map[string]any{
							"name": ToolReportSchedule, "arguments": string(args),
						},
					}}}, "tool_calls")
					return
				}
				if step > len(tc.reports)+2 {
					t.Errorf("report refusal requested another manager correction: %d", step)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				writeContextFlowReply(w, req.Stream, map[string]any{"content": tc.final}, "stop")
			}))
			t.Cleanup(endpoint.Close)
			e := newTestEngine(t)
			e.cfg.Swarm.AutoTitle = false
			e.cfg.Memory.AutoReview = false
			e.cfg.Models.Providers[0].BaseURL = endpoint.URL
			e.cfg.Models.Providers[0].Model = "offline-report-isolation"
			e.pool = provider.New(e.cfg)
			th, err := e.CreateThread("report publication isolation", "", "")
			if err != nil {
				t.Fatal(err)
			}
			sch, err := e.CreateSchedule(ScheduleInput{Kind: store.ScheduleThread, ThreadID: th.ID,
				EveryS: 120, Title: "Report publication isolation", Prompt: "Inspect the current state.", CreatedBy: store.ScheduleCreatedManager})
			if err != nil {
				t.Fatal(err)
			}
			if err := e.store.DB().Exec("CREATE TABLE report_isolation_actions (schedule_id TEXT NOT NULL)").Error; err != nil {
				t.Fatal(err)
			}
			if err := e.store.DB().Exec("CREATE TRIGGER audit_report_isolation AFTER UPDATE OF every_s ON schedules BEGIN INSERT INTO report_isolation_actions VALUES (NEW.id); END").Error; err != nil {
				t.Fatal(err)
			}
			wantError := "no_matching_schedule"
			if tc.refuseRejectionWrite {
				wantError = "answer_storage_failed"
				if err := e.store.DB().Exec(`CREATE TRIGGER fail_report_rejection BEFORE UPDATE OF state ON pending_schedule_answers
					WHEN OLD.kind = 'report' AND NEW.state = 'rejected' AND NEW.payload <> ''
					BEGIN SELECT RAISE(ABORT, 'report rejection storage unavailable'); END`).Error; err != nil {
					t.Fatal(err)
				}
			}
			sub := e.Subscribe(th.ID)
			defer sub.Close()
			turn, err := e.RunScheduleNow(sch.ID)
			if err != nil {
				t.Fatal(err)
			}
			got := waitForTurn(t, e, turn.ID)
			waitSettled(t, e, th.ID)
			if got.Status != tc.wantStatus || tc.wantStatus == store.TurnError && (got.Final != "" || !strings.Contains(got.Error, wantError)) || tc.wantStatus == store.TurnDone && got.Final != tc.final {
				t.Fatalf("wrong report/final admission: %+v", got)
			}
			wantManagers, wantVerifications := len(tc.reports)+1+tc.corrections, len(tc.reports)
			if tc.duplicate {
				// No manager final precedes the correction, and the duplicate
				// has no second private candidate to verify.
				wantManagers--
				wantVerifications--
			}
			if managers.Load() != int32(wantManagers) || scheduleAnswerRetryCount(t, e, turn.ID) != tc.corrections {
				t.Fatalf("a distinct report changed the final's correction budget: managers=%d policy=%d", managers.Load(), policies.Load())
			}
			if finalChecks.Load() != tc.finalChecks || policies.Load() != int32(wantVerifications)+tc.finalChecks {
				t.Fatalf("the independent final was not verified exactly when expected: final=%d all=%d", finalChecks.Load(), policies.Load())
			}
			row, err := e.store.GetSchedule(sch.ID)
			if err != nil || row.Status != store.ScheduleActive || row.EveryS != 90 || row.DelayS != 0 || row.ArmedTurnID != turn.ID || row.NextRunAt.IsZero() {
				t.Fatalf("report refusal changed committed scheduling: %+v %v", row, err)
			}
			var actions int64
			// Different findings share the first committed interval in this turn.
			if err := e.store.DB().Table("report_isolation_actions").Count(&actions).Error; err != nil || actions != 1 {
				t.Fatalf("report admission repeated a schedule action: count=%d error=%v", actions, err)
			}
			owner, err := e.store.GetThread(th.ID)
			if err != nil || owner.GoalBlocked {
				t.Fatalf("a claim refusal became an external goal blocker: %+v %v", owner, err)
			}
			events, err := e.store.ListTurnEvents(turn.ID)
			if err != nil {
				t.Fatal(err)
			}
			var live []store.Event
			for {
				select {
				case event := <-sub.C:
					live = append(live, event)
				default:
					goto drained
				}
			}
		drained:
			for _, observed := range [][]store.Event{events, live} {
				published := 0
				finals := 0
				for _, event := range observed {
					if event.Kind == KindScheduleReport {
						var report struct {
							Findings string `json:"findings"`
						}
						if json.Unmarshal([]byte(event.Text), &report) != nil || report.Findings != finding {
							t.Fatalf("unsupported report reached public output: %+v", event)
						}
						published++
					}
					if event.Kind == "agent_message" && event.Text == tc.final {
						finals++
					}
					if event.Kind == "agent_message" || event.Kind == "delta" || event.Kind == "done" || event.Kind == "error" {
						for _, withheld := range []string{falseReportA, falseReportB, falseFinal} {
							if strings.Contains(event.Text, withheld) {
								t.Fatalf("unsupported prose reached public output: %+v", event)
							}
						}
					}
				}
				want := 0
				if tc.wantReport {
					want = 1
				}
				if published != want {
					t.Fatalf("completed findings lost or duplicated: got %d report events, want %d", published, want)
				}
				wantFinals := 0
				if tc.wantStatus == store.TurnDone {
					wantFinals = 1
				}
				if finals != wantFinals {
					t.Fatalf("final delivered %d times, want %d", finals, wantFinals)
				}
			}
			replay := replayDump(t, e, th.ID)
			if strings.Contains(replay, falseReportA) || strings.Contains(replay, falseReportB) ||
				(tc.wantStatus == store.TurnDone && !strings.Contains(replay, tc.final)) {
				t.Fatal("independent report and final decisions changed in replay")
			}
			pending, err := e.store.ListPendingScheduleAnswers(turn.ID)
			if err != nil {
				t.Fatal(err)
			}
			for _, candidate := range pending {
				if candidate.State == "pending" || candidate.Payload != "" || candidate.RetryAt.After(time.Now()) {
					t.Fatalf("terminal turn retained a private candidate: %+v", candidate)
				}
			}
		})
	}
}
