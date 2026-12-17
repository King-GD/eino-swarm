package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

type scheduledResultHTTP struct {
	scheduleCompletionHTTP
	policyMu sync.Mutex
	policies []scheduleCompletionRequest
}

func (f *scheduledResultHTTP) checks() []scheduleCompletionRequest {
	f.policyMu.Lock()
	defer f.policyMu.Unlock()
	return append([]scheduleCompletionRequest(nil), f.policies...)
}

func scheduledResultEndpoint(t *testing.T, manager func(http.ResponseWriter, int, scheduleCompletionRequest), verdict func(int, scheduleCompletionRequest) string) (string, *scheduledResultHTTP) {
	t.Helper()
	f := &scheduledResultHTTP{}
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req scheduleCompletionRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
			t.Errorf("invalid request: %v", err)
			http.Error(w, "invalid", 400)
			return
		}
		system := req.Messages[0].Content
		if strings.HasPrefix(system, "## Schedule answer claims") {
			if len(req.Messages) != 2 || req.Stream || len(req.Tools) != 0 || req.ToolChoice == "required" {
				t.Errorf("policy request not isolated: messages=%d stream=%v tools=%d choice=%q", len(req.Messages), req.Stream, len(req.Tools), req.ToolChoice)
			}
			response := `{"claims":[]}`
			if strings.Contains(system, "\"scheduled_result\"") {
				f.policyMu.Lock()
				f.policies = append(f.policies, req)
				n := len(f.policies)
				f.policyMu.Unlock()
				response = verdict(n, req)
			}
			writeContextFlowReply(w, false, map[string]any{"content": response}, "stop")
			return
		}
		for _, tool := range req.Tools {
			if tool.Function.Name != "spawn_agent" {
				continue
			}
			f.mu.Lock()
			f.requests = append(f.requests, req)
			step := len(f.requests)
			f.mu.Unlock()
			manager(w, step, req)
			return
		}
		writeContextFlowReply(w, req.Stream, map[string]any{"content": "State recorded."}, "stop")
	}))
	t.Cleanup(endpoint.Close)
	return endpoint.URL, f
}

func newScheduledResultEngine(t *testing.T, manager func(http.ResponseWriter, int, scheduleCompletionRequest), verdict func(int, scheduleCompletionRequest) string) (*Engine, *scheduledResultHTTP) {
	t.Helper()
	url, f := scheduledResultEndpoint(t, manager, verdict)
	clearTestEngineSeed(t)
	cfg := testEngineConfig(t, t.TempDir())
	cfg.Models.Default = config.DefaultProviderID
	cfg.Models.Providers = []config.Provider{{ID: config.DefaultProviderID, BaseURL: url, Model: "fixture-check", ContextWindow: 128000}}
	cfg.Swarm.AutoTitle = false
	cfg.Swarm.ScheduleAnswerCheck = true
	cfg.Swarm.ScheduleAnswerModel = config.ScheduleAnswerChat
	cfg.Memory.Enabled, cfg.Memory.AutoReview = false, false
	return openRestartReplayEngine(t, cfg), f
}

