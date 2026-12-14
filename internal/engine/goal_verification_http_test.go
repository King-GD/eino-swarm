package engine

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/schema"
)

// The user chose a local check. A confident model summary cannot close that
// goal when the check has never run.
func TestGoalVerificationRejectsCompletionWithoutRunningTheCheck(t *testing.T) {
	e, _ := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, req scheduleCompletionRequest) {
		if step == 1 {
			writeScheduleCompletionTool(w, req, ToolCompleteGoal, `{"summary":"The required check passed."}`)
			return
		}
		if step == 2 {
			for _, m := range req.Messages {
				if m.Role == schema.Tool && m.ToolCallID == "scheduled-completion-call" &&
					!strings.Contains(m.Content, `"ok":false`) {
					t.Errorf("manager received false completion confirmation: %s", m.Content)
				}
			}
		}
		writeContextFlowReply(w, req.Stream, map[string]any{"content": "The verification has not run."}, "stop")
	})
	e.cfg.Swarm.GoalMaxAutoTurns = 1
	e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false
	th, err := e.CreateThread("Verify a local output", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := e.StartTurn(th.ID, `/goal --verify "test -f verified-output" Produce the requested output.`)
	if err != nil {
		t.Fatal(err)
	}
	waitForTurn(t, e, turn.ID)
	th, err = e.Store().GetThread(th.ID)
	if err != nil {
		t.Fatal(err)
	}
	if th.GoalComplete {
		t.Fatal("the goal completed even though its required check never ran")
	}
	events, err := e.Store().ListTurnEvents(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.Kind == KindGoalComplete {
			t.Fatal("the rejected completion created a durable Done receipt")
		}
	}
}

