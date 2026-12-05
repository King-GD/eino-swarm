package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	einoexec "github.com/LubyRuffy/eino-tools/exec"
	"gorm.io/gorm"
)

// ErrGoalVerification leaves the standing objective open for another attempt.
var ErrGoalVerification = errors.New("the standing objective needs a current successful verification")

// GoalVerification links the user-selected command to one prior local tool
// receipt and the manager's current completion request.
type GoalVerification struct {
	ExecCallID       string
	CompletionCallID string
	Command          string
	Workdir          string
	GoalSeq          int64
	WorkspaceBinding string
	ProjectID        string
}

// UpdateVerifiedGoal changes verified-goal metadata and the corresponding
// timeline event in one transaction. The caller serializes event publication.
func (s *Store) UpdateVerifiedGoal(fields map[string]any, ev *Event, verify bool) error {
	seq, err := s.nextEventSeq(ev.ThreadID)
	if err != nil {
		return err
	}
	ev.Seq, ev.CreatedAt = seq, time.Now().UTC()
	fields["updated_at"] = ev.CreatedAt
	fields["goal_verification_seq"] = 0
	if verify {
		fields["goal_verification_seq"] = ev.Seq
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		if err := requireGoalWrite(tx.Model(&Thread{}).Where("id = ?", ev.ThreadID).Updates(fields)); err != nil {
			return err
		}
		return requireGoalWrite(tx.Create(ev))
	})
}

func requireGoalWrite(result *gorm.DB) error {
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("store: goal write affected %d rows, expected one", result.RowsAffected)
	}
	return nil
}

func verifyGoalCompletion(tx *gorm.DB, thread *Thread, scope GoalTurnScope, ev *Event) error {
	invalid := fmt.Errorf("%w: run the declared command in the default workspace, then cite its successful exec call in a separate complete_goal call", ErrGoalVerification)
	proof := scope.Verification
	if proof == nil || thread.GoalVerificationSeq <= 0 || thread.GoalVerificationSeq != proof.GoalSeq ||
		thread.TaskWorkspace != proof.WorkspaceBinding || thread.ProjectID != proof.ProjectID {
		return invalid
	}
	var rows []Event
	// The last three tool events must be the complete check and its later
	// completion call. This bounded tail also rules out any intervening tool.
	if err := tx.Select("seq", "kind", "text", "tool_call_id", "err", "agent_id", "worker_generation").
		Where("thread_id = ? AND turn_id = ? AND seq < ?", scope.ThreadID, scope.TurnID, ev.Seq).
		Where("kind IN ?", []string{"tool_call", "tool_result", "builtin_tool"}).
		Where("EXISTS (SELECT 1 FROM turns WHERE id = ? AND thread_id = ? AND status = ?)", scope.TurnID, scope.ThreadID, TurnRunning).
		Where("NOT EXISTS (SELECT 1 FROM events WHERE thread_id = ? AND turn_id = ? AND kind = ?)", scope.ThreadID, scope.TurnID, "user_stop_requested").
		Order("seq DESC").Limit(3).Find(&rows).Error; err != nil {
		return err
	}
	if len(rows) != 3 {
		return invalid
	}
	for _, row := range rows {
		if row.AgentID != swarm.DefaultManagerID || row.WorkerGeneration != 0 || row.Err != "" {
			return invalid
		}
	}
	completion, result, call := rows[0], rows[1], rows[2]
	if call.ToolCallID != proof.ExecCallID || call.Kind != "tool_call" ||
		result.ToolCallID != proof.ExecCallID || result.Kind != "tool_result" ||
		completion.ToolCallID != proof.CompletionCallID || completion.Kind != "tool_call" ||
		!strings.HasPrefix(completion.Text, "complete_goal(") ||
		call.Seq <= proof.GoalSeq || !goalExecMatches(call.Text, result.Text, *proof) {
		return invalid
	}
	var receipt struct {
		Summary            string `json:"summary,omitempty"`
		VerificationCallID string `json:"verification_call_id"`
		VerificationSeq    int64  `json:"verification_seq"`
	}
	if err := json.Unmarshal([]byte(ev.Text), &receipt); err != nil {
		return err
	}
	receipt.VerificationCallID, receipt.VerificationSeq = proof.ExecCallID, result.Seq
	text, err := json.Marshal(receipt)
	ev.Text = string(text)
	return err
}

func goalExecMatches(callText, resultText string, proof GoalVerification) bool {
	body, exec := strings.CutPrefix(callText, einoexec.ToolName+"(")
	args, closed := strings.CutSuffix(body, ")")
	var invocation struct {
		Command string            `json:"command"`
		CWD     string            `json:"cwd"`
		BaseDir string            `json:"base_dir"`
		Stdin   string            `json:"stdin"`
		Env     map[string]string `json:"env"`
	}
	if !exec || !closed || json.Unmarshal([]byte(args), &invocation) != nil ||
		strings.TrimSpace(invocation.Command) != proof.Command ||
		invocation.CWD != "" || invocation.BaseDir != "" || invocation.Stdin != "" || len(invocation.Env) != 0 {
		return false
	}
	var result struct {
		Command  string `json:"full_command"`
		Workdir  string `json:"workdir"`
		ExitCode *int   `json:"exit_code"`
		Failed   *bool  `json:"failed"`
		Status   string `json:"status"`
		Error    string `json:"error"`
	}
	return json.Unmarshal([]byte(resultText), &result) == nil &&
		result.Command == proof.Command && filepath.IsAbs(result.Workdir) && filepath.Clean(result.Workdir) == filepath.Clean(proof.Workdir) &&
		result.ExitCode != nil && *result.ExitCode == 0 && result.Failed != nil && !*result.Failed &&
		(result.Status == "" || result.Status == "exited") && result.Error == ""
}
