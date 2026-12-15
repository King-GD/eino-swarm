package engine

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/schema"
)

// Retry keeps the turn ID. A failure earlier in its trace must not finish
// the new attempt when the engine hands off during a real command.
func TestRestartResumesARetriedTurnDuringToolExecution(t *testing.T) {
	if goruntime.GOOS != "darwin" && goruntime.GOOS != "linux" {
		t.Skip("managed exec requires a supported POSIX process owner")
	}
	const input = "Inspect the current state."
	const answer = "The saved operation has been checked."
	e, wire := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, req scheduleCompletionRequest) {
		switch step {
		case 1:
			writeHistoryTool(w, req, "finished", "exec", `{"command":"printf a >> started; printf saved-result"}`)
		case 2:
			http.Error(w, `{"error":{"message":"request refused","type":"invalid_request_error"}}`, http.StatusUnauthorized)
		case 3:
			writeScheduleCompletionTool(w, req, "exec", `{"command":"printf x >> started; sleep 30"}`)
		default:
			writeContextFlowReply(w, req.Stream, map[string]any{"content": answer}, "stop")
		}
	})
	e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false
	e.cfg.Swarm.ComposerPredictions = false
	th, err := e.CreateThread("Interrupted retry", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := e.StartTurn(th.ID, input)
	if err != nil {
		t.Fatal(err)
	}
	failed := waitForTurn(t, e, turn.ID)
	waitSettled(t, e, th.ID)
	if failed.Status != store.TurnError || len(wire.snapshot()) != 2 {
		t.Fatalf("first attempt status=%s error=%q", failed.Status, failed.Error)
	}
	retry, err := e.RetryFailedTurn(th.ID, turn.ID)
	if err != nil || retry.ID != turn.ID {
		t.Fatalf("retry=%+v err=%v", retry, err)
	}
	effect := filepath.Join(e.WorkspaceDir(th.ID), "started")
	waitRestartState(t, func() bool {
		data, err := os.ReadFile(effect)
		return err == nil && string(data) == "ax"
	})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if got, err := e.PrepareRestart(ctx); err != nil || !got.Ready || got.ThreadsCheckpointed != 1 {
		t.Fatalf("prepare=%+v err=%v", got, err)
	}
	if current, err := e.Store().GetTurn(turn.ID); err != nil || current.Status != store.TurnRunning || len(wire.snapshot()) != 3 {
		t.Fatalf("before replacement: turn=%+v err=%v", current, err)
	}
	next := restartedTestEngine(t, e)
	if err := next.Restore(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	got := waitForTurn(t, next, turn.ID)
	waitSettled(t, next, th.ID)
	requests := wire.snapshot()
	if got.Status != store.TurnDone || got.Final != answer || got.Error != "" || len(requests) != 4 {
		t.Fatalf("after replacement: status=%s error=%q original=%q manager requests=%d", got.Status, got.Error, failed.Error, len(requests))
	}
	users, saved, unknown := 0, 0, 0
	for _, m := range requests[3].Messages {
		if m.Role == schema.User && strings.Contains(m.Content, input) {
			users++
		}
		if m.Role == schema.Tool && m.ToolCallID == "finished" && strings.Contains(m.Content, "saved-result") {
			saved++
		}
		if m.Role == schema.Tool && m.ToolCallID == "scheduled-completion-call" && strings.Contains(m.Content, "outcome_unknown") {
			unknown++
		}
	}
	if users != 1 || saved != 1 || unknown != 1 {
		t.Fatalf("resumed input: users=%d prior results=%d unknown receipts=%d", users, saved, unknown)
	}
	if data, err := os.ReadFile(effect); err != nil || string(data) != "ax" {
		t.Fatalf("operation lost or repeated: %q %v", data, err)
	}
	events, err := next.Store().ListTurnEvents(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{KindUser, "error", KindFailureContinued, KindRestartReady, KindRestartResumed, "done"} {
		if count := countKind(events, kind); count != 1 {
			t.Errorf("%s occurrences=%d, want one", kind, count)
		}
	}
	if countKind(events, "tool_call") != 2 || countKind(events, "tool_result") != 2 {
		t.Fatal("expected a single call and receipt per command")
	}
}

// A failed attempt can already have a checkpoint from an earlier handoff.
// Ignore that old pause and pending tools, but never revive a stopped turn.
func TestRetriedTurnAfterCrashOnlyUsesTheLatestAttempt(t *testing.T) {
	const input = "Check the saved result."
	const stale = "superseded checkpoint"
	for _, tc := range []struct {
		name, kind, detail, status         string
		oldStop, stoppedCheckpoint, resume bool
	}{
		{name: "active", status: store.TurnDone, resume: true},
		{name: "new failure", kind: "error", detail: "later refusal", status: store.TurnError},
		{name: "completed", kind: "done", status: store.TurnDone},
		{name: "stopped", kind: KindUserStopRequested, status: store.TurnCancelled},
		{name: "durable stop before retry marker", oldStop: true, status: store.TurnCancelled},
		{name: "checkpoint stop", stoppedCheckpoint: true, status: store.TurnCancelled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, wire := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, _ int, req scheduleCompletionRequest) {
				writeContextFlowReply(w, req.Stream, map[string]any{"content": "Checked."}, "stop")
			})
			e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false
			e.cfg.Swarm.ComposerPredictions = false
			th, err := e.CreateThread("Retry recovery", "", "")
			if err != nil {
				t.Fatal(err)
			}
			turn := plantUnfinishedTurn(t, e, th.ID, input)
			record := func(kind, agent, detail string) {
				e.record(store.Event{ThreadID: th.ID, TurnID: turn.ID, Kind: kind, AgentID: agent, Err: detail})
			}
			e.record(store.Event{ThreadID: th.ID, TurnID: turn.ID, Kind: KindUser, AgentID: swarm.DefaultManagerID, Text: input})
			record("error", swarm.DefaultManagerID, "first failure")
			record(KindFailureContinued, swarm.DefaultManagerID, "")
			if tc.oldStop {
				record(KindUserStopRequested, swarm.DefaultManagerID, "")
			}
			appendParkedCheckpoint(t, e, th.ID, turn.ID, restartCheckpoint{
				Version: 1, Pause: "ask", HumanStopped: tc.stoppedCheckpoint,
				ManagerHistory: []*schema.Message{schema.UserMessage(stale)},
			})
			e.record(store.Event{ThreadID: th.ID, TurnID: turn.ID, Kind: "tool_call", AgentID: swarm.DefaultManagerID, ToolCallID: "early", Text: "exec({})"})
			record("error", swarm.DefaultManagerID, "superseded failure")
			record(KindFailureContinued, swarm.DefaultManagerID, "")
			record("error", "worker", "worker result")
			if tc.kind != "" {
				record(tc.kind, swarm.DefaultManagerID, tc.detail)
			}
			record(KindFailureContinued, "worker", "")
			next := restartedTestEngine(t, e)
			if err := next.Restore(t.Context(), nil); err != nil {
				t.Fatal(err)
			}
			got := waitForTurn(t, next, turn.ID)
			waitSettled(t, next, th.ID)
			if got.Status != tc.status || tc.kind == "error" && got.Error != tc.detail {
				t.Fatalf("status=%s error=%q", got.Status, got.Error)
			}
			events, err := next.Store().ListTurnEvents(turn.ID)
			if err != nil {
				t.Fatal(err)
			}
			requests := wire.snapshot()
			wantCalls := 0
			if tc.resume {
				wantCalls = 1
			}
			if len(requests) != wantCalls || countKind(events, KindResumed) != wantCalls || countKind(events, KindRestartResumed) != 0 {
				t.Fatalf("manager calls=%d resumed=%d checkpoint=%d", len(requests), countKind(events, KindResumed), countKind(events, KindRestartResumed))
			}
			if countKind(events, KindUser) != 1 || countKind(events, "tool_result") != 0 {
				t.Fatal("repeated user input or revived a call from a previous attempt")
			}
			if tc.resume {
				users := 0
				for _, m := range requests[0].Messages {
					if strings.Contains(m.Content, stale) {
						t.Fatal("manager used the old checkpoint")
					}
					if m.Role == schema.User && strings.Contains(m.Content, input) {
						users++
					}
				}
				if users != 1 {
					t.Fatalf("original input present %d times", users)
				}
			}
			if cp := next.checkpointForTurn(turn.ID); cp != nil && !cp.HumanStopped {
				t.Fatal("a checkpoint before the retry was reused")
			}
		})
	}
}

// A released manager whose terminal writes both failed has no live owner.
// An older attempt's durable error must not authorize replacing the engine.
func TestRestartRefusesARetryWithNoCurrentTerminalReceipt(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("Released retry", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := plantUnfinishedTurn(t, e, th.ID, "Verify saved work.")
	rt := e.runtimeFor(th.ID)
	rt.turnID = turn.ID
	for _, kind := range []string{"error", KindFailureContinued} {
		e.record(store.Event{ThreadID: th.ID, TurnID: turn.ID, Kind: kind, AgentID: swarm.DefaultManagerID})
	}
	if status, err := e.PrepareRestart(t.Context()); status.Ready || !errors.Is(err, ErrRestartUnpersistedTurn) {
		t.Fatalf("superseded receipt allowed handoff: status=%+v err=%v", status, err)
	}
}
