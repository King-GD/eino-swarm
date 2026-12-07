package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

type scheduleConfirmation struct {
	English string `json:"en"`
	Chinese string `json:"zh"`
}

const (
	scheduleConfirmationThreadEn = "Armed a check on this conversation"
	scheduleConfirmationJobEn    = "Armed an independent job"
	scheduleConfirmationThreadZh = "已为当前会话安排检查"
	scheduleConfirmationJobZh    = "已安排独立任务"
)

func renderScheduleConfirmation(row *store.Schedule) scheduleConfirmation {
	if row.Status != store.ScheduleActive || row.ID == "" || row.NextRunAt.IsZero() {
		return scheduleConfirmation{}
	}
	var scopeEn, scopeZh string
	switch row.Kind {
	case store.ScheduleThread:
		scopeEn, scopeZh = scheduleConfirmationThreadEn, scheduleConfirmationThreadZh
	case store.ScheduleStandalone:
		scopeEn, scopeZh = scheduleConfirmationJobEn, scheduleConfirmationJobZh
	default:
		return scheduleConfirmation{}
	}
	var cadenceEn, cadenceZh string
	switch {
	case row.DelayS > 0 && row.EveryS == 0 && row.Cron == "":
		cadenceEn, cadenceZh = fmt.Sprintf("once after %d seconds", row.DelayS), fmt.Sprintf("一次性延迟 %d 秒", row.DelayS)
	case row.EveryS > 0 && row.DelayS == 0 && row.Cron == "":
		cadenceEn, cadenceZh = fmt.Sprintf("every %d seconds", row.EveryS), fmt.Sprintf("每 %d 秒", row.EveryS)
	case row.Cron != "" && row.DelayS == 0 && row.EveryS == 0:
		cadenceEn, cadenceZh = fmt.Sprintf("cron %q", row.Cron), fmt.Sprintf("cron %q", row.Cron)
	default:
		return scheduleConfirmation{}
	}
	next := row.NextRunAt.Format(time.RFC3339Nano)
	return scheduleConfirmation{
		English: fmt.Sprintf("%s (ID: %s). Cadence: %s. Next run: %s.", scopeEn, row.ID, cadenceEn, next),
		Chinese: fmt.Sprintf("%s（ID：%s）。周期：%s。下次运行：%s。", scopeZh, row.ID, cadenceZh, next),
	}
}

func scheduleArmedReceiptFields(row *store.Schedule) map[string]any {
	fields := scheduleArmedFields(row)
	if confirmation := renderScheduleConfirmation(row); confirmation != (scheduleConfirmation{}) {
		fields["confirmation"] = confirmation
	}
	return fields
}

// A tool receipt can only establish the entire ordinary final. Any other model
// prose keeps the semantic path, including tool commentary, history reports and
// arbitrary findings submitted through report_schedule.
func scheduleConfirmationCandidate(candidate *pendingScheduleAnswer) string {
	if candidate.Delivery != scheduleDeliveryNormal || candidate.MaxIterations || candidate.HistoryReport != nil ||
		len(candidate.Text) != 1 || len(candidate.Events) != 1 || candidate.Text[0] != candidate.Final ||
		candidate.Events[0].Kind != swarm.NotifyAgentMessage.String() || candidate.Events[0].Text != candidate.Final ||
		strings.ContainsAny(candidate.Final, "\n\r") {
		return ""
	}
	for _, prefix := range []string{scheduleConfirmationThreadEn + " (ID: ", scheduleConfirmationJobEn + " (ID: ",
		scheduleConfirmationThreadZh + "（ID：", scheduleConfirmationJobZh + "（ID："} {
		if strings.HasPrefix(candidate.Final, prefix) {
			return candidate.Final
		}
	}
	return ""
}

// The prefix selects candidates to inspect. Only complete byte equality with
// a durable, explicitly armed receipt and a fresh rendering of its owned row
// can replace classification. Publication still rechecks that row in SQLite.
func (e *Engine) verifyScheduleConfirmation(turn *store.Turn, text string) ([]store.Schedule, *scheduleAnswerError) {
	events, err := e.store.ListTurnEvents(turn.ID)
	if err != nil {
		return nil, &scheduleAnswerError{Code: "schedule_receipt_unavailable", Cause: err}
	}
	run, err := e.scheduleAnswerRun(turn)
	if err != nil {
		return nil, &scheduleAnswerError{Code: "schedule_receipt_unavailable", Cause: err}
	}
	for _, receipt := range e.scheduleAnswerToolReceipts(turn, events, run) {
		if !receipt.currentSource || receipt.ArmedThisTurn == nil || !*receipt.ArmedThisTurn || len(receipt.Confirmation) == 0 {
			continue
		}
		var recorded scheduleConfirmation
		if json.Unmarshal(receipt.Confirmation, &recorded) != nil || text != recorded.English && text != recorded.Chinese {
			continue
		}
		if !hasUniqueScheduleConfirmationPair(events, receipt.toolCallID) {
			continue
		}
		row, err := e.store.GetSchedule(receipt.ID)
		if errors.Is(err, store.ErrNotFound) {
			return nil, &scheduleAnswerError{Code: "schedule_state_changed"}
		}
		if err != nil {
			return nil, &scheduleAnswerError{Code: "schedule_state_unavailable", Cause: err}
		}
		var ownedScheduleID string
		if run != nil && run.Kind == store.ScheduleStandalone {
			ownedScheduleID = run.ScheduleID
		}
		fresh := true
		claim := scheduleAnswerClaim{Scope: "unspecified", ScheduleID: receipt.ID, New: &fresh}
		current := renderScheduleConfirmation(row)
		if !scheduleClaimMatches(claim, *row, turn, map[string]bool{receipt.ID: true}, ownedScheduleID) || current != recorded {
			return nil, &scheduleAnswerError{Code: "schedule_state_changed"}
		}
		return []store.Schedule{*row}, nil
	}
	return nil, nil
}

// Prefer classification when one durable ID can refer to more than one
// manager call or result. Count malformed and unrelated calls too, since the
// legacy semantic receipt reader can skip those while finding older evidence.
func hasUniqueScheduleConfirmationPair(events []store.Event, callID string) bool {
	var callSeen, resultSeen bool
	for _, event := range events {
		if event.ToolCallID != callID || !isManagerAgent(event.AgentID) {
			continue
		}
		switch event.Kind {
		case swarm.NotifyToolCall.String():
			if callSeen {
				return false
			}
			callSeen = true
		case swarm.NotifyToolResult.String():
			if !callSeen || resultSeen {
				return false
			}
			resultSeen = true
		}
	}
	return callSeen && resultSeen
}
