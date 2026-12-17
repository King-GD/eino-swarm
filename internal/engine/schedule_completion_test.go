package engine

import (
	"strings"
	"testing"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// A silent model must not turn an unperformed check into a quiet success.
func TestRunNowWithoutWorkOrReportFailsAfterOneContinuation(t *testing.T) {
	provider.SetMockScheduleSilent(true)
	t.Cleanup(func() { provider.SetMockScheduleSilent(false) })
	e := newTestEngine(t)
	clk := newScheduleClock()
	e.now = clk.Now
	th, _ := e.CreateThread("", "", "")
	sch := armDueWake(t, e, clk, th.ID, 60)
	turn, err := e.RunScheduleNow(sch.ID)
	if err != nil {
		t.Fatal(err)
	}
	waitForTurn(t, e, turn.ID)
	got, _ := e.Store().GetTurn(turn.ID)
	run := waitForScheduleRun(t, e, turn.ScheduleRunID)
	if got.Status != store.TurnError || !strings.Contains(got.Error, "scheduled check") || run.Status != store.ScheduleRunError || !run.Unread {
		t.Fatalf("unperformed check must visibly fail: turn=%+v run=%+v", got, run)
	}
	events, _ := e.Store().ListTurnEvents(turn.ID)
	retries := 0
	for _, ev := range events {
		if ev.Kind == KindModelRetry {
			retries++
		}
	}
	if retries != 1 {
		t.Fatalf("continuations=%d, want exactly one", retries)
	}
	calls, _ := e.Store().ListLLMCalls(turn.ID)
	managers := 0
	for _, call := range calls {
		if call.AgentID == "manager" {
			managers++
		}
	}
	if managers != 2 {
		t.Fatalf("manager calls=%d, want bounded two", managers)
	}
}

// A free-form final answer cannot be classified as an acknowledgement by its
// wording. The model's terminal text must remain a valid completion channel.
func TestScheduledTextResultCompletesInOneManagerRequest(t *testing.T) {
	for _, mode := range []string{"once", "always"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("ZWAI_MOCK_SCHEDULE_ACK", mode)
			e := newTestEngine(t)
			clk := newScheduleClock()
			e.now = clk.Now
			th, _ := e.CreateThread("", "", "")
			sch := armDueWake(t, e, clk, th.ID, 60)
			turn, err := e.RunScheduleNow(sch.ID)
			if err != nil {
				t.Fatal(err)
			}
			got := waitForTurn(t, e, turn.ID)
			run := waitForScheduleRun(t, e, turn.ScheduleRunID)
			if got.Status != store.TurnDone || run.Status != store.ScheduleRunFindings || !run.Unread || strings.TrimSpace(got.Final) == "" || run.Summary != got.Final {
				t.Fatalf("text result must finish normally: turn=%+v run=%+v", got, run)
			}
			events, _ := e.Store().ListTurnEvents(turn.ID)
			for _, event := range events {
				if event.Kind == KindModelRetry || event.Kind == KindScheduleReport || event.Kind == swarm.NotifyToolResult.String() {
					t.Fatalf("terminal text caused extra activity: %+v", event)
				}
			}
			calls, err := e.Store().ListLLMCalls(turn.ID)
			if err != nil {
				t.Fatal(err)
			}
			managers := 0
			for _, call := range calls {
				if call.AgentID == swarm.DefaultManagerID {
					managers++
				}
			}
			if managers != 1 {
				t.Fatalf("terminal text manager calls=%d, want one; calls=%+v", managers, calls)
			}
			turns, _ := e.Store().ListTurns(th.ID)
			if len(turns) != 1 {
				t.Fatalf("turns=%d, want one", len(turns))
			}
		})
	}
}

