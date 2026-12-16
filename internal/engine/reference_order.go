package engine

import (
	"context"
	"slices"
	"sync/atomic"

	"github.com/LubyRuffy/eino-swarm/internal/memory"
	"github.com/LubyRuffy/eino-tools/edit"
	"github.com/LubyRuffy/eino-tools/write"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
)

// A tool batch runs in parallel. An artifact or memory change in the same
// batch cannot reflect a newly requested project reference. Keep the read
// and return a normal refusal. Only a new manager decision can submit again.
type referenceOrder struct {
	adk.BaseChatModelAgentMiddleware
	reading atomic.Bool
	target  *memoryScope
	values  []uint64
}

const pendingReferenceResult = `{"ok":false,"code":"project_evidence_pending","error":"This change was not applied. A project lookup in the same batch cannot inform it yet. Inspect the returned evidence before submitting changes separately."}`

func (r *referenceOrder) AfterModelRewriteState(ctx context.Context, state *adk.ChatModelAgentState, _ *adk.ModelContext) (context.Context, *adk.ChatModelAgentState, error) {
	var reply *schema.Message
	if state != nil && len(state.Messages) != 0 {
		reply = state.Messages[len(state.Messages)-1]
	}
	r.reading.Store(reply != nil && reply.Role == schema.Assistant && slices.ContainsFunc(reply.ToolCalls, func(c schema.ToolCall) bool {
		return c.Function.Name == memory.ToolProjectTopic
	}))
	return ctx, state, nil
}

func dependentPublication(t *adk.ToolContext) bool {
	if t != nil {
		switch t.Name {
		case write.ToolName, edit.ToolName, ToolProposePlan, memory.ToolMemory, memory.ToolSkillManage:
			return true
		}
	}
	return false
}

func (r *referenceOrder) WrapInvokableToolCall(_ context.Context, next adk.InvokableToolCallEndpoint, t *adk.ToolContext) (adk.InvokableToolCallEndpoint, error) {
	if !dependentPublication(t) {
		return next, nil
	}
	return func(ctx context.Context, args string, opts ...tool.Option) (string, error) {
		if r.reading.Load() {
			return pendingReferenceResult, nil
		}
		return next(ctx, args, opts...)
	}, nil
}

func (r *referenceOrder) WrapStreamableToolCall(_ context.Context, next adk.StreamableToolCallEndpoint, t *adk.ToolContext) (adk.StreamableToolCallEndpoint, error) {
	if !dependentPublication(t) {
		return next, nil
	}
	return func(ctx context.Context, args string, opts ...tool.Option) (*schema.StreamReader[string], error) {
		if r.reading.Load() {
			return schema.StreamReaderFromArray([]string{pendingReferenceResult}), nil
		}
		return next(ctx, args, opts...)
	}, nil
}
