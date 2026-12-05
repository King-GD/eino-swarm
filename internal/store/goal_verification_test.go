package store

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"
)

func TestActiveVerifiedGoalFindsOnlyAnOpenVerification(t *testing.T) {
	s := open(t)
	th := &Thread{Goal: "Discuss the outcome."}
	if err := s.CreateThread(th); err != nil {
		t.Fatal(err)
	}
	assertGoal := func(want string) {
		t.Helper()
		got, err := s.ActiveVerifiedGoal(t.Context(), th.ID)
		if err != nil || got != want {
			t.Fatalf("active verification = %q, want %q, err=%v", got, want, err)
		}
	}
	assertGoal("")
	const verified = `--verify "test -f artifact" Deliver it.`
	event := &Event{ThreadID: th.ID, Text: verified}
	if _, err := s.UpdateGoalWithEvent(event, true, false); err != nil {
		t.Fatal(err)
	}
	assertGoal(verified)
	if err := s.UpdateThread(th.ID, map[string]any{"goal_complete": true}); err != nil {
		t.Fatal(err)
	}
	assertGoal("")
	if _, err := s.ActiveVerifiedGoal(t.Context(), "missing-thread"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing thread = %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.ActiveVerifiedGoal(ctx, th.ID); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled lookup = %v", err)
	}
}

