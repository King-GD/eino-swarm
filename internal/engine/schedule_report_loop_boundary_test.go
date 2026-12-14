package engine

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/schema"
)

// Reaching the duplicate boundary yields to verification. It cannot make
// the finding public before Stop cancels the real verifier request.
func TestStopDuringDuplicateReportVerificationKeepsFindingsPrivate(t *testing.T) {
	entered, cancelled := make(chan struct{}), make(chan struct{})
	var managers, checks atomic.Int32
	const finding = "The result has changed."
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req scheduleCompletionRequest
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Messages) == 0 || req.Messages[0] == nil {
			t.Error("invalid verification fixture request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if req.Messages[0].Content == scheduleAnswerPrompt {
			var input struct {
				Messages []string `json:"messages"`
			}
			if checks.Add(1) != 1 || req.Stream || len(req.Tools) != 0 || req.ToolChoice != "none" ||
				len(req.Messages) != 2 || req.Messages[1] == nil || req.Messages[1].Role != "user" ||
				json.Unmarshal([]byte(req.Messages[1].Content), &input) != nil || len(input.Messages) != 1 || input.Messages[0] != finding {
				t.Error("unexpected candidate or repeated verification")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			close(entered)
			select {
			case <-r.Context().Done():
				close(cancelled)
			case <-time.After(15 * time.Second):
				t.Error("verification did not stop")
			}
			return
		}
		step := managers.Add(1)
		if step > 2 || len(req.Tools) == 0 || !strings.Contains(req.Messages[0].Content, "## Waiting") {
			t.Error("unexpected manager request after the duplicate")
			writeContextFlowReply(w, req.Stream, map[string]any{"content": ""}, "stop")
			return
		}
		args, _ := json.Marshal(map[string]string{"findings": finding})
		scriptedToolReply(w, req, fmt.Sprintf("pending-%d", step), ToolReportSchedule, string(args))
	}))
	t.Cleanup(endpoint.Close)
	e := newTestEngine(t)
	e.cfg.Swarm.AutoTitle, e.cfg.Memory.AutoReview = false, false
	e.cfg.Models.Providers[0].BaseURL = endpoint.URL
	e.cfg.Models.Providers[0].Model = "offline-stop-report"
	e.pool = provider.New(e.cfg)
	_, turn := startScheduleCompletionTurn(t, e, "run now")
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("the queued report did not enter verification")
	}
	if err := e.Interrupt(turn.ThreadID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("Stop did not cancel the request")
	}
	got := waitForTurn(t, e, turn.ID)
	waitSettled(t, e, turn.ThreadID)
	events, err := e.store.ListTurnEvents(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, ev := range events {
		counts[ev.Kind]++
	}
	if got.Status != store.TurnCancelled || got.Final != "" || managers.Load() != 2 || checks.Load() != 1 ||
		counts[swarm.NotifyToolResult.String()] != 2 || counts[KindScheduleReport]+counts[KindModelRetry] != 0 {
		t.Fatalf("stopped verification escaped to completion: status=%s managers=%d checks=%d events=%v", got.Status, managers.Load(), checks.Load(), counts)
	}
}

