package engine

import (
	"encoding/json"
	"slices"
	"strings"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// Older engines could leave one pending row per loop iteration. Keep every
// original receipt and commit one publication with all of its decisions.
type pendingReportBatch struct {
	rows      []*store.PendingScheduleAnswer
	candidate *pendingScheduleAnswer
}

func (e *Engine) pendingReportBatches(turn *store.Turn) ([]pendingReportBatch, *scheduleAnswerError) {
	rows, err := e.store.ListPendingScheduleAnswers(turn.ID)
	if err != nil {
		return nil, &scheduleAnswerError{Code: "answer_storage_failed", Cause: err}
	}
	var batches []pendingReportBatch
	var previous *pendingScheduleAnswer
	var calls map[string]completedReportCall
	for i := range rows {
		row := &rows[i]
		if row.Kind != "report" || row.State != "pending" {
			previous = nil
			continue
		}
		candidate, failure := decodeRestoredScheduleAnswer(turn, row)
		if failure != nil {
			return nil, failure
		}
		// A follower with a retry history already owns its own verification
		// budget. Never replace it with the preceding candidate's verdict.
		if row.Attempts == 0 && samePendingReport(turn.ID, previous, candidate) {
			if calls == nil {
				events, err := e.store.ListEventsByTurn(turn.ThreadID, turn.ID)
				if err != nil {
					return nil, &scheduleAnswerError{Code: "answer_storage_failed", Cause: err}
				}
				calls = consecutiveReportCalls(events)
			}
			if current := calls[candidate.ToolCallID]; current.previous == previous.ToolCallID &&
				current.receipt == candidate.ToolResult && calls[previous.ToolCallID].receipt == previous.ToolResult {
				last := &batches[len(batches)-1]
				last.rows = append(last.rows, row)
				previous = candidate
				continue
			}
		}
		batches = append(batches, pendingReportBatch{rows: []*store.PendingScheduleAnswer{row}, candidate: candidate})
		previous = candidate
	}
	return batches, nil
}

type completedReportCall struct {
	previous string
	receipt  string
}

func samePendingReport(turnID string, a, b *pendingScheduleAnswer) bool {
	return a != nil && a.HistoryReport == nil && b.HistoryReport == nil &&
		a.ToolCallID != "" && b.ToolCallID != "" && a.AnswerID == turnID+":"+a.ToolCallID && b.AnswerID == turnID+":"+b.ToolCallID &&
		len(a.Events) == 1 && len(b.Events) == 1 && a.Events[0].Text == b.Events[0].Text &&
		slices.Equal(a.Text, b.Text) && slices.Equal(a.CommittedRearm, b.CommittedRearm)
}

// Candidate ordinal alone cannot prove two reports were consecutive. Require
// the same complete invocation and a successful result before the next call.
// Human input, other tools, parallel calls and unknown events break the chain.
func consecutiveReportCalls(events []store.Event) map[string]completedReportCall {
	links := make(map[string]completedReportCall)
	var prior, open *store.Event
	for i := range events {
		ev := &events[i]
		switch ev.Kind {
		case swarm.NotifyGenerationStarted.String(), swarm.NotifyGenerationCompleted.String(), KindReasoning:
			continue
		case KindSchedule:
			if open != nil {
				continue
			}
		case swarm.NotifyToolCall.String():
			name, args := splitToolCallText(ev.Text)
			if isManagerAgent(ev.AgentID) && ev.ToolCallID != "" && name == ToolReportSchedule &&
				strings.HasSuffix(ev.Text, ")") && json.Valid([]byte(args)) {
				if open != nil {
					prior = nil
				}
				open = ev
				continue
			}
		case swarm.NotifyToolResult.String():
			var result struct {
				OK      bool `json:"ok"`
				Pending bool `json:"report_pending"`
			}
			if open != nil && isManagerAgent(ev.AgentID) && ev.ToolCallID == open.ToolCallID && ev.Err == "" &&
				json.Unmarshal([]byte(ev.Text), &result) == nil && result.OK && result.Pending {
				call := completedReportCall{receipt: ev.Text}
				if prior != nil && prior.Text == open.Text && prior.ToolCallID != open.ToolCallID {
					call.previous = prior.ToolCallID
				}
				links[open.ToolCallID] = call
				prior, open = open, nil
				continue
			}
		}
		prior, open = nil, nil
	}
	return links
}
