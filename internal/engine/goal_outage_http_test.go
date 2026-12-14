package engine

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestGoalRetriesAnUnavailableModelWithoutCallingItIdle(t *testing.T) {
	e, f := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, req scheduleCompletionRequest) {
		if step == 1 || step > 2+modelErrorRetries {
			writeContextFlowReply(w, req.Stream, map[string]any{"content": "The request returned."}, "stop")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		fmt.Fprint(w, `{"error":{"message":"temporarily unavailable","type":"server_error","code":"502"}}`)
	})
	useEngineBackoffClock(t, e)
	e.cfg.Swarm.GoalMaxAutoTurns = 5
	e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false
	th, err := e.CreateThread("Automatic service recovery", "", "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.StartTurn(th.ID, "/goal Finish all required work.")
	if err != nil {
		t.Fatal(err)
	}
	end := time.Now().Add(10 * time.Second)
	for time.Now().Before(end) {
		current, err := e.Store().GetThread(th.ID)
		if err != nil {
			t.Fatal(err)
		}
		if current.GoalBlocked || current.GoalCapped || current.GoalIdle || current.GoalComplete {
			turns, err := e.Store().ListTurns(th.ID)
			if err != nil {
				t.Fatal(err)
			}
			if !current.GoalIdle || current.GoalBlocked || len(turns) != 3 || turns[1].Status != store.TurnError || !strings.Contains(turns[1].Error, "502") || turns[2].Status != store.TurnDone || len(f.snapshot()) != 3+modelErrorRetries {
				t.Fatalf("expected a single idle hold after recovery, got requests=%d turns=%d idle=%t capped=%t blocked=%t last=%s", len(f.snapshot()), len(turns), current.GoalIdle, current.GoalCapped, current.GoalBlocked, turns[len(turns)-1].Status)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no terminal decision after %d requests", len(f.snapshot()))
}

func TestGoalCapsConsecutiveModelOutagesWithTheirOwnReason(t *testing.T) {
	e, f := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, req scheduleCompletionRequest) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprint(w, `{"error":{"message":"temporarily unavailable","type":"server_error","code":"503"}}`)
	})
	useEngineBackoffClock(t, e)
	e.cfg.Swarm.GoalMaxAutoTurns = 6
	e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false
	th, err := e.CreateThread("Bounded service recovery", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.StartTurn(th.ID, "/goal Inspect all assigned results."); err != nil {
		t.Fatal(err)
	}
	waitForRecordedGoalCap(t, e, th.ID)
	current, err := e.store.GetThread(th.ID)
	if err != nil || current.GoalIdle || current.GoalBlocked || current.GoalComplete || !current.GoalCapped || current.GoalAutoTurns != 2 {
		t.Fatalf("bad pause: %+v %v", current, err)
	}
	caps, err := e.store.ListEventsOfKind(th.ID, KindGoalCapped, 0, -1)
	if err != nil || len(caps) != 1 || !strings.Contains(caps[0].Text, `"reason":"model_retry_exhausted"`) || len(f.snapshot()) != 3*(1+modelErrorRetries) {
		t.Fatalf("cap=%+v err=%v requests=%d", caps, err, len(f.snapshot()))
	}
}

func TestGoalRecoveryAfterAWrittenResultRechecksInsteadOfReplaying(t *testing.T) {
	t.Run("same-turn", func(t *testing.T) { checkGoalWriteRecovery(t, 0, 0) })
	t.Run("continuation", func(t *testing.T) { checkGoalWriteRecovery(t, modelErrorRetries, 1) })
}

func checkGoalWriteRecovery(t *testing.T, extraFailures, expectedContinuations int) {
	e, f := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, n int, r scheduleCompletionRequest) {
		switch {
		case n == 1:
			scriptedToolReply(w, r, "once", "exec", `{"command":"printf x >> output"}`)
		case n <= 2+extraFailures:
			if n == 2 && !strings.Contains(scriptedToolReceipt(r, "once"), "exit_code") {
				t.Error("model did not receive the original receipt")
			}
			if n > 2 && !strings.Contains(r.Messages[len(r.Messages)-1].Content, "side effects") {
				t.Error("retry missing the safety instruction")
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadGateway)
			fmt.Fprint(w, `{"error":{"message":"temporarily unavailable","type":"server_error","code":"502"}}`)
		case n == 3+extraFailures:
			if !strings.Contains(r.Messages[len(r.Messages)-1].Content, "side effects") {
				t.Error("recovery missing the safety instruction")
			}
			scriptedToolReply(w, r, "duplicate", "exec", `{"command": "printf x >> output"}`)
		case n == 4+extraFailures:
			if !strings.Contains(scriptedToolReceipt(r, "duplicate"), "goal_check_effects") {
				t.Error("the repeated write reached the executor")
			}
			scriptedToolReply(w, r, "verify", "exec", `{"command":"test $(wc -c < output) -eq 1"}`)
		case n == 5+extraFailures:
			if !strings.Contains(scriptedToolReceipt(r, "verify"), "exit_code") {
				t.Error("model did not see recheck")
			}
			scriptedToolReply(w, r, "checked", ToolGoalProgress, `{"items":[{"criterion":"Create the output once","done":true,"evidence":"The local output check passed.","call_id":"verify"}]}`)
		case n == 6+extraFailures:
			scriptedToolReply(w, r, "finish", ToolCompleteGoal, `{}`)
		default:
			writeContextFlowReply(w, r.Stream, map[string]any{"content": "Checked the existing output."}, "stop")
		}
	})
	useEngineBackoffClock(t, e)
	e.cfg.Swarm.GoalMaxAutoTurns = 3
	e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false
	th, err := e.CreateThread("Verify side effects", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.StartTurn(th.ID, "/goal Create the requested output once."); err != nil {
		t.Fatal(err)
	}
	waitForGoalDecision(t, e, th.ID)
	got, err := e.store.GetThread(th.ID)
	if err != nil || !got.GoalComplete || got.GoalAutoTurns != expectedContinuations || len(f.snapshot()) != 7+extraFailures {
		t.Fatalf("goal state %+v err=%v requests=%d", got, err, len(f.snapshot()))
	}
	root, err := e.executionWorkspace(got)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := os.ReadFile(filepath.Join(root, "output"))
	if err != nil || string(payload) != "x" {
		t.Fatalf("written %q err=%v", payload, err)
	}
	turns, err := e.store.ListTurns(th.ID)
	if err != nil || len(turns) != expectedContinuations+1 || turns[len(turns)-1].Status != store.TurnDone || expectedContinuations > 0 && turns[0].Status != store.TurnError {
		t.Fatalf("unexpected recovery history %+v %v", turns, err)
	}
}