// A persisted refusal or broken receipt cannot prove that another call
// submitted the same finding. Legacy, unrelated and settled rows are not
// eligible for the current sequence.
func TestRestoredReportLoopRequiresAnOwnedSuccessfulReceipt(t *testing.T) {
	for _, mode := range []string{"invalid payload", "invalid receipt", "legacy identity", "settled", "pending"} {
		t.Run(mode, func(t *testing.T) {
			e := newTestEngine(t)
			th, _ := e.CreateThread("report recovery", "", "")
			turn := mustStoredTurn(t, e, th.ID, store.Turn{ScheduleContinue: true})
			rowID := turn.ID + ":original-report"
			state := "pending"
			var payload *string
			switch mode {
			case "invalid payload":
				bad := "{"
				payload = &bad
			case "invalid receipt":
				body, _ := json.Marshal(pendingScheduleAnswer{
					Version: 1, AnswerID: rowID, ToolCallID: "original-report", Text: []string{"Finding."},
					Events:     []store.Event{{ThreadID: th.ID, TurnID: turn.ID, Kind: KindScheduleReport}},
					ToolResult: `{"ok":false,"report_pending":true}`,
				})
				bad := string(body)
				payload = &bad
			case "legacy identity":
				rowID = "unlinked-receipt"
			case "settled":
				state = "accepted"
			}
			saveRestoreAnswer(t, e, turn, rowID, "report", state, payload)
			var sequence scheduleReportSequence
			_, _, failure := e.restorePendingScheduleAnswer(turn, &sequence)
			if strings.HasPrefix(mode, "invalid") {
				if failure == nil || failure.Code != "answer_restore_invalid" {
					t.Fatalf("invalid report became eligible for replay: %v", failure)
				}
			} else if failure != nil {
				t.Fatal(failure)
			}
			if (len(sequence.restored) != 0) != (mode == "pending") {
				t.Fatalf("restored the wrong report identities: %+v", sequence)
			}
			if mode == "pending" {
				// A prior process may have checkpointed an unknown tool
				// result before the actual receipt was durable.
				call := schema.ToolCall{ID: "original-report", Function: schema.FunctionCall{Name: ToolReportSchedule}}
				sequence.resume([]*schema.Message{
					schema.AssistantMessage("", []schema.ToolCall{call}),
					schema.ToolMessage(swarm.HandoffUnknownToolResult, call.ID),
					runtimeUserMessage(resumeCue),
				})
				if len(sequence.queued) != 0 || len(sequence.restored) != 0 {
					t.Fatal("an unresolved call was reused as a successful report")
				}
			}
		})
	}
}

// Interrupt a live model request after a real rearm. The replacement model
// issues a fresh call ID even though its input contains the committed result.
func TestRestartDuringReportLoopReusesThePendingFinding(t *testing.T) {
	t.Run("report was last", func(t *testing.T) { restartReportLoop(t, false) })
	t.Run("new work before restart", func(t *testing.T) { restartReportLoop(t, true) })
}

