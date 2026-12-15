package engine

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/LubyRuffy/eino-swarm/internal/mcpclient"
	"github.com/LubyRuffy/eino-swarm/internal/memory"
	"github.com/LubyRuffy/eino-swarm/internal/tools"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
)

// liveToolOffer applies the current built-in and MCP switches to each model
// request. The agent keeps the tools it was built with; ADK persists the tool
// list returned here, and a nil list is filled back in from that original set.
// The remembered list is what lets a switch come back on without waiting for
// another turn. A tool this turn never mounted is still absent until the next
// turn builds a toolset.
type liveToolOffer struct {
	adk.BaseChatModelAgentMiddleware
	recovery *goalRecoveryGuard
	known    []*schema.ToolInfo
	deferred []*schema.ToolInfo
	allow    func(string) bool
	// Omitted tools can still return their normal refusal for a guessed or replayed call.
	omitFromModel func(string) bool
	// A retained worker can span an idle transition into planning while
	// its model is still generating a tool call.
	workerReadOnly func(context.Context) bool
	memoryWrites   *memoryWriteScope
}

func (e *Engine) liveToolOffer() *liveToolOffer {
	return &liveToolOffer{allow: e.toolOfferAllowed}
}

var _ adk.ChatModelAgentMiddleware = (*liveToolOffer)(nil)

func (e *Engine) toolOfferAllowed(name string) bool {
	if e == nil || e.cfg == nil {
		return true
	}
	if name == desktopPeerDelegateName {
		return e.cfg.DesktopPeersAllowed()
	}
	snap := e.cfg.Snapshot()
	if isTaskPanelTool(name) && !*snap.TaskPanels.WithDefaults().Enabled {
		return false
	}
	return tools.Offered(snap.Tools, name) && e.mcpOffered(snap.MCP.Servers, name)
}

func (o *liveToolOffer) BeforeModelRewriteState(ctx context.Context, state *adk.ChatModelAgentState, _ *adk.ModelContext) (context.Context, *adk.ChatModelAgentState, error) {
	if failure := mcpclient.ExecutionFailure(ctx); failure != nil {
		return ctx, state, failure
	}
	if o == nil || state == nil {
		return ctx, state, nil
	}
	readOnly := o.workerReadOnly != nil && o.workerReadOnly(ctx)
	o.recovery.observe(state.Messages)
	withdrawn := o.memoryWrites.check(ctx) != nil
	offered := func(name string) bool {
		if withdrawn && slices.Contains(memory.WriteNames(), name) {
			return false
		}
		if readOnly && workerMutation(name) {
			return false
		}
		return (o.omitFromModel == nil || !o.omitFromModel(name)) && (o.allow == nil || o.allow(name))
	}
	state.ToolInfos = selectOfferedTools(state.ToolInfos, &o.known, offered)
	state.DeferredToolInfos = selectOfferedTools(state.DeferredToolInfos, &o.deferred, offered)
	return ctx, state, nil
}

func (o *liveToolOffer) WrapInvokableToolCall(_ context.Context, next adk.InvokableToolCallEndpoint, tCtx *adk.ToolContext) (adk.InvokableToolCallEndpoint, error) {
	allowed := o.allows(tCtx)
	return func(ctx context.Context, args string, opts ...tool.Option) (string, error) {
		if failure := mcpclient.ExecutionFailure(ctx); failure != nil {
			return "", failure
		}
		if !allowed || o.workerRestricted(ctx, tCtx) {
			return switchedOffToolResult(tCtx.Name), nil
		}
		if o != nil && o.recovery.refuses(tCtx, args) {
			return goalCheckEffectsResult, nil
		}
		return next(ctx, args, opts...)
	}, nil
}

func (o *liveToolOffer) WrapStreamableToolCall(_ context.Context, next adk.StreamableToolCallEndpoint, tCtx *adk.ToolContext) (adk.StreamableToolCallEndpoint, error) {
	allowed := o.allows(tCtx)
	return func(ctx context.Context, args string, opts ...tool.Option) (*schema.StreamReader[string], error) {
		if failure := mcpclient.ExecutionFailure(ctx); failure != nil {
			return nil, failure
		}
		if !allowed || o.workerRestricted(ctx, tCtx) {
			return schema.StreamReaderFromArray([]string{switchedOffToolResult(tCtx.Name)}), nil
		}
		if o != nil && o.recovery.refuses(tCtx, args) {
			return schema.StreamReaderFromArray([]string{goalCheckEffectsResult}), nil
		}
		return next(ctx, args, opts...)
	}, nil
}

func workerMutation(name string) bool {
	return slices.Contains(tools.MutatingCatalogNames(), name) ||
		strings.HasPrefix(name, "mcp_") || (isTaskPanelTool(name) && name != "read_panel_state")
}

func (o *liveToolOffer) workerRestricted(ctx context.Context, call *adk.ToolContext) bool {
	return o != nil && o.workerReadOnly != nil && call != nil && workerMutation(call.Name) && o.workerReadOnly(ctx)
}

func (o *liveToolOffer) allows(tCtx *adk.ToolContext) bool {
	if o == nil || o.allow == nil || tCtx == nil || tCtx.Name == "" {
		return true
	}
	return o.allow(tCtx.Name)
}

func switchedOffToolResult(name string) string {
	payload, err := json.Marshal(map[string]any{"ok": false, "code": "tool_switched_off", "tool": name})
	if err != nil {
		return `{"ok":false,"code":"tool_switched_off"}`
	}
	return string(payload)
}

// selectOfferedTools remembers every tool seen for this agent and returns the
// ones the current switches still allow. An empty non-nil result stays empty:
// nil would be replaced by the agent's original list on the next request.
func selectOfferedTools(current []*schema.ToolInfo, known *[]*schema.ToolInfo, allow func(string) bool) []*schema.ToolInfo {
	if known == nil {
		empty := []*schema.ToolInfo{}
		known = &empty
	}
	seen := make(map[string]struct{}, len(*known))
	for _, info := range *known {
		if info != nil && info.Name != "" {
			seen[info.Name] = struct{}{}
		}
	}
	for _, info := range current {
		if info == nil || info.Name == "" {
			continue
		}
		if _, ok := seen[info.Name]; ok {
			continue
		}
		*known = append(*known, info)
		seen[info.Name] = struct{}{}
	}
	if len(*known) == 0 {
		if current == nil {
			return nil
		}
		return []*schema.ToolInfo{}
	}
	offered := make([]*schema.ToolInfo, 0, len(*known))
	for _, info := range *known {
		if info == nil || info.Name == "" {
			continue
		}
		if allow == nil || allow(info.Name) {
			offered = append(offered, info)
		}
	}
	return offered
}