func TestScheduledPreambleRejectedBeforePublicationAndPausedAcrossRestart(t *testing.T) {
	const withheld = "I will begin the inspection."
	e, f := newScheduledResultEngine(t, func(w http.ResponseWriter, _ int, req scheduleCompletionRequest) {
		for _, m := range req.Messages {
			if strings.Contains(m.Content, withheld) {
				t.Error("unaccepted answer was sent to the next manager")
			}
		}
		writeContextFlowReply(w, req.Stream, map[string]any{"content": withheld}, "stop")
	}, func(_ int, req scheduleCompletionRequest) string {
		var input struct {
			Messages []string `json:"messages"`
			Task     string   `json:"scheduled_task"`
		}
		if err := json.Unmarshal([]byte(req.Messages[1].Content), &input); err != nil || len(input.Messages) != 1 || input.Messages[0] != withheld || !strings.Contains(input.Task, scheduleWaitPrompt) {
			t.Errorf("missing private candidate or scheduled task: %v", err)
		}
		return `{"claims":[],"scheduled_result":"preamble_only"}`
	})
	clk := newScheduleClock()
	e.now = clk.Now
	th, err := e.CreateThread("Recurring observation", "", "")
	if err != nil {
		t.Fatal(err)
	}
	sch := armDueWake(t, e, clk, th.ID, 60)
	for i := 1; i <= 4; i++ {
		if i == 2 {
			e = coldRestartReplayEngine(t, e)
			e.now = clk.Now
		}
		var turn *store.Turn
		if i == 1 {
			e.fireDueSchedules()
			turn = onlyContextFlowTurn(t, e, th.ID)
		} else {
			turn, err = e.RunScheduleNow(sch.ID)
			if err != nil {
				t.Fatal(err)
			}
		}
		got := waitForTurn(t, e, turn.ID)
		run := waitForScheduleRun(t, e, turn.ScheduleRunID)
		if got.Status != store.TurnError || got.Final != "" || !strings.Contains(got.Error, "scheduled_preamble_only") || run.Status != store.ScheduleRunError || !run.Unread || run.Summary != got.Error {
			t.Fatalf("attempt %d: status=%q final=%q err=%q run=%q unread=%v", i, got.Status, got.Final, got.Error, run.Status, run.Unread)
		}
		trace, err := e.Store().ReadTurnTrace(context.Background(), turn.ID)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(trace)
		if strings.Contains(string(raw), withheld) || strings.Contains(replayDump(t, e, th.ID), withheld) {
			t.Fatal("private result leaked into trace or replay")
		}
		terminal := false
		for _, ev := range trace.Events {
			if ev.Kind == "done" || ev.Kind == "agent_message" || ev.Kind == KindModelRetry {
				t.Fatalf("unexpected event %s", ev.Kind)
			}
			if ev.Kind == "error" && ev.Err == got.Error {
				terminal = true
			}
		}
		if !terminal || len(f.snapshot()) != i || len(f.checks()) != i {
			t.Fatalf("terminal=%t manager=%d checks=%d", terminal, len(f.snapshot()), len(f.checks()))
		}
		state, err := e.GetSchedule(sch.ID)
		if err != nil {
			t.Fatal(err)
		}
		if (state.Status == store.SchedulePaused) != (i == 3) || strings.Contains(got.Error, "paused") != (i == 3) {
			t.Fatalf("attempt %d status %s err %q", i, state.Status, got.Error)
		}
		if i == 3 {
			clk.Advance(24 * time.Hour)
			e.fireDueSchedules()
			if _, err := e.RunScheduleNow(sch.ID); err == nil || len(scheduleRuns(t, e, sch.ID)) != 3 {
				t.Fatal("a paused check fired")
			}
			if _, err := e.PatchSchedule(sch.ID, store.ScheduleActive); err != nil {
				t.Fatal(err)
			}
		}
	}
	assertScheduleRequestsKeepToolsOptional(t, f.snapshot())
}

func TestScheduledResultUsesPolicyVerdictAndResetsOnSuccess(t *testing.T) {
	const candidate = "The next phase starts now."
	e, f := newScheduledResultEngine(t, func(w http.ResponseWriter, n int, req scheduleCompletionRequest) {
		prior := 0
		for _, m := range req.Messages {
			if m.Role == "assistant" && m.Content == candidate {
				prior++
			}
		}
		if prior != 0 && n != 4 || prior != 1 && n == 4 {
			t.Errorf("step %d replayed %d prior answers", n, prior)
		}
		writeContextFlowReply(w, req.Stream, map[string]any{"content": candidate}, "stop")
	}, func(n int, _ scheduleCompletionRequest) string {
		if n == 3 {
			return `{"claims":[],"scheduled_result":"answer"}`
		}
		return `{"claims":[],"scheduled_result":"preamble_only"}`
	})
	sch, turn := startScheduleCompletionTurn(t, e, "run now")
	for i, want := range []int{1, 2, 0, 1} {
		if i > 0 {
			var err error
			turn, err = e.RunScheduleNow(sch.ID)
			if err != nil {
				t.Fatal(err)
			}
		}
		got := waitForTurn(t, e, turn.ID)
		run := waitForScheduleRun(t, e, turn.ScheduleRunID)
		if run.PreambleStreak != want || (got.Status == store.TurnDone) != (want == 0) || (got.Final == candidate) != (want == 0) {
			t.Fatalf("attempt %d: status=%s streak=%d err=%s", i+1, got.Status, run.PreambleStreak, got.Error)
		}
	}
	if len(f.snapshot()) != 4 || len(f.checks()) != 4 {
		t.Fatal("unexpected model repetitions")
	}
}