func restartReportLoop(t *testing.T, inspect bool) {
	clearTestEngineSeed(t)
	inflight := make(chan struct{})
	const arguments = `{"findings":"The inspection is complete.","next_in_s":90}`
	path := filepath.Join(t.TempDir(), "observation")
	if err := os.WriteFile(path, []byte("independent observation"), 0600); err != nil {
		t.Fatal(err)
	}
	readArgs, _ := json.Marshal(map[string]string{"file_path": path})
	const final = "The second inspection is complete."
	url, fixture := scheduleCompletionHTTPEndpoint(t, func(w http.ResponseWriter, r *http.Request, step int, req scheduleCompletionRequest) {
		if inspect && step == 2 {
			scriptedToolReply(w, req, "another-inspection", "read", string(readArgs))
			return
		}
		if inspect && step > 2 {
			step--
		}
		switch step {
		case 1:
			scriptedToolReply(w, req, "before-restart", ToolReportSchedule, arguments)
		case 2:
			if inspect && !strings.Contains(scriptedToolReceipt(req, "another-inspection"), "independent observation") {
				t.Error("new inspection never finished before restart")
			}
			close(inflight)
			<-r.Context().Done()
		case 3:
			if !strings.Contains(scriptedToolReceipt(req, "before-restart"), `"report_pending":true`) {
				t.Error("the resumed model did not receive the original report result")
			}
			scriptedToolReply(w, req, "after-restart", ToolReportSchedule, arguments)
		default:
			writeContextFlowReply(w, req.Stream, map[string]any{"content": final}, "stop")
		}
	})
	cfg := testEngineConfig(t, t.TempDir())
	cfg.Swarm.AutoTitle = false
	cfg.Memory.Enabled, cfg.Memory.AutoReview = false, false
	cfg.Models.Providers[0].BaseURL = url
	cfg.Models.Providers[0].Model = "offline-repeated-report"
	e := openRestartReplayEngine(t, cfg)
	auditReportCadence(t, e)
	schedule, turn := startScheduleCompletionTurn(t, e, "run now")
	select {
	case <-inflight:
	case <-time.After(10 * time.Second):
		t.Fatal("the original report never reached the manager")
	}
	original, err := e.store.GetSchedule(schedule.ID)
	if err != nil || original.ArmedTurnID != turn.ID {
		t.Fatalf("report action was not committed before restart: %+v %v", original, err)
	}
	next := coldRestartReplayEngine(t, e)
	if n, err := next.ResumeOrphanedTurns(); err != nil || n != 1 {
		t.Fatalf("resume report: n=%d error=%v", n, err)
	}
	got := waitForTurn(t, next, turn.ID)
	run := waitForScheduleRun(t, next, turn.ScheduleRunID)
	waitSettled(t, next, turn.ThreadID)
	wantRequests, wantReports, wantAliases := 3, 1, 1
	if inspect {
		wantRequests, wantReports, wantAliases = 5, 2, 0
		if got.Final != final {
			t.Errorf("lost the completion of the independent inspection: %q", got.Final)
		}
	}
	if got.Status != store.TurnDone || run.Status != store.ScheduleRunFindings || len(fixture.snapshot()) != wantRequests || reportCadenceWrites(t, next) != 1 {
		t.Fatalf("resumed check repeated work: turn=%+v run=%+v requests=%d actions=%d", got, run, len(fixture.snapshot()), reportCadenceWrites(t, next))
	}
	after, err := next.store.GetSchedule(schedule.ID)
	if err != nil || !after.NextRunAt.Equal(original.NextRunAt) {
		t.Fatalf("replacement changed the deadline: %+v %v", after, err)
	}
	if !inspect {
		assertReportDecisions(t, next, turn, 1, false)
	}
	events, err := next.store.ListTurnEvents(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	reports, aliases := 0, 0
	for _, ev := range events {
		if ev.Kind == KindScheduleReport {
			reports++
		}
		if ev.Kind == swarm.NotifyToolResult.String() && ev.ToolCallID == "after-restart" && strings.Contains(ev.Text, `"duplicate_of":"before-restart"`) {
			aliases++
		}
	}
	if reports != wantReports || aliases != wantAliases {
		t.Fatalf("recovery replaced an original finding: reports=%d duplicate receipts=%d", reports, aliases)
	}
}

// If guidance arrives while the duplicate is generated, it still has to
// reach the next HTTP request on this turn.
func TestDuplicateReportDoesNotConsumeNewHumanInput(t *testing.T) {
	inflight, proceed := make(chan struct{}), make(chan struct{})
	const instruction = "Include the latest observation."
	const final = "The updated check is complete."
	e, fixture := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, r *http.Request, step int, req scheduleCompletionRequest) {
		if step == 2 {
			close(inflight)
			select {
			case <-proceed:
			case <-r.Context().Done():
				return
			}
		}
		if step < 3 {
			scriptedToolReply(w, req, fmt.Sprintf("check-%d", step), ToolReportSchedule, `{"findings":"The result is unchanged."}`)
			return
		}
		last := req.Messages[len(req.Messages)-1]
		if last.Role != "user" || !strings.Contains(last.Content, instruction) {
			t.Errorf("missing human input: role=%s text=%q", last.Role, last.Content)
		}
		writeContextFlowReply(w, req.Stream, map[string]any{"content": final}, "stop")
	})
	_, turn := startScheduleCompletionTurn(t, e, "run now")
	select {
	case <-inflight:
	case <-time.After(10 * time.Second):
		t.Fatal("the duplicate was not requested")
	}
	err := e.Steer(turn.ThreadID, instruction)
	close(proceed)
	if err != nil {
		t.Fatal(err)
	}
	got := waitForTurn(t, e, turn.ID)
	waitForScheduleRun(t, e, turn.ScheduleRunID)
	waitSettled(t, e, turn.ThreadID)
	if got.Status != store.TurnDone || got.Final != final || len(fixture.snapshot()) != 3 || onlyContextFlowTurn(t, e, turn.ThreadID).ID != turn.ID {
		t.Fatalf("duplicate report swallowed guidance: turn=%+v calls=%d", got, len(fixture.snapshot()))
	}
}

