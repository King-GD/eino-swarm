package store

import (
	"context"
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

// ActiveVerifiedGoal reads only the fields that control an exact local check.
// An ordinary or completed objective returns an empty verification request.
func (s *Store) ActiveVerifiedGoal(ctx context.Context, threadID string) (string, error) {
	var thread Thread
	err := s.db.WithContext(ctx).Select("goal", "goal_complete", "goal_verification_seq").Take(&thread, "id = ?", threadID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", ErrNotFound
	}
	if err != nil || thread.GoalVerificationSeq == 0 || thread.GoalComplete {
		return "", err
	}
	return thread.Goal, nil
}

// GoalChange reports an applied objective change for publication and for
// stopping a running pursuit when its objective was cleared.
type GoalChange struct {
	Changed bool
	Cleared bool
}

// UpdateGoalWithEvent writes the objective, its verification mode and its
// timeline event together. An edit decides whether to reopen a completed goal
// against the actual row it updates. The caller serializes event publication.
func (s *Store) UpdateGoalWithEvent(ev *Event, verify, edit bool) (GoalChange, error) {
	seq, err := s.nextEventSeq(ev.ThreadID)
	if err != nil {
		return GoalChange{}, err
	}
	ev.Seq, ev.CreatedAt = seq, time.Now().UTC()
	verificationSeq := int64(0)
	if verify {
		verificationSeq = ev.Seq
	}
	var change GoalChange
	err = s.db.Transaction(func(tx *gorm.DB) error {
		var current Thread
		if err := tx.Select("goal", "goal_complete", "goal_verification_seq").Take(&current, "id = ?", ev.ThreadID).Error; err != nil {
			return err
		}
		hadGoal := strings.TrimSpace(current.Goal) != ""
		editing := edit && ev.Text != "" && hadGoal && !current.GoalComplete
		if editing && ev.Text == current.Goal && verify == (current.GoalVerificationSeq != 0) {
			return nil
		}
		fields := map[string]any{"goal": ev.Text, "goal_revision_seq": seq, "goal_verification_seq": verificationSeq, "updated_at": ev.CreatedAt}
		ev.Kind = "goal_edited"
		if !editing {
			ev.Kind = "goal"
			fields["goal_started_at"] = nil
			if ev.Text != "" {
				fields["goal_started_at"] = ev.CreatedAt
			}
			fields["goal_complete"] = false
			fields["goal_auto_turns"] = 0
			fields["goal_capped"] = false
			fields["goal_blocked"] = false
			fields["goal_block_reason"] = ""
			fields["goal_idle"] = false
			fields["goal_pause_reason"] = ""
		}
		if err := requireGoalWrite(tx.Model(&Thread{}).Where("id = ?", ev.ThreadID).Updates(fields)); err != nil {
			return err
		}
		if err := requireGoalWrite(tx.Create(ev)); err != nil {
			return err
		}
		change = GoalChange{Changed: true, Cleared: hadGoal && ev.Text == ""}
		return nil
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return GoalChange{}, ErrNotFound
	}
	if err != nil {
		return GoalChange{}, err
	}
	return change, nil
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
	if proof == nil || proof.CompletionCallID == "" || proof.CompletionCallID == proof.ExecCallID ||
		thread.GoalVerificationSeq <= 0 || thread.GoalVerificationSeq != proof.GoalSeq ||
		thread.TaskWorkspace != proof.WorkspaceBinding || thread.ProjectID != proof.ProjectID {
		return invalid
	}
	var rows []Event
	// The engine validates the current completion batch before entering this
	// transaction. The latest durable tool pair must reflect the actual check.
	// Allow its current completion call's Trace row to arrive on either side
	// of this transaction.
	if err := tx.Select("seq", "kind", "text", "tool_call_id", "err", "agent_id", "worker_generation").
		Where("thread_id = ? AND turn_id = ? AND seq < ?", scope.ThreadID, scope.TurnID, ev.Seq).
		Where("kind IN ?", []string{"tool_call", "tool_result", "builtin_tool"}).
		Where("EXISTS (SELECT 1 FROM turns WHERE id = ? AND thread_id = ? AND status = ?)", scope.TurnID, scope.ThreadID, TurnRunning).
		Where("NOT EXISTS (SELECT 1 FROM events WHERE thread_id = ? AND turn_id = ? AND kind = ?)", scope.ThreadID, scope.TurnID, "user_stop_requested").
		Order("seq DESC").Limit(3).Find(&rows).Error; err != nil {
		return err
	}
	if len(rows) != 0 && rows[0].Kind == "tool_call" && rows[0].ToolCallID == proof.CompletionCallID {
		completion := rows[0]
		if !goalManagerToolEvent(completion) || !strings.HasPrefix(completion.Text, "complete_goal(") {
			return invalid
		}
		rows = rows[1:]
	}
	if len(rows) < 2 {
		return invalid
	}
	result, call := rows[0], rows[1]
	if !goalManagerToolEvent(result) || !goalManagerToolEvent(call) ||
		call.ToolCallID != proof.ExecCallID || call.Kind != "tool_call" ||
		result.ToolCallID != proof.ExecCallID || result.Kind != "tool_result" ||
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

func goalManagerToolEvent(row Event) bool {
	return row.AgentID == swarm.DefaultManagerID && row.WorkerGeneration == 0 && row.Err == ""
}

func goalExecMatches(callText, resultText string, proof GoalVerification) bool {
	if !goalExecInvocationMatches(callText, proof.Command) {
		return false
	}
	run, ok := goalExecResult(resultText, proof.Command, proof.Workdir)
	return ok && *run.ExitCode == 0 && !*run.Failed && run.Error == ""
}

func goalExecInvocationMatches(callText, command string) bool {
	body, exec := strings.CutPrefix(callText, einoexec.ToolName+"(")
	args, closed := strings.CutSuffix(body, ")")
	var invocation struct {
		Command string            `json:"command"`
		CWD     string            `json:"cwd"`
		BaseDir string            `json:"base_dir"`
		Stdin   string            `json:"stdin"`
		Env     map[string]string `json:"env"`
	}
	return exec && closed && json.Unmarshal([]byte(args), &invocation) == nil &&
		strings.TrimSpace(invocation.Command) == command && invocation.CWD == "" &&
		invocation.BaseDir == "" && invocation.Stdin == "" && len(invocation.Env) == 0
}

type goalExecRun struct {
	Command  string `json:"full_command"`
	Workdir  string `json:"workdir"`
	ExitCode *int   `json:"exit_code"`
	Failed   *bool  `json:"failed"`
	Status   string `json:"status"`
	Error    string `json:"error"`
}

func goalExecResult(text, command, workdir string) (goalExecRun, bool) {
	var run goalExecRun
	ok := json.Unmarshal([]byte(text), &run) == nil && run.Command == command &&
		filepath.IsAbs(run.Workdir) && filepath.Clean(run.Workdir) == filepath.Clean(workdir) &&
		run.ExitCode != nil && run.Failed != nil && (run.Status == "" || run.Status == "exited")
	return run, ok
}
