package engine

import (
	"context"
	"encoding/json"
	"errors"
	"sync"

	"github.com/LubyRuffy/eino-swarm/internal/store"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

const pendingScheduleAnswerKey = "zwai_pending_schedule_answer"

// Manager prose stays private until admission. Tool previews that follow
// pending prose wait at the same generation boundary to preserve its order.
type managerAnswerBuffer struct {
	adk.BaseChatModelAgentMiddleware
	acc             *accumulator
	id              string
	mu              sync.Mutex
	complete        []swarm.Notification
	pending         *swarm.Notification
	previews        []swarm.Notification
	admitCommentary func(swarm.Notification, []string) bool
	toolCommentary  []string
	generated       []*schema.Message
	textWithTools   bool
	reportFailure   *scheduleAnswerError
	reports         scheduleReportSequence
	historyReport   *pendingHistoryReport
	historyScope    *string
	delivery        scheduleAnswerDelivery
}

type scheduleAnswerBufferContextKey struct{}

func (b *managerAnswerBuffer) reportStatus(failure *scheduleAnswerError) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reportFailure = failure
}

func (b *managerAnswerBuffer) reportError() *scheduleAnswerError {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.reportFailure
}

func newManagerAnswerBuffer(acc *accumulator) *managerAnswerBuffer {
	return &managerAnswerBuffer{acc: acc, id: storeAnswerID()}
}

func (b *managerAnswerBuffer) WrapModel(_ context.Context, inner model.BaseModel[*schema.Message], _ *adk.ModelContext) (model.BaseModel[*schema.Message], error) {
	return &pendingAnswerModel{inner: inner, id: b.id}, nil
}

type pendingAnswerModel struct {
	inner model.BaseModel[*schema.Message]
	id    string
}

func (m *pendingAnswerModel) Generate(ctx context.Context, messages []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	out, err := m.inner.Generate(ctx, messages, opts...)
	return markPendingAnswer(out, m.id), err
}

func (m *pendingAnswerModel) Stream(ctx context.Context, messages []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	out, err := m.inner.Stream(ctx, messages, opts...)
	if err != nil {
		return nil, err
	}
	marked := false
	return schema.StreamReaderWithConvert(out, func(chunk *schema.Message) (*schema.Message, error) {
		if marked || chunk == nil {
			return chunk, nil
		}
		marked = true
		return markPendingAnswer(chunk, m.id), nil
	}), nil
}

func markPendingAnswer(m *schema.Message, id string) *schema.Message {
	if m == nil {
		return nil
	}
	cp := *m
	cp.Extra = make(map[string]any, len(m.Extra)+1)
	for k, v := range m.Extra {
		cp.Extra[k] = v
	}
	cp.Extra[pendingScheduleAnswerKey] = id
	return &cp
}

func (b *managerAnswerBuffer) AfterModelRewriteState(ctx context.Context, state *adk.ChatModelAgentState, _ *adk.ModelContext) (context.Context, *adk.ChatModelAgentState, error) {
	if n := len(state.Messages); n > 0 {
		m := state.Messages[n-1]
		if m != nil && m.Role == schema.Assistant {
			b.mu.Lock()
			b.reports.begin(m.ToolCalls)
			// The last middleware may have narrowed the offer for this request.
			b.textWithTools = len(state.ToolInfos) > 0 && len(m.ToolCalls) == 0
			if m.Content != "" {
				b.generated = append(b.generated, m)
			}
			b.mu.Unlock()
		}
	}
	return ctx, state, nil
}

func (b *managerAnswerBuffer) onNotify(n swarm.Notification) {
	if !isManagerAgent(n.AgentID) {
		b.acc.onNotify(n)
		return
	}
	b.mu.Lock()
	switch n.Kind {
	case swarm.NotifyDelta:
		copy := n
		b.pending = &copy
		b.mu.Unlock()
		// Preserve the normal boundary between thinking and answering.
		b.acc.gate.Lock()
		b.acc.flushKeyLocked(liveKey(n.AgentID, swarm.NotifyReasoningDelta.String(), ""))
		b.acc.flushReasoning(n.AgentID)
		b.acc.gate.Unlock()
		return
	case swarm.NotifyAgentMessage:
		b.complete = append(b.complete, n)
		b.pending = nil
		b.previews = nil
		b.mu.Unlock()
		return
	case swarm.NotifyToolCallDelta:
		if b.pending != nil {
			if n.MessageID != "" && n.MessageID == b.pending.MessageID {
				b.bufferToolPreview(n)
			}
			b.mu.Unlock()
			return
		}
	case swarm.NotifyToolCall:
		var pending *swarm.Notification
		var prefix []string
		if b.pending != nil && b.pending.MessageID == n.MessageID {
			pending, b.pending = b.pending, nil
			// The model state reader can advance ahead of this consumer.
			// Classify only the prose whose tool boundaries we have seen.
			b.toolCommentary = append(b.toolCommentary, pending.Text)
			prefix = append([]string(nil), b.toolCommentary...)
		}
		preview := b.takeToolPreview(n)
		b.mu.Unlock()
		b.beforeTool(pending, preview, prefix)
		b.acc.onNotify(n)
		return
	case swarm.NotifyTurn, swarm.NotifyGenerationInterrupted:
		b.pending, b.previews = nil, nil
	case swarm.NotifyDone, swarm.NotifyError:
		n.Text = ""
	}
	b.mu.Unlock()
	b.acc.onNotify(n)
}