func TestScheduledResultReviewDoesNotVetoToolReportsDisabledChecksOrHumanReplies(t *testing.T) {
	for _, mode := range []string{"report", "read", "ordinary", "disabled"} {
		t.Run(mode, func(t *testing.T) {
			const text = "An observation is available."
			path := filepath.Join(t.TempDir(), "input.txt")
			if err := os.WriteFile(path, []byte("observed-data"), 0600); err != nil {
				t.Fatal(err)
			}
			args, _ := json.Marshal(map[string]string{"file_path": path})
			e, f := newScheduledResultEngine(t, func(w http.ResponseWriter, n int, req scheduleCompletionRequest) {
				if n == 1 && mode == "report" {
					writeScheduleCompletionTool(w, req, ToolReportSchedule, `{"findings":""}`)
					return
				}
				if n == 1 && mode == "read" {
					writeScheduleCompletionTool(w, req, "read", string(args))
					return
				}
				writeContextFlowReply(w, req.Stream, map[string]any{"content": text}, "stop")
			}, func(_ int, _ scheduleCompletionRequest) string {
				t.Error("ineligible candidate was classified for a preamble")
				return `{"claims":[],"scheduled_result":"preamble_only"}`
			})
			if mode == "disabled" {
				e.cfg.Swarm.ScheduleAnswerCheck = false
			}
			var turn *store.Turn
			if mode == "ordinary" {
				th, err := e.CreateThread("Ordinary discussion", "", "")
				if err != nil {
					t.Fatal(err)
				}
				turn, err = e.StartTurn(th.ID, "Review the latest update.")
				if err != nil {
					t.Fatal(err)
				}
			} else {
				_, turn = startScheduleCompletionTurn(t, e, "run now")
			}
			got := waitForTurn(t, e, turn.ID)
			if got.Status != store.TurnDone || len(f.checks()) != 0 {
				t.Fatalf("status=%s err=%s policy=%d", got.Status, got.Error, len(f.checks()))
			}
			if mode == "read" || mode == "report" {
				requests := f.snapshot()
				if len(requests) != 2 {
					t.Fatalf("expected one tool round, requests=%d", len(requests))
				}
				found := false
				for _, m := range requests[1].Messages {
					if m.Role == "tool" && m.ToolCallID == "scheduled-completion-call" && (mode == "report" || strings.Contains(m.Content, "observed-data")) {
						found = true
					}
				}
				if !found {
					t.Fatal("no actual tool receipt")
				}
				run := waitForScheduleRun(t, e, turn.ScheduleRunID)
				if (run.Status == store.ScheduleRunQuiet) != (mode == "report") || run.PreambleStreak != 0 {
					t.Fatalf("run=%+v", run)
				}
			}
		})
	}
}

func TestScheduledResultMalformedReviewRetriesPrivateCandidateOnly(t *testing.T) {
	e, f := newScheduledResultEngine(t, func(w http.ResponseWriter, _ int, req scheduleCompletionRequest) {
		writeContextFlowReply(w, req.Stream, map[string]any{"content": "No change."}, "stop")
	}, func(n int, _ scheduleCompletionRequest) string {
		if n == 1 {
			return `{"claims":[]}`
		}
		return `{"claims":[],"scheduled_result":"answer"}`
	})
	useEngineBackoffClock(t, e)
	_, turn := startScheduleCompletionTurn(t, e, "run now")
	got := waitForTurn(t, e, turn.ID)
	run := waitForScheduleRun(t, e, turn.ScheduleRunID)
	if got.Status != store.TurnDone || run.PreambleStreak != 0 || len(f.snapshot()) != 1 || len(f.checks()) != 2 {
		t.Fatalf("status=%s err=%s calls=%d policies=%d", got.Status, got.Error, len(f.snapshot()), len(f.checks()))
	}
	events, _ := e.Store().ListTurnEvents(turn.ID)
	for _, ev := range events {
		if ev.Kind == KindModelBackoff && strings.Contains(ev.Text, `"detail":"scheduled_result"`) {
			return
		}
	}
	t.Fatal("missing structured invalid classification diagnostic")
}

