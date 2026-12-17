package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	swarm "github.com/LubyRuffy/eino-swarm"
	"gorm.io/gorm"
)

// GoalProgressKind is an append-only snapshot. Rewinding the turn removes
// its snapshot with the other evidence, without a second mutable copy.
const GoalProgressKind = "goal_progress"

var ErrGoalProgress = errors.New("the objective needs a current acceptance checklist")

type GoalCriterion struct {
	Criterion string `json:"criterion"`
	Expected  *int64 `json:"expected,omitempty"`
	AtLeast   bool   `json:"at_least,omitempty"`
	Observed  *int64 `json:"observed,omitempty"`
	Done      bool   `json:"done"`
	Evidence  string `json:"evidence,omitempty"`
	CallID    string `json:"call_id,omitempty"`
}

type GoalChecklist struct {
	Items    []GoalCriterion `json:"items"`
	NextStep string          `json:"next_step,omitempty"`
}

// GoalProgress records the current goal version and server-derived facts.
// The model may propose only the embedded checklist.
type GoalProgress struct {
	GoalChecklist
	GoalSeq  int64  `json:"goal_seq"`
	Ready    bool   `json:"ready"`
	Advanced bool   `json:"advanced"`
	Seq      int64  `json:"-"`
	TurnID   string `json:"-"`
	CallID   string `json:"-"`
}

func progressError(message string) error {
	return fmt.Errorf("%w: %s", ErrGoalProgress, message)
}

func (c *GoalChecklist) validate(previous GoalChecklist) (bool, bool, error) {
	if len(c.Items) == 0 || len(c.Items) > 32 {
		return false, false, progressError("supply 1 to 32 conditions covering the whole objective")
	}
	if len(c.Items) < len(previous.Items) {
		return false, false, progressError("retain every original condition in order")
	}
	seen := make(map[string]bool, len(c.Items))
	ready, advanced := true, false
	for i := range c.Items {
		it := &c.Items[i]
		it.Criterion, it.Evidence = strings.TrimSpace(it.Criterion), strings.TrimSpace(it.Evidence)
		if it.Criterion == "" || seen[it.Criterion] || utf8.RuneCountInString(it.Criterion) > 256 || utf8.RuneCountInString(it.Evidence) > 512 || len(it.CallID) > 128 || it.CallID != strings.TrimSpace(it.CallID) {
			return false, false, progressError("use distinct conditions up to 256 characters, evidence up to 512, and exact call IDs")
		}
		seen[it.Criterion] = true
		if it.AtLeast && it.Expected == nil || (it.Expected == nil) != (it.Observed == nil) || (it.Expected != nil && (*it.Expected < 1 || *it.Observed < 0 || *it.Expected > 1<<53-1 || *it.Observed > 1<<53-1)) {
			return false, false, progressError("supply both a positive expected total and a nonnegative observed count as safe integers")
		}
		if (it.Done || it.Observed != nil && *it.Observed > 0) && it.Evidence == "" {
			return false, false, progressError("supply an observation for each done condition and each positive count")
		}
		if it.Done && it.Expected != nil && (*it.Observed < *it.Expected || !it.AtLeast && *it.Expected != *it.Observed) {
			return false, false, progressError("a done condition must meet the full exact count or agreed minimum")
		}
		var prior GoalCriterion
		if i < len(previous.Items) {
			prior = previous.Items[i]
			if prior.Criterion != it.Criterion || prior.Expected != nil && (it.Expected == nil || *it.Expected < *prior.Expected || it.AtLeast != prior.AtLeast) {
				return false, false, progressError("retain original conditions in order without reducing their expected totals; append new conditions if needed")
			}
		}
		if it.Done && !prior.Done || it.Observed != nil && *it.Observed > 0 && (prior.Observed == nil || *it.Observed > *prior.Observed) {
			advanced = true
		}
		ready = ready && it.Done
	}
	c.NextStep = strings.TrimSpace(c.NextStep)
	if ready != (c.NextStep == "") || utf8.RuneCountInString(c.NextStep) > 512 {
		return false, false, progressError("give a concrete next_step up to 512 characters while work remains, omit it only when all conditions pass")
	}
	return ready, advanced, nil
}

// Read just the current revision and one matching checkpoint. Explicit edits,
// including a later change back to the original text, invalidate old evidence.
func latestGoalProgress(tx *gorm.DB, threadID string) (GoalProgress, error) {
	var version Thread
	if err := tx.Select("goal_revision_seq").Take(&version, "id = ?", threadID).Error; err != nil {
		return GoalProgress{}, err
	}
	var row Event
	if err := tx.Select("seq", "text", "turn_id", "tool_call_id").Where("thread_id = ? AND kind = ? AND seq > ?", threadID, GoalProgressKind, version.GoalRevisionSeq).Order("seq DESC").Limit(1).Find(&row).Error; err != nil {
		return GoalProgress{}, err
	}
	p := GoalProgress{GoalSeq: version.GoalRevisionSeq, Seq: row.Seq, TurnID: row.TurnID, CallID: row.ToolCallID}
	if row.Seq != 0 {
		p.GoalSeq = -1
		if err := json.Unmarshal([]byte(row.Text), &p); err != nil || p.GoalSeq != version.GoalRevisionSeq || p.CallID == "" || p.TurnID == "" || len(p.Items) == 0 {
			return GoalProgress{}, progressError("saved checklist is invalid")
		}
	}
	return p, nil
}

