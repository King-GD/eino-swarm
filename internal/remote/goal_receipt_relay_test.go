package remote

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestPhoneReadsOnlyTheCompletedGoalsOriginalExecReceipt(t *testing.T) {
	e := testEngine(t)
	th, err := e.CreateThread("read exact goal evidence", "", "")
	if err != nil {
		t.Fatal(err)
	}
	other, err := e.CreateThread("other conversation", "", "")
	if err != nil {
		t.Fatal(err)
	}
	goal := &store.Event{ThreadID: th.ID, Kind: engine.KindGoal, Text: `--verify "printf evidence" Check it.`, AgentID: "manager"}
	if _, err := e.Store().UpdateGoalWithEvent(goal, true, false); err != nil {
		t.Fatal(err)
	}
	current, err := e.Store().GetThread(th.ID)
	if err != nil {
		t.Fatal(err)
	}
	turn := &store.Turn{ThreadID: th.ID}
	if err := e.Store().CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	add := func(kind, callID, text string) *store.Event {
		t.Helper()
		event := &store.Event{ThreadID: th.ID, TurnID: turn.ID, Kind: kind, ToolCallID: callID, AgentID: "manager", Text: text}
		if err := e.Store().AppendEvent(event); err != nil {
			t.Fatal(err)
		}
		return event
	}
	const command = "printf evidence"
	workdir := t.TempDir()
	stdout := strings.Repeat("多行\n输出\\", 9000)
	stderr := "original diagnostic"
	result, err := json.Marshal(map[string]any{
		"full_command": command, "exit_code": 0, "failed": false, "workdir": workdir,
		"stdout": stdout, "stderr": stderr, "truncated": false,
	})
	if err != nil {
		t.Fatal(err)
	}
	add("tool_call", "exec-check", `exec({"command":"printf evidence"})`)
	check := add("tool_result", "exec-check", string(result))
	complete := &store.Event{ThreadID: th.ID, TurnID: turn.ID, Kind: engine.KindGoalComplete, AgentID: "manager", Text: "{}"}
	scope := store.GoalTurnScope{
		ThreadID: th.ID, TurnID: turn.ID, Goal: current.Goal, GoalStartedAt: current.GoalStartedAt,
		Verification: &store.GoalVerification{ExecCallID: check.ToolCallID, CompletionCallID: "complete",
			Command: command, Workdir: workdir, GoalSeq: goal.Seq, WorkspaceBinding: current.TaskWorkspace, ProjectID: current.ProjectID},
	}
	if changed, err := e.Store().CompleteGoalForTurn(scope, complete); err != nil || !changed {
		t.Fatalf("store goal completion: changed=%t error=%v", changed, err)
	}
	legacy := add(engine.KindGoalComplete, "", `{"summary":"legacy"}`)
	last := add("tool_result", "exec-check", `{"full_command":"different command","exit_code":0,"failed":false}`)

	link := newFollowupRelay(t, e)
	ready := link.rpc(t, Request{Op: OpWatch, ID: "watch", ThreadID: th.ID, CompactHistory: true})
	if !ready.OK || ready.Op != OpReady || ready.Seq != last.Seq {
		t.Fatalf("could not open history on encrypted link: %+v", ready)
	}
	req := Request{Op: "goal_verification_receipt", ID: "receipt", ThreadID: th.ID, ExpectedTurn: turn.ID, FromEventSeq: complete.Seq}
	var encoded []byte
	for count := 0; ; count++ {
		if count >= 10 {
			t.Fatal("receipt transfer failed to finish")
		}
		req.Before = int64(len(encoded))
		resp := link.rpc(t, req)
		chunk := resp.FileChunk
		if !resp.OK || chunk == nil || chunk.Offset != req.Before {
			t.Fatalf("committed goal receipt should be readable at byte %d: %+v", req.Before, resp)
		}
		data, err := base64.StdEncoding.DecodeString(chunk.Data)
		if err != nil || len(data) == 0 || chunk.NextOffset != req.Before+int64(len(data)) {
			t.Fatalf("receipt chunk made invalid progress: %v offset=%d next=%d bytes=%d", err, chunk.Offset, chunk.NextOffset, len(data))
		}
		encoded = append(encoded, data...)
		if !chunk.More {
			if int64(len(encoded)) != chunk.Size || count == 0 {
				t.Fatalf("large receipt must transfer completely across multiple frames")
			}
			break
		}
	}
	var receipt struct {
		CallID    string `json:"call_id"`
		ResultSeq int64  `json:"result_seq"`
		Command   string `json:"command"`
		Stdout    string `json:"stdout"`
		Stderr    string `json:"stderr"`
	}
	if err := json.Unmarshal(encoded, &receipt); err != nil || receipt.CallID != check.ToolCallID || receipt.ResultSeq != check.Seq ||
		receipt.Command != command || receipt.Stdout != stdout || receipt.Stderr != stderr {
		t.Fatalf("wrong receipt: error=%v command=%q seq=%d call=%q stdout bytes=%d stderr=%q",
			err, receipt.Command, receipt.ResultSeq, receipt.CallID, len(receipt.Stdout), receipt.Stderr)
	}
	for _, invalid := range []struct {
		thread, turn string
		seq, offset  int64
		code         string
	}{
		{other.ID, turn.ID, complete.Seq, 0, "not_found"},
		{th.ID, "different-turn", complete.Seq, 0, "not_found"},
		{th.ID, turn.ID, last.Seq, 0, "not_found"},
		{th.ID, turn.ID, legacy.Seq, 0, "not_found"},
		{th.ID, turn.ID, complete.Seq, int64(len(encoded)) + 1, "bad_request"},
		{th.ID, turn.ID, complete.Seq, -1, "bad_request"},
		{th.ID, "", complete.Seq, 0, "bad_request"},
	} {
		req.ThreadID, req.ExpectedTurn, req.FromEventSeq, req.Before = invalid.thread, invalid.turn, invalid.seq, invalid.offset
		resp := link.rpc(t, req)
		if resp.OK || resp.Code != invalid.code || resp.FileChunk != nil {
			t.Fatalf("invalid receipt identity leaked data: input=%+v response=%+v", invalid, resp)
		}
	}
	rows, err := e.Store().ListEventsByTurn(th.ID, turn.ID)
	if err != nil || len(rows) != 5 || rows[len(rows)-1].Seq != last.Seq {
		t.Fatalf("reading evidence changed the original turn: %d events, error=%v", len(rows), err)
	}
}
