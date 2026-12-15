package store

import (
	"errors"
	"fmt"

	"gorm.io/gorm"
)

// ErrGoalAdmissionChanged means the prepared continuation no longer owns its objective.
var ErrGoalAdmissionChanged = errors.New("the standing objective changed while this turn was being prepared")

// GoalTurnAdmission charges an automatic continuation, or resumes an objective
// with its human receipt, only when the new turn is committed.
type GoalTurnAdmission struct {
	Expected    Thread
	Predecessor string
	ResumeEvent *Event
}

func admitGoalTurn(tx *gorm.DB, threadID string, admission *GoalTurnAdmission, resume *Event) error {
	expected := &admission.Expected
	var current Thread
	if err := tx.First(&current, "id = ?", threadID).Error; err != nil {
		return err
	}
	if expected.ID != threadID || !sameGoal(&current, GoalTurnScope{Goal: expected.Goal, GoalStartedAt: expected.GoalStartedAt}) ||
		current.GoalRevisionSeq != expected.GoalRevisionSeq || current.GoalVerificationSeq != expected.GoalVerificationSeq {
		return ErrGoalAdmissionChanged
	}
	var predecessor Turn
	if err := tx.Select("id").Where("thread_id = ?", threadID).Order("seq desc").Limit(1).Find(&predecessor).Error; err != nil {
		return err
	}
	fields := map[string]any{"goal_auto_turns": current.GoalAutoTurns + 1}
	if resume != nil {
		// Preserve the previous turn's notice identity for history and client
		// projection. The successor's input still commits in this transaction.
		resume.TurnID = predecessor.ID
		fields = map[string]any{
			"goal_complete": false, "goal_auto_turns": 0, "goal_capped": false,
			"goal_blocked": false, "goal_block_reason": "", "goal_idle": false, "goal_pause_reason": "",
		}
	} else if predecessor.ID != admission.Predecessor || current.GoalAutoTurns != expected.GoalAutoTurns ||
		current.GoalComplete || current.GoalBlocked || current.GoalCapped || current.GoalIdle || current.PlanMode {
		return ErrGoalAdmissionChanged
	}
	result := tx.Model(&Thread{}).Where("id = ?", threadID).Updates(fields)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("admitted goal update wrote %d rows", result.RowsAffected)
	}
	if resume != nil {
		return insertTimelineEvent(tx, resume)
	}
	return nil
}