// A refusal, mixed tool batch or new inspection requires another response.
// Changing the wait must still take effect even for the exact same finding.
func TestReportLoopGuardPreservesNewWorkAndScheduleChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "observation")
	if err := os.WriteFile(path, []byte("independent receipt"), 0600); err != nil {
		t.Fatal(err)
	}
	readArgs, _ := json.Marshal(map[string]string{"file_path": path})
	const same = `{"findings":"The result is unchanged.","next_in_s":90}`
	const final = "The check completed."
	for _, mode := range []string{"new inspection", "mixed batch", "refused interval", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			e, fixture := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, req scheduleCompletionRequest) {
				id := fmt.Sprintf("report-%d", step)
				switch step {
				case 1:
					scriptedToolReply(w, req, id, ToolReportSchedule, same)
				case 2:
					switch mode {
					case "new inspection":
						scriptedToolReply(w, req, "another-read", "read", string(readArgs))
					case "mixed batch":
						writeContextFlowReply(w, req.Stream, map[string]any{"tool_calls": []any{
							map[string]any{"index": 0, "id": id, "type": "function", "function": map[string]any{"name": ToolReportSchedule, "arguments": same}},
							map[string]any{"index": 1, "id": "another-read", "type": "function", "function": map[string]any{"name": "read", "arguments": string(readArgs)}},
						}}, "tool_calls")
					case "refused interval":
						scriptedToolReply(w, req, id, ToolReportSchedule, `{"findings":"The result is unchanged.","next_in_s":-1}`)
					case "cancel":
						scriptedToolReply(w, req, id, ToolReportSchedule, `{"findings":"The result is unchanged.","keep":false}`)
					}
				case 3:
					switch mode {
					case "new inspection", "mixed batch":
						if !strings.Contains(scriptedToolReceipt(req, "another-read"), "independent receipt") {
							t.Error("the new inspection was not executed")
						}
					case "refused interval":
						if !strings.Contains(scriptedToolReceipt(req, "report-2"), `"ok":false`) {
							t.Error("the invalid interval did not return its refusal")
						}
					}
					if mode == "new inspection" || mode == "refused interval" {
						scriptedToolReply(w, req, id, ToolReportSchedule, same)
						return
					}
					writeContextFlowReply(w, req.Stream, map[string]any{"content": final}, "stop")
				default:
					writeContextFlowReply(w, req.Stream, map[string]any{"content": final}, "stop")
				}
			})
			auditReportCadence(t, e)
			sch, turn := startScheduleCompletionTurn(t, e, "automatic")
			got := waitForTurn(t, e, turn.ID)
			waitForScheduleRun(t, e, turn.ScheduleRunID)
			waitSettled(t, e, turn.ThreadID)
			wantRequests := 3
			if mode == "new inspection" || mode == "refused interval" {
				wantRequests = 4
			}
			if got.Status != store.TurnDone || got.Final != final || len(fixture.snapshot()) != wantRequests || reportCadenceWrites(t, e) != 1 {
				t.Fatalf("early completion or replay: turn=%+v requests=%d actions=%d", got, len(fixture.snapshot()), reportCadenceWrites(t, e))
			}
			row, err := e.store.GetSchedule(sch.ID)
			if err != nil || (row.Status == store.ScheduleCancelled) != (mode == "cancel") {
				t.Fatalf("report lost the requested action: %+v %v", row, err)
			}
		})
	}
}