func TestGoalVerificationRequiresCurrentSuccessfulWorkspaceExecution(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("the fixture uses a POSIX shell check")
	}
	const command = "printf 'run\\n' >> verification-runs && test -f verified-output"
	const execID = "read-back-exit"
	const completeID = "assert-goal-done"
	for _, tc := range []struct {
		name           string
		command        string
		file           bool
		extraArgs      map[string]any
		after          string
		sameBatch      bool
		dropResult     bool
		dropCompletion bool
		parallelAfter  bool
		worker         bool
		durableStop    bool
		enableSessions bool
		accept         bool
		semantic       bool
	}{
		{name: "legacy semantic goal", command: command, file: true, accept: true, semantic: true},
		{name: "successful", command: command, file: true, accept: true},
		{name: "completion Trace is absent", command: command, file: true, dropCompletion: true, accept: true},
		{name: "completion shares a batch with another call", command: command, file: true, parallelAfter: true},
		{name: "exec sessions enabled with an open goal", command: command, file: true, accept: true, enableSessions: true},
		{name: "nonzero exit", command: command},
		{name: "different command", command: "true", file: true},
		{name: "override environment", command: command, file: true, extraArgs: map[string]any{"env": map[string]string{"VERIFY_OVERRIDE": "1"}}},
		{name: "override working directory", command: command, file: true, extraArgs: map[string]any{"cwd": "alternate"}},
		{name: "changed after verification", command: command, file: true, after: "rm verified-output"},
		{name: "completion before result is known", command: command, file: true, sameBatch: true},
		{name: "execution receipt could not be committed", command: command, file: true, dropResult: true},
		{name: "delegated result remains uncollected", command: command, file: true, worker: true},
		{name: "durable Stop precedes cancellation", command: command, file: true, durableStop: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			completeRound := 2
			if tc.after != "" {
				completeRound++
			}
			if tc.sameBatch {
				completeRound--
			}
			var e *Engine
			var threadID string
			e, fixture := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, r *http.Request, step int, req scheduleCompletionRequest) {
				if tc.enableSessions {
					for _, tool := range req.Tools {
						if tool.Function.Name == "wait_exec" || tool.Function.Name == "exec_status" {
							t.Error("an open goal unexpectedly received managed session observation tools")
						}
					}
				}
				if tc.durableStop && step == completeRound {
					target := &restartTarget{rt: e.runtimeFor(threadID), turnID: e.Status(threadID).TurnID}
					if err := e.writeRestartEvent(r.Context(), target, KindUserStopRequested, "Stop recorded before cancellation"); err != nil {
						t.Error(err)
					}
				}
				if tc.worker {
					if step == 1 {
						worker := goalVerificationFixtureTool(t, "delegated-inspection", "spawn_agent", map[string]any{
							"role": "inspector", "task": "Report the requested inspection.",
						})
						writeContextFlowReply(w, req.Stream, map[string]any{"tool_calls": []any{worker}}, "tool_calls")
						return
					}
					step--
				}
				if tc.semantic && step == 2 {
					scriptedToolReply(w, req, "semantic-progress", ToolGoalProgress, goalProgressWithReceipt(execID))
					return
				}
				if tc.semantic && step > 2 {
					step--
				}
				claim := map[string]any{"summary": "The output was verified."}
				if !tc.semantic {
					claim["verification_call_id"] = execID
				}
				complete := goalVerificationFixtureTool(t, completeID, ToolCompleteGoal, claim)
				switch {
				case step == 1:
					args := map[string]any{"command": tc.command}
					for name, value := range tc.extraArgs {
						args[name] = value
					}
					calls := []any{goalVerificationFixtureTool(t, execID, "exec", args)}
					if tc.sameBatch {
						complete["index"] = 1
						calls = append(calls, complete)
					}
					writeContextFlowReply(w, req.Stream, map[string]any{"tool_calls": calls}, "tool_calls")
				case step == completeRound:
					calls := []any{complete}
					if tc.parallelAfter {
						companion := goalVerificationFixtureTool(t, "later-companion", "exec", map[string]any{"command": "true"})
						companion["index"] = 1
						calls = append(calls, companion)
					}
					writeContextFlowReply(w, req.Stream, map[string]any{"tool_calls": calls}, "tool_calls")
				case step < completeRound:
					call := goalVerificationFixtureTool(t, "invalidate-verification", "exec", map[string]any{"command": tc.after})
					writeContextFlowReply(w, req.Stream, map[string]any{"tool_calls": []any{call}}, "tool_calls")
				default:
					writeContextFlowReply(w, req.Stream, map[string]any{"content": "The completion check has returned."}, "stop")
				}
			})
			e.cfg.Swarm.GoalMaxAutoTurns = 1
			e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false
			if tc.enableSessions {
				e.cfg.Tools.Enabled = []string{"exec_session"}
			}
			if tc.dropResult {
				err := e.Store().DB().Exec(`CREATE TRIGGER refuse_exec_verification BEFORE INSERT ON events
					WHEN NEW.kind = 'tool_result' AND NEW.tool_call_id = 'read-back-exit'
					BEGIN SELECT RAISE(ABORT, 'execution Trace insert rejected'); END`).Error
				if err != nil {
					t.Fatal(err)
				}
			}
			if tc.dropCompletion {
				if err := e.Store().DB().Exec(`CREATE TRIGGER refuse_completion_call_trace BEFORE INSERT ON events
					WHEN NEW.kind = 'tool_call' AND NEW.tool_call_id = 'assert-goal-done'
					BEGIN SELECT RAISE(ABORT, 'completion call Trace insert rejected'); END`).Error; err != nil {
					t.Fatal(err)
				}
			}
			th, err := e.CreateThread("Verify local output", "", "")
			if err != nil {
				t.Fatal(err)
			}
			threadID = th.ID
			workdir := e.WorkspaceDir(th.ID)
			if dir, changed := tc.extraArgs["cwd"].(string); changed {
				workdir = filepath.Join(workdir, dir)
				if err := os.Mkdir(workdir, 0700); err != nil {
					t.Fatal(err)
				}
			}
			if tc.file {
				if err := os.WriteFile(filepath.Join(workdir, "verified-output"), []byte("expected output\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			declared, err := json.Marshal(command)
			if err != nil {
				t.Fatal(err)
			}
			goal := "/goal --verify " + string(declared) + " Produce the required output."
			if tc.semantic {
				goal = "/goal Produce the required output."
			}
			turn, err := e.StartTurn(th.ID, goal)
			if err != nil {
				t.Fatal(err)
			}
			if done := waitForTurn(t, e, turn.ID); done.Status != store.TurnDone && !tc.durableStop {
				t.Fatalf("turn failed instead of returning a completion decision: %+v", done)
			}
			th, err = e.Store().GetThread(th.ID)
			if err != nil || th.GoalComplete != tc.accept {
				events, _ := e.Store().ListTurnEvents(turn.ID)
				var receipts []string
				for _, event := range events {
					if event.Kind == "tool_call" || event.Kind == "tool_result" {
						receipts = append(receipts, event.Text)
					}
				}
				t.Fatalf("goal complete = %t, want %t, err=%v; tool events: %q", th != nil && th.GoalComplete, tc.accept, err, receipts)
			}
			events, err := e.Store().ListTurnEvents(turn.ID)
			if err != nil {
				t.Fatal(err)
			}
			if tc.dropCompletion {
				for _, event := range events {
					if event.Kind == "tool_call" && event.ToolCallID == completeID {
						t.Fatal("the completion call was written despite failed Trace storage")
					}
				}
			}
			if !tc.semantic {
				assertGoalVerificationEvents(t, events, execID, completeID, tc.accept)
			}
			if tc.command == command {
				runs, err := os.ReadFile(filepath.Join(workdir, "verification-runs"))
				if err != nil || string(runs) != "run\n" {
					t.Fatalf("verification should be executed once by the actual tool: %q, %v", runs, err)
				}
			}
			wantRequests := 3
			if tc.semantic {
				wantRequests++
			}
			if tc.accept && len(fixture.snapshot()) != wantRequests {
				t.Fatalf("expected %d manager requests, got %d", wantRequests, len(fixture.snapshot()))
			}
		})
	}
}