func (b *managerAnswerBuffer) bufferToolPreview(n swarm.Notification) {
	for i := range b.previews {
		if b.previews[i].ToolCallID == n.ToolCallID {
			b.previews[i] = n
			return
		}
	}
	b.previews = append(b.previews, n)
}

func (b *managerAnswerBuffer) takeToolPreview(call swarm.Notification) *swarm.Notification {
	for i, preview := range b.previews {
		if preview.ToolCallID == call.ToolCallID && preview.MessageID == call.MessageID {
			b.previews = append(b.previews[:i], b.previews[i+1:]...)
			return &preview
		}
	}
	return nil
}

func (b *managerAnswerBuffer) beforeTool(pending, preview *swarm.Notification, prefix []string) {
	if pending != nil {
		pending.Kind = swarm.NotifyAgentMessage
		if b.admitCommentary == nil || !b.admitCommentary(*pending, prefix) {
			b.mu.Lock()
			b.complete = append(b.complete, *pending)
			b.mu.Unlock()
		}
	}
	if preview != nil {
		b.acc.onNotify(*preview)
	}
}

func (e *Engine) admitManagerCommentary(ctx context.Context, turn *store.Turn, event store.Event, prefix []string) bool {
	required, _, failure := e.historyAnswerMode(turn)
	if failure != nil || required || ctx.Err() != nil {
		return false
	}
	classification, failure := e.classifyScheduleAnswer(ctx, turn, prefix, scheduleAnswerReview{})
	if failure != nil || len(classification.claims) > 0 || ctx.Err() != nil {
		return false
	}
	return e.admitManagerProse(ctx, turn.ThreadID, turn.ID, nil, []store.Event{event}, nil) == nil
}

func (b *managerAnswerBuffer) textLocked() []string {
	var text []string
	for _, m := range b.generated {
		text = append(text, m.Content)
	}
	return text
}

func (b *managerAnswerBuffer) publish(expected []store.Schedule) *scheduleAnswerError {
	b.mu.Lock()
	notes := b.complete
	b.mu.Unlock()
	if len(notes) == 0 {
		return nil
	}
	e := b.acc.engine
	events := make([]store.Event, len(notes))
	for i, n := range notes {
		events[i] = b.acc.event(n, swarm.NotifyAgentMessage.String())
	}
	if failure := e.admitScheduleAnswer(b.acc.threadID, b.acc.turnID, expected, events); failure != nil {
		return failure
	}
	b.mu.Lock()
	b.complete = nil
	b.mu.Unlock()
	return nil
}

func (b *managerAnswerBuffer) accept(res swarm.RunResult) swarm.RunResult {
	out := make([]adk.Message, len(res.Transcript))
	for i, m := range res.Transcript {
		out[i] = m
		if m == nil || m.Extra[pendingScheduleAnswerKey] != b.id {
			continue
		}
		cp := *m
		cp.Extra = make(map[string]any, len(m.Extra))
		for k, v := range m.Extra {
			if k != pendingScheduleAnswerKey {
				cp.Extra[k] = v
			}
		}
		out[i] = &cp
	}
	res.Transcript = out
	return res
}

// Pending text cannot become a durable compacted fact before admission.
// Keep the actual tool calls, results and reasoning while removing prose.
func withoutPendingManagerProse(messages []*schema.Message) []*schema.Message {
	out := make([]*schema.Message, 0, len(messages))
	for _, m := range messages {
		if m == nil || m.Extra[pendingScheduleAnswerKey] == nil {
			out = append(out, m)
			continue
		}
		cp := withoutScheduleAnswerProse(m)
		if len(cp.ToolCalls) == 0 && cp.ReasoningContent == "" && cp.Extra["responses_output"] == nil {
			continue
		}
		out = append(out, cp)
	}
	return out
}

// A new generation inherits tool and reasoning context from the previous
// attempt. The private answer row still owns that attempt's identity.
func supersededManagerHistory(messages []adk.Message) []adk.Message {
	history := withoutPendingManagerProse(messages)
	for _, message := range history {
		if message != nil && message.Extra[pendingScheduleAnswerKey] != nil {
			// The filter copied every marked message before removing prose.
			delete(message.Extra, pendingScheduleAnswerKey)
		}
	}
	return history
}

