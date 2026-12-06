package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"
)

// GoalVerificationReceipt carries the executable evidence from a historical
// verified completion. The completion record owns the result reference.
type GoalVerificationReceipt struct {
	CallID    string `json:"call_id"`
	ResultSeq int64  `json:"result_seq"`
	Command   string `json:"command"`
	Stdout    string `json:"stdout,omitempty"`
	Stderr    string `json:"stderr,omitempty"`
	ExitCode  int    `json:"exit_code"`
	Truncated bool   `json:"truncated,omitempty"`
}

// ReadGoalVerificationReceipt follows a committed manager completion to the
// original exec result. Both reads use one snapshot so a concurrent rewind
// cannot mix history from different revisions.
func (s *Store) ReadGoalVerificationReceipt(threadID, turnID string, completionSeq int64) (GoalVerificationReceipt, error) {
	var receipt GoalVerificationReceipt
	err := s.db.Transaction(func(tx *gorm.DB) error {
		readEvent := func(seq int64, kind string, row *Event) error {
			return tx.Where("thread_id = ? AND turn_id = ? AND seq = ? AND kind = ?", threadID, turnID, seq, kind).Take(row).Error
		}
		var completion Event
		if err := readEvent(completionSeq, "goal_complete", &completion); err != nil {
			return err
		}
		var proof struct {
			CallID    string `json:"verification_call_id"`
			ResultSeq int64  `json:"verification_seq"`
		}
		if !goalManagerToolEvent(completion) || json.Unmarshal([]byte(completion.Text), &proof) != nil ||
			strings.TrimSpace(proof.CallID) == "" || proof.ResultSeq <= 0 || proof.ResultSeq >= completion.Seq {
			return ErrNotFound
		}
		var result Event
		if err := readEvent(proof.ResultSeq, "tool_result", &result); err != nil {
			return err
		}
		if !goalManagerToolEvent(result) || result.ToolCallID != proof.CallID {
			return ErrNotFound
		}
		var run struct {
			Command   string `json:"full_command"`
			Stdout    string `json:"stdout"`
			Stderr    string `json:"stderr"`
			ExitCode  *int   `json:"exit_code"`
			Failed    *bool  `json:"failed"`
			Status    string `json:"status"`
			Error     string `json:"error"`
			Truncated bool   `json:"truncated"`
		}
		if json.Unmarshal([]byte(result.Text), &run) != nil || strings.TrimSpace(run.Command) == "" ||
			run.ExitCode == nil || *run.ExitCode != 0 || run.Failed == nil || *run.Failed || run.Error != "" ||
			(run.Status != "" && run.Status != "exited") {
			return ErrNotFound
		}
		receipt = GoalVerificationReceipt{CallID: proof.CallID, ResultSeq: result.Seq, Command: run.Command,
			Stdout: run.Stdout, Stderr: run.Stderr, ExitCode: *run.ExitCode, Truncated: run.Truncated}
		return nil
	}, &sql.TxOptions{ReadOnly: true})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = ErrNotFound
	}
	if err != nil {
		return GoalVerificationReceipt{}, fmt.Errorf("store: read goal verification receipt: %w", err)
	}
	return receipt, nil
}
