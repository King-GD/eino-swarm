package engine

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"
)

// A check can have independent findings. Bound a run of successful reports
// even when the model keeps changing their wording and call IDs.
const maxConsecutiveReports = 4

var errScheduleReportsReady = errors.New("scheduled reports ready for verification")

// The answer buffer's mutex protects the whole batch. Parallel calls may
// finish in any order. A refusal or another tool still needs a model response.
type scheduleReportSequence struct {
	remaining int
	submitted int
	repeated  bool
	queued    map[string]string // trimmed ordinary findings -> original tool call
	restored  map[string]*pendingScheduleAnswer
}

func (s *scheduleReportSequence) begin(calls []schema.ToolCall) {
	if s.remaining != 0 || len(calls) == 0 {
		*s = scheduleReportSequence{}
	}
	for _, call := range calls {
		if call.Function.Name != ToolReportSchedule {
			*s = scheduleReportSequence{}
			return
		}
	}
	s.remaining = len(calls)
}

// A restart can leave a committed report before any final answer. Seed the
// first resumed batch with those identities, never a prior verification
// decision or an earlier turn's findings.
func (s *scheduleReportSequence) restore(turn *store.Turn, rows []store.PendingScheduleAnswer) *scheduleAnswerError {
	for i := range rows {
		row := &rows[i]
		if row.Kind != "report" || row.State != "pending" {
			continue
		}
		report, failure := decodeRestoredScheduleAnswer(turn, row)
		if failure != nil {
			return failure
		}
		if report.HistoryReport != nil || row.ID != turn.ID+":"+report.ToolCallID {
			continue
		}
		var receipt struct {
			OK      bool `json:"ok"`
			Pending bool `json:"report_pending"`
			Quiet   bool `json:"quiet"`
		}
		if report.ToolCallID == "" || len(report.Events) != 1 || len(report.Text) > 1 ||
			json.Unmarshal([]byte(report.ToolResult), &receipt) != nil || !receipt.OK || !receipt.Pending || receipt.Quiet != (len(report.Text) == 0) {
			return &scheduleAnswerError{Code: "answer_restore_invalid"}
		}
		if s.restored == nil {
			s.restored = make(map[string]*pendingScheduleAnswer)
		}
		s.restored[report.ToolCallID] = report
	}
	return nil
}

// The store may contain findings from before a new inspection or steer.
// Use only the uninterrupted report suffix in the first actual manager
// input. A runtime restart notice is transparent, human input never is.
func (s *scheduleReportSequence) resume(messages []*schema.Message) {
	restored := s.restored
	s.restored = nil
	i := len(messages) - 1
	if i >= 0 && isRuntimeMessage(messages[i]) && messages[i].Content == resumeCue {
		i--
	}
	for ; i >= 1; i -= 2 {
		call, result := messages[i-1], messages[i]
		if call == nil || result == nil || result.Role != schema.Tool || call.Role != schema.Assistant ||
			len(call.ToolCalls) != 1 || call.ToolCalls[0].Function.Name != ToolReportSchedule || call.ToolCalls[0].ID != result.ToolCallID {
			break
		}
		report := restored[result.ToolCallID]
		if report == nil || result.Content != report.ToolResult {
			break
		}
		s.remember(report)
	}
}

func (s *scheduleReportSequence) remember(report *pendingScheduleAnswer) {
	if s.queued == nil {
		s.queued = make(map[string]string)
	}
	findings := ""
	if len(report.Text) == 1 {
		findings = report.Text[0]
	}
	s.queued[findings] = report.ToolCallID
}

// The caller holds goalWakeMu across lookup, mutation and private save.
// Do not merge structured history reports by rendered text. Their underlying
// sources must be checked independently.
func (b *managerAnswerBuffer) queuedReport(findings string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	id := b.reports.queued[findings]
	if id == "" {
		return ""
	}
	body, _ := json.Marshal(map[string]any{
		"ok": true, "quiet": findings == "", "report_pending": true,
		"armed_this_turn": false, "duplicate_of": id,
	})
	return string(body)
}

func (b *managerAnswerBuffer) submittedReport(result string, candidate *pendingScheduleAnswer) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.reports.remaining > 0 {
		b.reports.remaining--
		b.reports.submitted++
		if candidate == nil {
			b.reports.repeated = true
		} else if candidate.HistoryReport == nil {
			b.reports.remember(candidate)
		}
	}
	return result
}

func (b *managerAnswerBuffer) reportsReady() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.reports.ready()
}

func (s *scheduleReportSequence) ready() bool {
	return s.remaining == 0 && (s.repeated || s.submitted >= maxConsecutiveReports)
}

// Registry has already captured the real tool results. Yield before the
// next model request so normal report verification, Stop and worker ownership
// still decide whether the check can finish.
func (b *managerAnswerBuffer) BeforeModelRewriteState(ctx context.Context, state *adk.ChatModelAgentState, _ *adk.ModelContext) (context.Context, *adk.ChatModelAgentState, error) {
	if state == nil || len(state.Messages) == 0 || ctx.Err() != nil {
		return ctx, state, nil
	}
	last := state.Messages[len(state.Messages)-1]
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.reports.restored != nil {
		b.reports.resume(state.Messages)
	}
	if last != nil && last.Role == schema.Tool && b.reports.ready() {
		return ctx, state, errScheduleReportsReady
	}
	if last != nil && last.Role == schema.User && (b.reports.submitted > 0 || b.reports.remaining > 0) {
		b.reports = scheduleReportSequence{}
	}
	return ctx, state, nil
}