func (e *Engine) admitScheduleAnswer(threadID, turnID string, expected []store.Schedule, events []store.Event, candidates ...string) *scheduleAnswerError {
	return e.admitScheduleAnswerWithHistory(threadID, turnID, expected, events, nil, candidates...)
}

func (e *Engine) admitScheduleAnswerWithHistory(threadID, turnID string, expected []store.Schedule, events []store.Event, history *store.HistoryEvidence, candidates ...string) *scheduleAnswerError {
	return e.admitManagerProse(context.Background(), threadID, turnID, expected, events, history, candidates...)
}

func (e *Engine) admitManagerProse(ctx context.Context, threadID, turnID string, expected []store.Schedule, events []store.Event, history *store.HistoryEvidence, candidates ...string) *scheduleAnswerError {
	// Stop/restart ownership and publication share the established rt.mu ->
	// recordMu order. A still-running turn row alone does not prove ownership.
	rt := e.runtimeFor(threadID)
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if !rt.running || rt.turnID != turnID {
		return &scheduleAnswerError{Code: "answer_owner_ended"}
	}
	if rt.userStopped || rt.abandoned {
		return &scheduleAnswerError{Code: "answer_owner_stopped"}
	}
	if len(candidates) > 0 && rt.reg != nil && rt.reg.HasPendingSteers() {
		return &scheduleAnswerError{Code: "answer_superseded"}
	}
	e.recordMu.Lock()
	defer e.recordMu.Unlock()
	if ctx.Err() != nil {
		return interruptedScheduleAnswer(ctx)
	}
	if _, dropped := e.droppedTurns[turnID]; dropped {
		return &scheduleAnswerError{Code: "answer_owner_deleted"}
	}
	// A worker can start a history read while manager policy verification is
	// pending. Tool-call recording shares recordMu, so the final mode decision
	// cannot race a newly durable query/request into an unstructured answer.
	if history == nil {
		for _, event := range events {
			if (event.Kind != swarm.NotifyAgentMessage.String() && event.Kind != KindScheduleReport) || event.Text == "" {
				continue
			}
			required, queried, failure := e.historyAnswerMode(&store.Turn{ID: turnID, ThreadID: threadID})
			if failure != nil {
				return failure
			}
			if !required {
				break
			}
			prose := true
			if event.Kind == KindScheduleReport {
				var report struct {
					Findings string `json:"findings"`
				}
				if err := json.Unmarshal([]byte(event.Text), &report); err != nil {
					return &scheduleAnswerError{Code: "history_report_invalid", Cause: err}
				}
				prose = report.Findings != ""
			}
			if !prose {
				continue
			}
			if !queried {
				return &scheduleAnswerError{Code: "history_read_required"}
			}
			return &scheduleAnswerError{Code: "history_report_invalid"}
		}
	}
	if err := e.store.AdmitScheduleAnswerWithHistory(threadID, turnID, expected, events, history, candidates...); err != nil {
		if errors.Is(err, store.ErrScheduleAnswerAlreadyAdmitted) {
			return nil
		}
		if errors.Is(err, store.ErrScheduleAnswerStopped) {
			rt.userStopped = true
			if rt.cancel != nil {
				rt.cancel()
			}
			return &scheduleAnswerError{Code: "answer_owner_stopped", Cause: err}
		}
		code := "answer_storage_failed"
		if errors.Is(err, store.ErrHistoryEvidenceChanged) {
			code = "history_source_changed"
		} else if errors.Is(err, store.ErrScheduleAnswerChanged) {
			code = "schedule_state_changed"
		} else {
			e.log.Warn("could not persist an admitted manager answer", "thread", threadID, "turn", turnID, "code", code, "err", err)
		}
		return &scheduleAnswerError{Code: code, Cause: err}
	}
	for _, ev := range events {
		e.broadcast(ev)
	}
	e.reindex(threadID)
	return nil
}

// Marked model outputs retain identity across compaction copies. Never remove
// prior/user messages by text similarity when rejecting this attempt's prose.
func (b *managerAnswerBuffer) reject(res swarm.RunResult) swarm.RunResult {
	res.Final = ""
	out := make([]adk.Message, 0, len(res.Transcript))
	for _, m := range res.Transcript {
		if m != nil && m.Extra[pendingScheduleAnswerKey] == b.id {
			cp := withoutScheduleAnswerProse(m)
			delete(cp.Extra, pendingScheduleAnswerKey)
			if len(cp.ToolCalls) == 0 && cp.ReasoningContent == "" && cp.Extra["responses_output"] == nil {
				continue
			}
			out = append(out, cp)
		} else {
			out = append(out, m)
		}
	}
	res.Transcript = out
	return res
}
