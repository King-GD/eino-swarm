package store

import (
	"encoding/json"
	"strings"

	swarm "github.com/LubyRuffy/eino-swarm"
	"gorm.io/gorm"
)

// Resolve tool evidence against real manager calls instead of trusting exit
// codes or tool names supplied by the model. Call IDs can repeat across turns.
func validateProgressReceipts(tx *gorm.DB, threadID string, p GoalProgress) error {
	ids := map[string]bool{}
	for _, it := range p.Items {
		if it.CallID != "" {
			ids[it.CallID] = true
		}
	}
	if p.Ready {
		// Even without a citation, a missing or failing last local check cannot
		// be turned into a pass by submitting a new textual checklist.
		var last Event
		q := tx.Table("events INDEXED BY idx_evt_thread_kind_seq").
			Select("seq", "turn_id", "tool_call_id").
			Where("thread_id = ? AND kind = 'tool_call' AND agent_id = ? AND seq > ? AND text GLOB 'exec(*'", threadID, swarm.DefaultManagerID, p.GoalSeq)
		// Pre-upgrade goals have no revision boundary. Never attach an
		// unrelated local check from the thread's earlier objectives.
		if p.GoalSeq == 0 {
			q = q.Where("turn_id = ?", p.TurnID)
		}
		if err := q.Order("seq DESC").Limit(1).Find(&last).Error; err != nil {
			return err
		}
		if last.Seq > 0 && last.TurnID != p.TurnID {
			if err := checkGoalCallPairs(tx, threadID, last.TurnID, p.GoalSeq, "", map[string]bool{last.ToolCallID: true}); err != nil {
				return err
			}
		} else if last.Seq > 0 {
			ids[last.ToolCallID] = true
		}
	}
	return checkGoalCallPairs(tx, threadID, p.TurnID, p.GoalSeq, p.CallID, ids)
}

func checkGoalCallPairs(tx *gorm.DB, threadID, turnID string, revision int64, progressID string, ids map[string]bool) error {
	if len(ids) == 0 {
		return nil
	}
	names := make([]string, 0, len(ids))
	for id := range ids {
		if id == "" || id == progressID {
			return progressError("cite prior work with a distinct tool call ID")
		}
		names = append(names, id)
	}
	var rows []Event
	if err := tx.Select("seq", "kind", "text", "tool_call_id", "err", "agent_id", "worker_generation").
		Where("thread_id = ? AND turn_id = ? AND seq > ? AND kind IN ? AND tool_call_id IN ? AND agent_id = ?", threadID, turnID, revision, []string{"tool_call", "tool_result"}, names, swarm.DefaultManagerID).
		Order("seq").Limit(2*len(ids) + 1).Find(&rows).Error; err != nil {
		return err
	}
	byID := make(map[string][]Event)
	for _, row := range rows {
		byID[row.ToolCallID] = append(byID[row.ToolCallID], row)
	}
	for id := range ids {
		pair := byID[id]
		if len(pair) != 2 || pair[0].Kind != "tool_call" || pair[1].Kind != "tool_result" || !successfulGoalWork(pair[0], pair[1]) {
			return progressError("check " + id + " has no unique successful manager result in its originating turn. Inspect the result and perform a fresh check before marking it done")
		}
	}
	return nil
}

// GoalInspectionSucceeded recognizes local read and execution receipts.
// A reported inspection says nothing about whether the command addressed
// the right output. That evidence still belongs in the manager's checklist.
func GoalInspectionSucceeded(name, text string) bool {
	switch name {
	case "read":
		header, _, ok := strings.Cut(text, "\n")
		return ok && strings.HasPrefix(header, "encoding=") && strings.Contains(header, " path=") && strings.Contains(header, " offset=")
	case "exec":
		var r goalExecRun
		return json.Unmarshal([]byte(text), &r) == nil && r.ExitCode != nil && *r.ExitCode == 0 && r.Failed != nil && !*r.Failed && r.Error == "" && (r.Status == "" || r.Status == "exited")
	}
	return false
}

