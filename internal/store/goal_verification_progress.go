package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"gorm.io/gorm"
)

// GoalVerificationProgress describes the current local check while its goal
// is open. It carries no command, workspace or tool output.
type GoalVerificationProgress struct {
	State    string `json:"state"`
	ExitCode int    `json:"exit_code,omitempty"`
}

// ReadGoalVerificationProgress checks the observed goal binding and its latest
// turn in one read snapshot. The bounded tail is enough to prove currentness
// and explain a recently superseded check without loading the transcript.
func (s *Store) ReadGoalVerificationProgress(ctx context.Context, th *Thread, command, workdir string, through int64) (*GoalVerificationProgress, error) {
	var progress *GoalVerificationProgress
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&Thread{}).Where("id = ? AND goal_verification_seq = ? AND task_workspace = ? AND COALESCE(project_id, '') = ? AND NOT COALESCE(goal_complete, 0)",
			th.ID, th.GoalVerificationSeq, th.TaskWorkspace, th.ProjectID).Count(&count).Error; err != nil || count == 0 {
			return err
		}
		pending := &GoalVerificationProgress{State: "pending"}
		progress = pending
		if command == "" || workdir == "" {
			return nil
		}
		var turn Turn
		latest := tx.Select("id", "status").Where("thread_id = ?", th.ID)
		if through > 0 {
			latest = latest.Where("EXISTS (SELECT 1 FROM events WHERE thread_id = turns.thread_id AND turn_id = turns.id AND seq <= ?)", through)
		}
		if err := latest.Order("seq DESC").Limit(1).Find(&turn).Error; err != nil || turn.ID == "" {
			return err
		}
		var tail []Event
		checks := tx.Select("seq", "kind", "text", "tool_call_id", "err", "agent_id", "worker_generation").
			Where("thread_id = ? AND turn_id = ? AND seq > ?", th.ID, turn.ID, th.GoalVerificationSeq).
			Where("kind IN ?", []string{"tool_call", "tool_result", "builtin_tool"})
		if through > 0 {
			checks = checks.Where("seq <= ?", through)
		}
		if err := checks.Order("seq DESC").Limit(6).Find(&tail).Error; err != nil {
			return err
		}
		for i, call := range tail {
			if call.Kind != "tool_call" || call.ToolCallID == "" || !goalManagerToolEvent(call) || !goalExecInvocationMatches(call.Text, command) {
				continue
			}
			if i == 0 || tail[i-1].Kind != "tool_result" || tail[i-1].ToolCallID != call.ToolCallID || !goalManagerToolEvent(tail[i-1]) {
				return nil
			}
			run, ok := goalExecResult(tail[i-1].Text, command, workdir)
			if !ok {
				return nil
			}
			if *run.ExitCode > 0 && *run.Failed {
				progress = &GoalVerificationProgress{State: "failed", ExitCode: *run.ExitCode}
				return nil
			}
			if *run.ExitCode != 0 || *run.Failed || run.Error != "" {
				return nil
			}
			progress = &GoalVerificationProgress{State: "stale"}
			if turn.Status != TurnRunning || i > 2 || i == 2 && !goalCompletionCites(tail[0], call.ToolCallID) {
				return nil
			}
			var stopped int64
			stops := tx.Model(&Event{}).Where("thread_id = ? AND turn_id = ? AND kind = ?", th.ID, turn.ID, "user_stop_requested")
			if through > 0 {
				stops = stops.Where("seq <= ?", through)
			}
			if err := stops.Count(&stopped).Error; err != nil {
				return err
			}
			if stopped == 0 {
				progress = &GoalVerificationProgress{State: "passed"}
			}
			return nil
		}
		return nil
	}, &sql.TxOptions{ReadOnly: true})
	return progress, err
}

func goalCompletionCites(row Event, callID string) bool {
	if row.Kind != "tool_call" || row.ToolCallID == "" || row.ToolCallID == callID || !goalManagerToolEvent(row) {
		return false
	}
	args, matched := strings.CutPrefix(row.Text, "complete_goal(")
	args, closed := strings.CutSuffix(args, ")")
	var claim struct {
		CallID string `json:"verification_call_id"`
	}
	return matched && closed && json.Unmarshal([]byte(args), &claim) == nil && claim.CallID == callID
}