func TestVerifiedGoalCompletionCommitsOnlyWithCurrentReceipts(t *testing.T) {
	for _, name := range []string{"pass", "earlier clock but current tool", "later clock but stale tool", "formerly recorded goal event was rewound", "no proof", "old goal revision", "missing tool result", "worker result",
		"final turn", "durable Stop", "intervening hosted tool", "completion Trace arrives later", "conflicting completion Trace", "failed tool execution", "tool read error", "completion write error", "ignored completion write", "ignored goal completion", "invalid completion summary"} {
		t.Run(name, func(t *testing.T) {
			s := open(t)
			now := time.Now().UTC()
			workdir := t.TempDir()
			const shell = "test -f artifact"
			th := &Thread{Goal: `--verify "test -f artifact" Deliver it.`, GoalStartedAt: &now}
			if err := s.CreateThread(th); err != nil {
				t.Fatal(err)
			}
			goal := &Event{ThreadID: th.ID, Kind: "goal", Text: th.Goal, AgentID: "manager"}
			if name == "formerly recorded goal event was rewound" {
				old := &Turn{ThreadID: th.ID, Status: TurnDone}
				if err := s.CreateTurn(old); err != nil {
					t.Fatal(err)
				}
				goal.TurnID = old.ID
			}
			if _, err := s.UpdateGoalWithEvent(goal, true, false); err != nil {
				t.Fatal(err)
			}
			th.GoalVerificationSeq = goal.Seq
			if name == "formerly recorded goal event was rewound" {
				marker, _, err := s.TruncateFromEventSeq(th.ID, goal.Seq)
				if err != nil || marker.Seq <= goal.Seq {
					t.Fatalf("rewind failed to retain event ordering: marker=%+v err=%v", marker, err)
				}
			}
			turn := &Turn{ThreadID: th.ID}
			if name == "final turn" {
				turn.Status = TurnDone
			}
			if err := s.CreateTurn(turn); err != nil {
				t.Fatal(err)
			}
			outcome, err := json.Marshal(map[string]any{"workdir": workdir, "full_command": shell, "exit_code": 0, "failed": name == "failed tool execution"})
			if err != nil {
				t.Fatal(err)
			}
			events := []Event{
				{Kind: "tool_call", ToolCallID: "verify", Text: `exec({"command":"test -f artifact"})`},
				{Kind: "tool_result", ToolCallID: "verify", Text: string(outcome)},
				{Kind: "tool_call", ToolCallID: "done", Text: `complete_goal({"verification_call_id":"verify"})`},
			}
			for i := range events {
				if (name == "missing tool result" && i == 1) || (name == "completion Trace arrives later" && i == 2) {
					continue
				}
				ev := &events[i]
				ev.ThreadID, ev.TurnID, ev.AgentID = th.ID, turn.ID, "manager"
				if name == "worker result" && i == 1 {
					ev.AgentID, ev.WorkerGeneration = "other", 1
				}
				if name == "conflicting completion Trace" && i == 2 {
					ev.Text = "exec({})"
				}
				if err := s.AppendEvent(ev); err != nil {
					t.Fatal(err)
				}
				if name == "later clock but stale tool" && i == 1 {
					edit := &Event{ThreadID: th.ID, TurnID: turn.ID, Kind: "goal_edited", Text: th.Goal, AgentID: "manager"}
					if _, err := s.UpdateGoalWithEvent(edit, true, false); err != nil {
						t.Fatal(err)
					}
					th.GoalVerificationSeq = edit.Seq
				}
				if name == "intervening hosted tool" && i == 1 {
					if err := s.AppendEvent(&Event{ThreadID: th.ID, TurnID: turn.ID, AgentID: "manager", Kind: "builtin_tool"}); err != nil {
						t.Fatal(err)
					}
				}
			}
			if name == "earlier clock but current tool" || name == "later clock but stale tool" {
				clock := now.Add(-time.Hour)
				if name == "later clock but stale tool" {
					clock = now.Add(time.Hour)
				}
				if err := s.DB().Model(&Event{}).Where("id = ?", events[0].ID).Update("created_at", clock).Error; err != nil {
					t.Fatal(err)
				}
			}
			proof := &GoalVerification{ExecCallID: "verify", CompletionCallID: "done", Command: shell, Workdir: workdir, GoalSeq: th.GoalVerificationSeq}
			switch name {
			case "no proof":
				proof = nil
			case "old goal revision":
				proof.GoalSeq--
			case "durable Stop":
				if err := s.AppendEvent(&Event{ThreadID: th.ID, TurnID: turn.ID, Kind: "user_stop_requested"}); err != nil {
					t.Fatal(err)
				}
			case "tool read error":
				if err := s.DB().Callback().Query().Before("gorm:query").Register("reject-verification-query", func(tx *gorm.DB) {
					if tx.Statement.Table == "events" {
						_ = tx.AddError(errors.New("verification lookup unavailable"))
					}
				}); err != nil {
					t.Fatal(err)
				}
			case "completion write error":
				if err := s.DB().Exec(`CREATE TRIGGER reject_verified_completion BEFORE INSERT ON events
					WHEN NEW.kind='goal_complete' BEGIN SELECT RAISE(ABORT,'proof write unavailable'); END`).Error; err != nil {
					t.Fatal(err)
				}
			case "ignored completion write", "ignored goal completion":
				sql := `CREATE TRIGGER ignore_verified_completion BEFORE INSERT ON events
					WHEN NEW.kind='goal_complete' BEGIN SELECT RAISE(IGNORE); END`
				if name == "ignored goal completion" {
					sql = `CREATE TRIGGER ignore_verified_completion BEFORE UPDATE OF goal_complete ON threads BEGIN SELECT RAISE(IGNORE); END`
				}
				if err := s.DB().Exec(sql).Error; err != nil {
					t.Fatal(err)
				}
			}
			currentGoal, err := s.GetThread(th.ID)
			if err != nil {
				t.Fatal(err)
			}
			scope := GoalTurnScope{ThreadID: th.ID, TurnID: turn.ID, Goal: th.Goal, GoalStartedAt: currentGoal.GoalStartedAt, Verification: proof}
			ev := goalEvent(scope)
			ev.Text = `{"summary":"All required checks passed"}`
			if name == "invalid completion summary" {
				ev.Text = "{"
			}
			changed, err := s.CompleteGoalForTurn(scope, ev)
			current, readErr := s.GetThread(th.ID)
			if name != "pass" && name != "earlier clock but current tool" && name != "formerly recorded goal event was rewound" && name != "completion Trace arrives later" {
				if changed || err == nil || readErr != nil || current.GoalComplete {
					t.Fatalf("invalid completion changed goal: changed=%t err=%v goal=%+v read=%v", changed, err, current, readErr)
				}
				return
			}
			var receipt struct {
				CallID string `json:"verification_call_id"`
				Seq    int64  `json:"verification_seq"`
			}
			if !changed || err != nil || readErr != nil || !current.GoalComplete ||
				json.Unmarshal([]byte(ev.Text), &receipt) != nil || receipt.CallID != "verify" || receipt.Seq != events[1].Seq {
				t.Fatalf("exact proof was not committed with goal: changed=%t err=%v goal=%+v read=%v receipt=%q", changed, err, current, readErr, ev.Text)
			}
		})
	}
}