func successfulGoalWork(call, result Event) bool {
	if !goalManagerToolEvent(call) || !goalManagerToolEvent(result) || strings.TrimSpace(result.Text) == "" {
		return false
	}
	name, _, ok := strings.Cut(call.Text, "(")
	if !ok || name == "" {
		return false
	}
	switch name {
	case "complete_goal", "record_goal_progress", "block_goal", "reopen_goal", "report_schedule", "schedule_task", "schedule_wake", "cancel_schedule", "spawn_agent", "resume_agent", "close_agent":
		return false
	case "exec":
		return GoalInspectionSucceeded(name, result.Text)
	case "read":
		if GoalInspectionSucceeded(name, result.Text) {
			return true
		}
	}
	var body struct {
		OK       *bool           `json:"ok"`
		Failed   bool            `json:"failed"`
		TimedOut bool            `json:"timed_out"`
		Error    json.RawMessage `json:"error"`
		Agents   []struct {
			ID     string `json:"agent_id"`
			Status string `json:"status"`
			Error  string `json:"error"`
		} `json:"agents"`
	}
	if json.Unmarshal([]byte(result.Text), &body) != nil || body.OK != nil && !*body.OK || body.Failed || body.TimedOut ||
		(len(body.Error) > 0 && string(body.Error) != "null" && string(body.Error) != `""`) {
		return false
	}
	if name == "wait_agents" {
		for _, worker := range body.Agents {
			if worker.ID == "" || worker.Status != "done" || worker.Error != "" {
				return false
			}
		}
		return len(body.Agents) > 0
	}
	// A plain string or an empty acknowledgement gives no structured
	// evidence to cite. The user can still see a semantic observation.
	var fields map[string]json.RawMessage
	return json.Unmarshal([]byte(result.Text), &fields) == nil && len(fields) > 0
}

func verifyChecklistCompletion(tx *gorm.DB, th *Thread, scope GoalTurnScope, ev *Event) error {
	if err := currentProgressTurn(tx, th, scope.TurnID); err != nil {
		return err
	}
	p, err := latestGoalProgress(tx, th.ID)
	if err != nil {
		return err
	}
	if !p.Ready || p.TurnID != scope.TurnID || p.CallID == "" || p.CallID == scope.CompletionCallID {
		return progressError("call record_goal_progress separately with evidence for every condition in this turn, then call complete_goal only after ready=true")
	}
	ready, _, err := p.validate(GoalChecklist{})
	if err != nil || !ready {
		return progressError("all current conditions must pass")
	}
	// The action is committed before the tool result. A crash in between,
	// a stale receipt, new work, an edit or a re-open cannot certify completion.
	var tail []Event
	if err := tx.Select("seq", "kind", "text", "tool_call_id", "err", "agent_id", "worker_generation", "turn_id").
		Where("thread_id = ? AND seq > ? AND kind IN ?", th.ID, p.Seq, []string{"tool_call", "tool_result", "builtin_tool", "goal_resumed", "goal_complete", "steer"}).
		Order("seq DESC").Limit(4).Find(&tail).Error; err != nil {
		return err
	}
	for _, row := range tail {
		if row.TurnID != scope.TurnID {
			return progressError("a different turn intervened; recheck the current objective")
		}
	}
	if len(tail) > 0 && tail[0].Kind == "tool_call" && tail[0].ToolCallID == scope.CompletionCallID && goalManagerToolEvent(tail[0]) && strings.HasPrefix(tail[0].Text, "complete_goal(") {
		tail = tail[1:]
	}
	if len(tail) == 2 && tail[1].Kind == "tool_call" && tail[1].ToolCallID == p.CallID && goalManagerToolEvent(tail[1]) && strings.HasPrefix(tail[1].Text, "record_goal_progress(") {
		tail = tail[:1]
	}
	var result struct {
		OK    bool  `json:"ok"`
		Ready bool  `json:"ready"`
		Seq   int64 `json:"progress_seq"`
	}
	if len(tail) != 1 || tail[0].Kind != "tool_result" || tail[0].ToolCallID != p.CallID || !goalManagerToolEvent(tail[0]) || json.Unmarshal([]byte(tail[0].Text), &result) != nil || !result.OK || !result.Ready || result.Seq != p.Seq {
		return progressError("work changed or its progress receipt is missing; verify again with record_goal_progress")
	}
	var completion struct {
		Summary     string `json:"summary,omitempty"`
		ProgressSeq int64  `json:"progress_seq"`
	}
	if err := json.Unmarshal([]byte(ev.Text), &completion); err != nil {
		return err
	}
	completion.ProgressSeq = p.Seq
	text, err := json.Marshal(completion)
	ev.Text = string(text)
	return err
}