// A model that only understands the previous claims protocol cannot silently
// publish a result or buy another manager window after each classifier budget.
func TestScheduledResultExhaustedReviewHoldsForHumanOnRecurringWake(t *testing.T) {
	t.Run("same process", func(t *testing.T) { checkExhaustedScheduledReview(t, false) })
	t.Run("cold restart", func(t *testing.T) { checkExhaustedScheduledReview(t, true) })
}

func checkExhaustedScheduledReview(t *testing.T, restart bool) {
	t.Helper()
	e, f := newScheduledResultEngine(t, func(w http.ResponseWriter, _ int, req scheduleCompletionRequest) {
		writeContextFlowReply(w, req.Stream, map[string]any{"content": "Pending review."}, "stop")
	}, func(n int, _ scheduleCompletionRequest) string {
		if n <= config.DefaultScheduleAnswerInvalids {
			return `{"claims":[]}`
		}
		return `{"claims":[],"scheduled_result":"answer"}`
	})
	useEngineBackoffClock(t, e)
	_, turn := startScheduleCompletionTurn(t, e, "automatic")
	defer func() { _ = e.Interrupt(turn.ThreadID) }()
	waitRestartState(t, func() bool {
		s := e.Status(turn.ThreadID)
		return s.AwaitingContinue || !s.Running || len(f.snapshot()) > 1
	})
	if !e.Status(turn.ThreadID).AwaitingContinue || len(f.snapshot()) != 1 || len(f.checks()) != config.DefaultScheduleAnswerInvalids {
		t.Fatalf("exhausted result check granted more automatic work: waiting=%t managers=%d checks=%d", e.Status(turn.ThreadID).AwaitingContinue, len(f.snapshot()), len(f.checks()))
	}
	if strings.Contains(replayDump(t, e, turn.ThreadID), "Pending review.") {
		t.Fatal("unclassified answer in replay")
	}
	if restart {
		oldPause := e.Status(turn.ThreadID).ContinuePauseID
		e = coldRestartReplayEngine(t, e)
		if count, err := e.ResumeOrphanedTurns(); err != nil || count != 1 {
			t.Fatalf("resumed=%d err=%v", count, err)
		}
		waitRestartState(t, func() bool {
			s := e.Status(turn.ThreadID)
			return s.AwaitingContinue || !s.Running || len(f.snapshot()) > 1
		})
		s := e.Status(turn.ThreadID)
		if !s.AwaitingContinue || s.ContinuePauseID == "" || s.ContinuePauseID == oldPause || len(f.snapshot()) != 1 || len(f.checks()) != config.DefaultScheduleAnswerInvalids {
			t.Fatalf("unexpected restored review state: waiting=%t managers=%d checks=%d", s.AwaitingContinue, len(f.snapshot()), len(f.checks()))
		}
		if err := e.ContinueTurnTarget(turn.ThreadID, true, ContinueTarget{TurnID: turn.ID, PauseID: oldPause}); err == nil {
			t.Fatal("stale pause resumed manager")
		}
	}
	if err := e.ContinueTurn(turn.ThreadID, true); err != nil {
		t.Fatal(err)
	}
	got := waitForTurn(t, e, turn.ID)
	run := waitForScheduleRun(t, e, turn.ScheduleRunID)
	if got.Status != store.TurnDone || run.PreambleStreak != 0 || len(f.snapshot()) != 2 || len(f.checks()) != config.DefaultScheduleAnswerInvalids+1 {
		t.Fatalf("human continuation: status=%s manager=%d policy=%d", got.Status, len(f.snapshot()), len(f.checks()))
	}
}