func TestScheduledChecksReuseTheWorkerRegistryAcrossWakes(t *testing.T) {
	// Hold both worker requests until the second manager has finished. A
	// timer can let a worker finish naturally before the first observation.
	e, f := newScheduleOwnershipEngine(t, "reviewer")
	clk := newScheduleClock()
	e.now = clk.Now
	th, err := e.CreateThread("Recurring inspection", "", "")
	if err != nil {
		t.Fatal(err)
	}
	sch := armDueWake(t, e, clk, th.ID, 60)
	rt := e.runtimeFor(th.ID)
	var original *swarm.Registry
	workers := make(map[string]bool)
	for i := range 2 {
		if i == 1 {
			f.setMode(2) // Report again without spawning replacements.
		}
		turn, err := e.RunScheduleNow(sch.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got := waitForTurn(t, e, turn.ID); got.Status != store.TurnDone {
			t.Fatalf("check %d: status=%s error=%s", i+1, got.Status, got.Error)
		}
		if run := waitForScheduleRun(t, e, turn.ScheduleRunID); run.Status != store.ScheduleRunFindings {
			t.Fatalf("check %d: report status=%s", i+1, run.Status)
		}
		ordinaryEventually(t, func() bool { return f.workers.Load() >= 2 }, "worker requests did not reach the HTTP adapter")
		rt.mu.Lock()
		reg := rt.parked
		rt.mu.Unlock()
		if reg == nil || (i == 1 && reg != original) || hasKind(t, e, th.ID, KindCleanup) {
			t.Fatalf("check %d did not retain the original registry", i+1)
		}
		original = reg
		progress := reg.Progress()
		if len(progress) != 2 || f.workers.Load() != 2 || e.Status(th.ID).Workers != 2 || len(f.cancelled) > 0 {
			t.Fatalf("check %d: workers=%+v requests=%d cancelled=%d", i+1, progress, f.workers.Load(), len(f.cancelled))
		}
		for _, worker := range progress {
			if worker.AgentID == "" || !worker.Running || worker.Err != "" || i == 1 && !workers[worker.AgentID] {
				t.Fatalf("check %d changed the live workers: %+v", i+1, progress)
			}
			workers[worker.AgentID] = true
		}
	}

	close(f.finish)
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		events, err := e.Replay(th.ID, 0)
		if err != nil {
			t.Fatal(err)
		}
		finished := make(map[string]bool)
		for _, ev := range events {
			if ev.Kind != swarm.NotifyFinished.String() {
				continue
			}
			if !workers[ev.AgentID] || finished[ev.AgentID] || ev.Err != "" {
				t.Fatalf("unexpected worker completion: id=%q err=%q", ev.AgentID, ev.Err)
			}
			finished[ev.AgentID] = true
		}
		if len(finished) == 2 && e.Status(th.ID).Workers == 0 && f.workers.Load() == 2 && len(f.cancelled) == 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("original workers did not finish cleanly: progress=%+v requests=%d cancelled=%d", original.Progress(), f.workers.Load(), len(f.cancelled))
}

func TestOrdinaryTurnDoesNotRequireScheduledEvidence(t *testing.T) {
	provider.SetMockScheduleSilent(true)
	t.Cleanup(func() { provider.SetMockScheduleSilent(false) })
	e := newTestEngine(t)
	th, _ := e.CreateThread("", "", "")
	turn, err := e.StartTurn(th.ID, "Answer briefly.")
	if err != nil {
		t.Fatal(err)
	}
	got := waitForTurn(t, e, turn.ID)
	if got.Status != store.TurnDone {
		t.Fatalf("ordinary empty answer changed: %+v", got)
	}
	calls, _ := e.Store().ListLLMCalls(turn.ID)
	managers := 0
	for _, call := range calls {
		if call.AgentID == "manager" {
			managers++
		}
	}
	if managers != 1 {
		t.Fatalf("manager calls=%d, want one", managers)
	}
}

func TestScheduledOutputRecordedAcceptsTextWithoutClassifyingItsMeaning(t *testing.T) {
	for _, tc := range []struct {
		name   string
		events []store.Event
		final  string
		want   bool
	}{
		{"none", nil, "", false},
		{"whitespace", nil, " \n\t\u3000", false},
		{"short English", nil, "OK", true},
		{"short Chinese", nil, "好", true},
		{"long text", nil, strings.Repeat("The recorded result is available. ", 200), true},
		{"historical text is not the current final", []store.Event{{Kind: "agent_message", Text: "Earlier output."}}, "", false},
		{"quiet report", []store.Event{{Kind: KindScheduleReport, Text: `{"findings":""}`}}, "", true},
		{"tool", []store.Event{{Kind: "tool_result", AgentID: "worker", Text: "ok"}}, "", true},
		{"failed tool", []store.Event{{Kind: "tool_result", Err: "permission denied"}}, "", true},
		{"retry cleanup", []store.Event{{Kind: "tool_result", Text: modelRetryToolResult, Err: modelRetryToolResult}}, "", false},
		{"real tool with matching text", []store.Event{{Kind: "tool_result", Text: modelRetryToolResult}}, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := scheduledOutputRecorded(tc.events, tc.final); got != tc.want {
				t.Fatalf("got=%v want=%v", got, tc.want)
			}
		})
	}
}
