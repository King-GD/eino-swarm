package engine

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"

	"github.com/cloudwego/eino/schema"
)

func TestGoalVerificationExecRunsTheDeclaredCommandExactly(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("the fixture uses a POSIX shell function")
	}
	// Observe the actual operand without waiting for a real sleep or trusting
	// what the tool prints about its invocation.
	const command = "sleep() { printf '%s\\n' \"$1\" >> observed-sleep; }; sleep 6"
	const execID = "observe-exact-command"
	const completeID = "complete-exact-goal"
	for _, scope := range []struct {
		name     string
		verified bool
		observed string
		requests int
	}{
		{name: "ordinary exec", observed: "2\n", requests: 2},
		{name: "verified goal", verified: true, observed: "6\n", requests: 3},
	} {
		t.Run(scope.name, func(t *testing.T) {
			e, fixture := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, req scheduleCompletionRequest) {
				switch {
				case step == 1:
					call := goalVerificationFixtureTool(t, execID, "exec", map[string]any{"command": command})
					writeContextFlowReply(w, req.Stream, map[string]any{"tool_calls": []any{call}}, "tool_calls")
				case step == 2 && scope.verified:
					call := goalVerificationFixtureTool(t, completeID, ToolCompleteGoal, map[string]any{"verification_call_id": execID})
					writeContextFlowReply(w, req.Stream, map[string]any{"tool_calls": []any{call}}, "tool_calls")
				default:
					writeContextFlowReply(w, req.Stream, map[string]any{"content": "The execution result is available."}, "stop")
				}
			})
			e.cfg.Swarm.GoalMaxAutoTurns = 1
			e.cfg.Swarm.Graph = false
			e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false
			thread, err := e.CreateThread("Exact local verification", "", "")
			if err != nil {
				t.Fatal(err)
			}
			input := "Record the command's observed operand."
			if scope.verified {
				encoded, err := json.Marshal(command)
				if err != nil {
					t.Fatal(err)
				}
				input = "/goal --verify " + string(encoded) + " " + input
			}
			turn, err := e.StartTurn(thread.ID, input)
			if err != nil {
				t.Fatal(err)
			}
			waitForTurn(t, e, turn.ID)
			log, err := os.ReadFile(filepath.Join(e.WorkspaceDir(thread.ID), "observed-sleep"))
			if err != nil || string(log) != scope.observed {
				t.Errorf("actual operand log = %q, want one invocation with %q, err=%v", log, scope.observed, err)
			}
			requests := fixture.snapshot()
			if len(requests) < 2 {
				t.Fatalf("the tool result never returned to the model: %d requests", len(requests))
			}
			var observedResult bool
			for _, message := range requests[1].Messages {
				if message.Role != schema.Tool || message.ToolCallID != execID {
					continue
				}
				observedResult = true
				var result struct {
					Command string `json:"full_command"`
				}
				if err := json.Unmarshal([]byte(message.Content), &result); err != nil {
					t.Fatal(err)
				}
				want := command
				if !scope.verified {
					want = strings.Replace(command, "sleep 6", "sleep 2", 1)
				}
				if result.Command != want {
					t.Errorf("receipt received by the model = %q, want actual command %q", result.Command, want)
				}
			}
			if !observedResult {
				t.Error("the execution receipt was absent from the next manager request")
			}
			persisted, err := e.Store().GetThread(thread.ID)
			if err != nil || persisted.GoalComplete != scope.verified || len(requests) != scope.requests {
				t.Fatalf("completion=%t, manager requests=%d (%v), want completion=%t and %d requests",
					persisted != nil && persisted.GoalComplete, len(requests), err, scope.verified, scope.requests)
			}
			if scope.verified {
				events, err := e.Store().ListTurnEvents(turn.ID)
				if err != nil {
					t.Fatal(err)
				}
				assertGoalVerificationEvents(t, events, execID, completeID, true)
			}
		})
	}
}
