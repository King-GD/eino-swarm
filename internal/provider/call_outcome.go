package provider

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/cloudwego/eino/schema"
)

// A collector is scoped to one recorded attempt. The HTTP reader can be ahead
// of the SDK, including when the downstream stream closes early.
type callOutcomeKey struct{}
type callOutcome struct {
	mu                              sync.Mutex
	requestID, finish, status       string
	observed, raw, decoded, unknown bool
}

func observeCallOutcome(ctx context.Context, enabled bool) (context.Context, *callOutcome) {
	if !enabled {
		return ctx, nil
	}
	o := &callOutcome{}
	return context.WithValue(ctx, callOutcomeKey{}, o), o
}

func outcomeFor(ctx context.Context) *callOutcome {
	o, _ := ctx.Value(callOutcomeKey{}).(*callOutcome)
	return o
}

// A provider may put arbitrary text in a reason. Keep only protocol values.
func terminalReason(reason string) string {
	switch reason {
	case "", "stop", "length", "tool_calls", "function_call", "content_filter", "max_tokens", "max_output_tokens", "max_messages", "steered", "end_turn", "stop_sequence", "tool_use", "error":
		return reason
	}
	return "other"
}

func (o *callOutcome) message(m *schema.Message) {
	if o == nil || m == nil {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if m.ResponseMeta != nil && m.ResponseMeta.FinishReason != "" {
		o.finish = terminalReason(m.ResponseMeta.FinishReason)
	}
	o.decoded = o.decoded || len(m.ToolCalls) > 0
}

func (o *callOutcome) response(event string, r responsesResponse, item responsesItem) {
	if o == nil {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.observed = true
	if item.Type == "function_call" || event == "response.function_call_arguments.delta" || event == "response.function_call_arguments.done" {
		o.raw = true
	}
	for _, out := range r.Output {
		if out.Type == "function_call" {
			o.raw = true
		}
	}
	switch event {
	case "response.incomplete", "response.cancelled", "response.failed":
		o.status = event[len("response."):]
	case "error":
		o.status = "error"
	case "response.completed", "":
		switch r.Status {
		case "completed", "incomplete", "cancelled", "failed":
			o.status = r.Status
		default:
			o.status = "unknown"
		}
	}
	if o.status == "incomplete" {
		o.finish = terminalReason(r.IncompleteDetails.Reason)
	}
}

// An item with a malformed arguments field can fail the typed Responses
// decoder before any preview. Only look at the envelope on that error path.
func (o *callOutcome) malformedResponse(raw []byte) {
	if o == nil {
		return
	}
	type item struct {
		Type string `json:"type"`
	}
	type result struct {
		Output []item `json:"output"`
		Status string `json:"status"`
	}
	var envelope struct {
		result
		Type     string `json:"type"`
		Item     item   `json:"item"`
		Response result `json:"response"`
	}
	if json.Unmarshal(raw, &envelope) == nil {
		r := envelope.result
		if envelope.Type != "" {
			r = envelope.Response
		}
		for _, v := range r.Output {
			if v.Type == "function_call" {
				envelope.Item = v
				break
			}
		}
		o.response(envelope.Type, responsesResponse{Status: r.Status}, responsesItem{Type: envelope.Item.Type})
	}
	o.mu.Lock()
	o.unknown = true
	o.mu.Unlock()
}

func (o *callOutcome) apply(rec *CallRecord) {
	if o == nil {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	rec.RequestID, rec.FinishReason, rec.ResponseStatus = o.requestID, o.finish, o.status
	switch {
	case o.decoded:
		rec.ToolCallSignal = "decoded"
	case o.raw || o.finish == "tool_calls" || o.finish == "function_call" || o.finish == "tool_use":
		rec.ToolCallSignal = "unparsed"
	case o.unknown:
		rec.ToolCallSignal = "unknown"
	case o.observed:
		rec.ToolCallSignal = "none"
	}
}