func (s *Store) LatestGoalProgress(ctx context.Context, threadID string) (GoalProgress, error) {
	return latestGoalProgress(s.db.WithContext(ctx), threadID)
}

func currentProgressTurn(tx *gorm.DB, th *Thread, turnID string) error {
	if th.Goal == "" || th.GoalComplete || th.GoalBlocked || th.GoalCapped || th.GoalIdle || th.GoalVerificationSeq != 0 || th.PlanMode {
		return progressError("a pursuing ordinary goal is required")
	}
	var active int64
	if err := tx.Model(&Turn{}).Where("thread_id = ? AND id = ? AND status = ?", th.ID, turnID, TurnRunning).
		Where("NOT EXISTS (SELECT 1 FROM events WHERE thread_id = ? AND turn_id = ? AND kind = 'user_stop_requested')", th.ID, turnID).Count(&active).Error; err != nil {
		return err
	}
	if active != 1 {
		return progressError("the active turn has stopped or changed")
	}
	return nil
}

// RecordGoalProgress binds the checklist to the observed objective, active
// manager and exact revision, under the engine's normal publication lock.
func (s *Store) RecordGoalProgress(ctx context.Context, scope GoalTurnScope, revision int64, input GoalChecklist, ev *Event) (GoalProgress, error) {
	seq, err := s.nextEventSeq(scope.ThreadID)
	if err != nil {
		return GoalProgress{}, err
	}
	ev.ThreadID, ev.TurnID, ev.Seq, ev.CreatedAt = scope.ThreadID, scope.TurnID, seq, time.Now().UTC()
	ev.Kind, ev.AgentID = GoalProgressKind, swarm.DefaultManagerID
	var p GoalProgress
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		th, wake, err := goalTurn(tx, scope)
		if err != nil {
			return err
		}
		if err := currentProgressTurn(tx, th, scope.TurnID); err != nil {
			return err
		}
		prev, err := latestGoalProgress(tx, scope.ThreadID)
		if err != nil {
			return err
		}
		if prev.GoalSeq != revision || ev.ToolCallID == "" {
			return progressError("the objective changed; refresh the checklist from the current goal")
		}
		ready, advanced, err := input.validate(prev.GoalChecklist)
		if err != nil {
			return err
		}
		// An answer written at the end cannot also be its entire rubric.
		// Already-complete work may start from actual current-turn receipts.
		if ready && prev.Seq == 0 {
			for _, item := range input.Items {
				if item.CallID == "" {
					return progressError("register the full open checklist before completing it, or cite a current successful tool call for every condition already met")
				}
			}
		}
		p = GoalProgress{GoalChecklist: input, GoalSeq: revision, Seq: seq, TurnID: scope.TurnID, CallID: ev.ToolCallID, Ready: ready, Advanced: advanced}
		if err := validateProgressReceipts(tx, scope.ThreadID, p); err != nil {
			return err
		}
		// Only the claimed, still active manager wake can inherit this
		// stage. This transaction never creates, arms or retimes a wait.
		if wake != nil && wake.Status == ScheduleActive && p.NextStep != "" && scope.ClaimedPrompt != "" &&
			(wake.Prompt == scope.ClaimedPrompt || prev.TurnID == scope.TurnID && wake.Prompt == prev.NextStep) &&
			wake.Prompt != p.NextStep {
			fields := map[string]any{"updated_at": ev.CreatedAt}
			refreshGoalPrompt(fields, wake, p.NextStep)
			if err := requireGoalWrite(tx.Model(&Schedule{}).Where("id = ?", wake.ID).Updates(fields)); err != nil {
				return err
			}
		}
		body, err := json.Marshal(p)
		if err != nil {
			return err
		}
		ev.Text = string(body)
		return requireGoalWrite(tx.Create(ev))
	})
	if err != nil {
		return GoalProgress{}, err
	}
	return p, nil
}

// A provisional or generated title describes the old instruction. Schedule
// views fall back to the current prompt. Preserve explicitly assigned titles.
func refreshGoalPrompt(fields map[string]any, wake *Schedule, next string) {
	fields["prompt"] = next
	fields["last_check_id"] = ""
	if wake.TitleAuto || wake.TitleGenerated {
		fields["title"] = ""
		fields["title_generated"] = false
	}
}