func TestGoalVerificationRejectsReceiptFromAnEarlierTurn(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("the fixture uses a POSIX shell check")
	}
	const verifyID = "old-verification"
	const completeID = "completion-in-new-turn"
	e, _ := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, req scheduleCompletionRequest) {
		switch step {
		case 1:
			call := goalVerificationFixtureTool(t, verifyID, "exec", map[string]any{"command": "test -f artifact"})
			writeContextFlowReply(w, req.Stream, map[string]any{"tool_calls": []any{call}}, "tool_calls")
		case 3:
			call := goalVerificationFixtureTool(t, completeID, ToolCompleteGoal, map[string]any{"verification_call_id": verifyID})
			writeContextFlowReply(w, req.Stream, map[string]any{"tool_calls": []any{call}}, "tool_calls")
		default:
			writeContextFlowReply(w, req.Stream, map[string]any{"content": "The current work is recorded."}, "stop")
		}
	})
	e.cfg.Swarm.GoalMaxAutoTurns = 1
	e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false
	th, err := e.CreateThread("Check a local artifact twice", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.WorkspaceDir(th.ID), "artifact"), []byte("original output"), 0600); err != nil {
		t.Fatal(err)
	}
	old, err := e.StartTurn(th.ID, "Inspect the current artifact.")
	if err != nil {
		t.Fatal(err)
	}
	waitForTurn(t, e, old.ID)
	if err := os.Remove(filepath.Join(e.WorkspaceDir(th.ID), "artifact")); err != nil {
		t.Fatal(err)
	}
	turn, err := e.StartTurn(th.ID, `/goal --verify "test -f artifact" Re-create the requested artifact.`)
	if err != nil {
		t.Fatal(err)
	}
	waitForTurn(t, e, turn.ID)
	events, err := e.Store().ListTurnEvents(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertGoalVerificationEvents(t, events, verifyID, completeID, false)
}

func goalVerificationFixtureTool(t *testing.T, id, name string, input map[string]any) map[string]any {
	t.Helper()
	args, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	return map[string]any{"index": 0, "id": id, "type": "function", "function": map[string]any{"name": name, "arguments": string(args)}}
}

func assertGoalVerificationEvents(t *testing.T, events []store.Event, execID, completeID string, accepted bool) {
	t.Helper()
	var resultSeq int64
	var completion, decision string
	for _, ev := range events {
		switch {
		case ev.Kind == swarm.NotifyToolResult.String() && ev.ToolCallID == execID:
			resultSeq = ev.Seq
		case ev.Kind == swarm.NotifyToolResult.String() && ev.ToolCallID == completeID:
			decision = ev.Text
		case ev.Kind == KindGoalComplete:
			completion = ev.Text
		}
	}
	if !accepted {
		if completion != "" || !strings.Contains(decision, `"code":"goal_verification_required"`) {
			t.Fatalf("rejected proof was not reported precisely: completion=%q decision=%q", completion, decision)
		}
		return
	}
	var receipt struct {
		CallID string `json:"verification_call_id"`
		Seq    int64  `json:"verification_seq"`
	}
	if !strings.Contains(decision, `"ok":true`) || resultSeq == 0 || json.Unmarshal([]byte(completion), &receipt) != nil ||
		receipt.CallID != execID || receipt.Seq != resultSeq {
		t.Fatalf("completion lacks the exact execution receipt: completion=%q result sequence=%d decision=%q", completion, resultSeq, decision)
	}
}
