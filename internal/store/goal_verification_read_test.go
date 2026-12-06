package store

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestReadGoalVerificationReceiptUsesOnlyTheCommittedManagerResult(t *testing.T) {
	for _, name := range []string{
		"valid", "missing completion", "legacy completion", "invalid completion", "worker completion",
		"future result", "missing result", "different turn", "different kind", "different call",
		"worker result", "worker generation", "result error", "bad result JSON", "unsuccessful result", "rewound completion",
	} {
		t.Run(name, func(t *testing.T) {
			s := open(t)
			thread := &Thread{Title: "receipt owner"}
			if err := s.CreateThread(thread); err != nil {
				t.Fatal(err)
			}
			turn := &Turn{ThreadID: thread.ID, Status: TurnDone}
			if err := s.CreateTurn(turn); err != nil {
				t.Fatal(err)
			}
			const run = `{"full_command":"printf evidence","exit_code":0,"failed":false,"status":"exited","stdout":"证据\n","stderr":"warning","truncated":true}`
			result := &Event{ThreadID: thread.ID, TurnID: turn.ID, AgentID: "manager", ToolCallID: "exact", Kind: "tool_result", Text: run}
			switch name {
			case "different turn":
				result.TurnID = "foreign-turn"
			case "different kind":
				result.Kind = "tool_call"
			case "different call":
				result.ToolCallID = "foreign-call"
			case "worker result":
				result.AgentID = "worker"
			case "worker generation":
				result.WorkerGeneration = 1
			case "result error":
				result.Err = "result did not settle"
			case "bad result JSON":
				result.Text = "{"
			case "unsuccessful result":
				result.Text = `{"full_command":"printf evidence","exit_code":1,"failed":true,"status":"error"}`
			}
			if err := s.AppendEvent(result); err != nil {
				t.Fatal(err)
			}

			completion := &Event{ThreadID: thread.ID, TurnID: turn.ID, AgentID: "manager", Kind: "goal_complete"}
			resultSeq := result.Seq
			if name == "missing result" {
				resultSeq = -1
			}
			if name == "future result" {
				resultSeq += 2
			}
			proof, _ := json.Marshal(map[string]any{"verification_call_id": "exact", "verification_seq": resultSeq})
			completion.Text = string(proof)
			switch name {
			case "missing completion":
				completion.Kind = "agent_message"
			case "legacy completion":
				completion.Text = `{"summary":"completed"}`
			case "invalid completion":
				completion.Text = "{"
			case "worker completion":
				completion.AgentID = "worker"
			}
			if err := s.AppendEvent(completion); err != nil {
				t.Fatal(err)
			}
			if name == "rewound completion" {
				if _, _, err := s.TruncateFromEventSeq(thread.ID, completion.Seq); err != nil {
					t.Fatal(err)
				}
			}
			receipt, err := s.ReadGoalVerificationReceipt(thread.ID, turn.ID, completion.Seq)
			if name != "valid" {
				if !errors.Is(err, ErrNotFound) || receipt != (GoalVerificationReceipt{}) {
					t.Fatalf("invalid completion exposed a result: %+v error=%v", receipt, err)
				}
				return
			}
			want := GoalVerificationReceipt{CallID: "exact", ResultSeq: result.Seq, Command: "printf evidence", Stdout: "证据\n", Stderr: "warning", Truncated: true}
			if err != nil || receipt != want {
				t.Fatalf("result did not match the committed check: receipt=%+v error=%v", receipt, err)
			}
		})
	}
}
