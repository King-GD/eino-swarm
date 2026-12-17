package engine

import (
	"encoding/json"

	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// KindModelAttemptRejected describes an individual Responses refusal inside a model call.
const KindModelAttemptRejected = "model_attempt_rejected"

// callRecorder persists one row per model call so `zwai trace <turn>` can
// explain where a turn's time went.
func (e *Engine) callRecorder(threadID, turnID string) provider.Recorder {
	return func(r provider.CallRecord) {
		if r.Backoff != nil {
			e.recordModelBackoff(threadID, turnID, r)
			return
		}
		if r.GatewayTool != nil {
			e.recordGatewayTool(threadID, turnID, r.AgentID, *r.GatewayTool)
			return
		}
		if r.ModelAttemptRejection != nil {
			// The diagnostic is separate from usage: a preflight rejection
			// may have preceded the one request that did model work.
			body, _ := json.Marshal(r.ModelAttemptRejection)
			e.record(store.Event{
				ThreadID: threadID, TurnID: turnID, AgentID: r.AgentID,
				Kind: KindModelAttemptRejected, Text: string(body), WorkerGeneration: r.WorkerGeneration,
			})
			return
		}
		rec := &store.LLMCall{
			ThreadID: threadID, TurnID: turnID, AgentID: r.AgentID,
			WorkerGeneration: r.WorkerGeneration,
			ProviderID:       r.ProviderID, Model: r.Model,
			InputMsgs: r.InputMsgs, InputChars: r.InputChars, OutputChars: r.OutputChars,
			PromptTokens: r.PromptTokens, CompletionTokens: r.CompletionTokens,
			TotalTokens: r.TotalTokens, CachedTokens: r.CachedTokens,
			ReasoningTokens: r.ReasoningTokens,
			FinishReason:    r.FinishReason, ResponseStatus: r.ResponseStatus,
			ToolCallSignal: r.ToolCallSignal, RequestID: r.RequestID,
			DurationMS: r.Duration.Milliseconds(),
		}
		if r.Err != nil {
			rec.Err = r.Err.Error()
		}
		if err := e.store.AppendLLMCall(rec); err != nil {
			e.logPersistFailure("could not record a model call", err, "turn", turnID)
			return
		}
		e.recordBuiltinTools(rec, r.BuiltinTools)
		if isAuxiliaryAgent(r.AgentID) {
			return
		}
		e.emitUsage(threadID, turnID)
	}
}
