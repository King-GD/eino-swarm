package store

import (
	"context"
	"encoding/json"
	"testing"
)

func TestGoalVerificationProgressUsesTheCurrentDurableCheck(t *testing.T) {
	for _, tc := range []struct {
		name string
		exit int
		edit bool
		next string
		want GoalVerificationProgress
	}{
		{name: "no receipt", next: "omit", want: GoalVerificationProgress{State: "pending"}},
		{name: "current pass", want: GoalVerificationProgress{State: "passed"}},
		{name: "current failure", exit: 7, want: GoalVerificationProgress{State: "failed", ExitCode: 7}},
		{name: "unknown exit", exit: -1, want: GoalVerificationProgress{State: "pending"}},
		{name: "new goal revision", edit: true, want: GoalVerificationProgress{State: "pending"}},
		{name: "new turn", next: "turn", want: GoalVerificationProgress{State: "pending"}},
		{name: "durable Stop", next: "stop", want: GoalVerificationProgress{State: "stale"}},
		{name: "finished turn", next: "finish", want: GoalVerificationProgress{State: "stale"}},
		{name: "later action", next: "intervene", want: GoalVerificationProgress{State: "stale"}},
		{name: "completion cites current check", next: "cite", want: GoalVerificationProgress{State: "passed"}},
		{name: "completion cites another check", next: "bad cite", want: GoalVerificationProgress{State: "stale"}},
		{name: "retry has no result", next: "retry", want: GoalVerificationProgress{State: "pending"}},
		{name: "worker check", next: "worker", want: GoalVerificationProgress{State: "pending"}},
		{name: "unrelated workspace", next: "workspace", want: GoalVerificationProgress{State: "pending"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := open(t)
			th := &Thread{}
			if err := s.CreateThread(th); err != nil {
				t.Fatal(err)
			}
			goal := Event{ThreadID: th.ID, Text: `--verify "check" Verify the output.`}
			if _, err := s.UpdateGoalWithEvent(&goal, true, false); err != nil {
				t.Fatal(err)
			}
			turn := Turn{ThreadID: th.ID, Status: TurnRunning}
			if err := s.CreateTurn(&turn); err != nil {
				t.Fatal(err)
			}
			appendEvent := func(kind, callID, text, agent string) int64 {
				t.Helper()
				ev := Event{ThreadID: th.ID, TurnID: turn.ID, Kind: kind, Text: text, ToolCallID: callID, AgentID: agent}
				if err := s.AppendEvent(&ev); err != nil {
					t.Fatal(err)
				}
				return ev.Seq
			}
			const invocation = `exec({"command":"check"})`
			owner := "manager"
			if tc.next == "worker" {
				owner = "worker"
			}
			start := appendEvent("tool_call", "check-id", invocation, owner)
			workdir := t.TempDir()
			if tc.next != "omit" {
				body, err := json.Marshal(map[string]any{"full_command": "check", "workdir": workdir, "exit_code": tc.exit, "failed": tc.exit != 0})
				if err != nil {
					t.Fatal(err)
				}
				appendEvent("tool_result", "check-id", string(body), owner)
			}
			if tc.edit {
				revision := Event{ThreadID: th.ID, Text: goal.Text}
				if _, err := s.UpdateGoalWithEvent(&revision, true, false); err != nil {
					t.Fatal(err)
				}
			}
			switch tc.next {
			case "turn":
				turn = Turn{ThreadID: th.ID, Status: TurnRunning}
				if err := s.CreateTurn(&turn); err != nil {
					t.Fatal(err)
				}
				appendEvent("turn", "", "", "manager")
			case "stop":
				appendEvent("user_stop_requested", "", "", "manager")
			case "finish":
				if err := s.FinishTurn(turn.ID, TurnDone, "", ""); err != nil {
					t.Fatal(err)
				}
			case "intervene":
				appendEvent("builtin_tool", "new-tool", "", "manager")
			case "cite":
				appendEvent("tool_call", "complete-id", `complete_goal({"verification_call_id":"check-id"})`, "manager")
			case "bad cite":
				appendEvent("tool_call", "complete-id", `complete_goal({"verification_call_id":"another-id"})`, "manager")
			case "retry":
				appendEvent("tool_call", "another-id", invocation, "manager")
			case "workspace":
				workdir = t.TempDir()
			}
			th, err := s.GetThread(th.ID)
			if err != nil {
				t.Fatal(err)
			}
			latest, err := s.ReadGoalVerificationProgress(t.Context(), th, "check", workdir, 0)
			if err != nil || latest == nil || *latest != tc.want {
				t.Fatalf("latest progress = %+v, error %v, want %+v", latest, err, tc.want)
			}
			initial, err := s.ReadGoalVerificationProgress(t.Context(), th, "check", workdir, start)
			if err != nil || initial == nil || initial.State != "pending" {
				t.Fatalf("call frame read ahead to its result: %+v, error %v", initial, err)
			}
			if got, err := s.ReadGoalVerificationProgress(t.Context(), th, "", "", 0); err != nil || got == nil || got.State != "pending" {
				t.Fatalf("workspace unavailable: %+v, error %v", got, err)
			}
			if err := s.UpdateThread(th.ID, map[string]any{"goal_complete": true}); err != nil {
				t.Fatal(err)
			}
			if got, err := s.ReadGoalVerificationProgress(t.Context(), th, "check", workdir, 0); err != nil || got != nil {
				t.Fatalf("stale open snapshot projected over completion: %+v, error %v", got, err)
			}
			cancelled, cancel := context.WithCancel(t.Context())
			cancel()
			if _, err := s.ReadGoalVerificationProgress(cancelled, th, "check", workdir, 0); err == nil {
				t.Fatal("cancelled view unexpectedly queried storage")
			}
		})
	}
}
