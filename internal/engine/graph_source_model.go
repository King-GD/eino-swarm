package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

const graphSourceRefHeader = "Graph source ref: "
const graphSourceRefField = "__zwai_graph_source_ref"

const graphSourceReceiptWait = 100 * time.Millisecond

func (h *graphDigestHandler) WrapModel(_ context.Context, inner model.BaseChatModel, _ *adk.ModelContext) (model.BaseChatModel, error) {
	if !h.offerSourceRefs || !h.engine.cfg.SwarmSnapshot().Graph {
		return inner, nil
	}
	return &graphSourceModel{BaseChatModel: inner, handler: h}, nil
}

type graphSourceModel struct {
	model.BaseChatModel
	handler *graphDigestHandler
}

func (m *graphSourceModel) Generate(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	return m.BaseChatModel.Generate(ctx, m.inputWithSourceRefs(ctx, input, opts...), opts...)
}

func (m *graphSourceModel) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	return m.BaseChatModel.Stream(ctx, m.inputWithSourceRefs(ctx, input, opts...), opts...)
}

// Clone the request and matched messages at the model boundary so the
// transcript, tool result, and inputs inherited by workers keep their text.
func (m *graphSourceModel) inputWithSourceRefs(ctx context.Context, input []*schema.Message, opts ...model.Option) []*schema.Message {
	if !slices.ContainsFunc(model.GetCommonOptions(nil, opts...).Tools, func(info *schema.ToolInfo) bool {
		return info != nil && info.Name == ToolUpdateGraph
	}) {
		return input
	}
	positions := map[string]int{}
	for i, msg := range input {
		if msg == nil || msg.Role != schema.Tool || msg.ToolCallID == "" {
			continue
		}
		if _, found := positions[msg.ToolCallID]; found {
			positions[msg.ToolCallID] = -1
			continue
		}
		positions[msg.ToolCallID] = i
	}
	if len(positions) == 0 {
		return input
	}
	sources := m.handler.modelEvidenceSources(ctx, func(id string) bool {
		i, found := positions[id]
		return found && i >= 0
	})
	var out []*schema.Message
	for _, source := range sources {
		if i, found := positions[source.ToolCallID]; found && i >= 0 {
			if out == nil {
				out = slices.Clone(input)
			}
			msg := *input[i]
			msg.Content = graphSourceContent(msg.Content, source.Ref)
			out[i] = &msg
		}
	}
	if out != nil {
		return out
	}
	return input
}

// Keep structured tool outputs parseable without changing their existing
// fields or wrapping arrays and scalars in a different shape.
func graphSourceContent(content string, ref int64) string {
	text := strings.TrimSpace(content)
	if strings.HasPrefix(text, "{") {
		var fields map[string]json.RawMessage
		if json.Unmarshal([]byte(text), &fields) == nil {
			if _, exists := fields[graphSourceRefField]; exists {
				return content
			}
			rest := text[1:]
			if len(fields) > 0 {
				rest = "," + rest
			}
			return fmt.Sprintf(`{%q:%d%s`, graphSourceRefField, ref, rest)
		}
	}
	if json.Valid([]byte(text)) {
		return content
	}
	return fmt.Sprintf("%s%d\n\n%s", graphSourceRefHeader, ref, content)
}

func (h *graphDigestHandler) modelEvidenceSources(ctx context.Context, visible func(string) bool) []store.GraphEvidenceSource {
	// The iterator may deliver a tool result to React before its notification
	// reaches the store. Subscribe before reading so a concurrent commit
	// can wake the model request. Only the durable read grants a ref.
	sub := h.engine.Subscribe(h.threadID)
	defer sub.Close()
	caller := store.GraphCaller{ThreadID: h.threadID, TurnID: h.turnID, AgentID: swarm.DefaultManagerID}
	sources, pending, err := h.engine.store.GraphModelEvidenceSources(ctx, caller, visible)
	if err != nil {
		h.engine.log.Warn("graph source refs unavailable", "turn", h.turnID, "err", err)
		return nil
	}
	if !pending {
		return sources
	}
	waitCtx, cancel := context.WithTimeout(ctx, graphSourceReceiptWait)
	defer cancel()
	for pending {
		select {
		case <-waitCtx.Done():
			return sources
		case event, ok := <-sub.C:
			if !ok {
				return sources
			}
			if event.Kind != "tool_result" || event.TurnID != h.turnID ||
				event.AgentID != swarm.DefaultManagerID || !visible(event.ToolCallID) {
				continue
			}
			ready, stillPending, err := h.engine.store.GraphModelEvidenceSources(waitCtx, caller, visible)
			if err != nil {
				return sources
			}
			sources, pending = ready, stillPending
		}
	}
	return sources
}
