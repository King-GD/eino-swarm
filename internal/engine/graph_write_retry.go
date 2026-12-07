package engine

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"sync"

	"github.com/LubyRuffy/eino-swarm/internal/store"
	einoexec "github.com/LubyRuffy/eino-tools/exec"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
)

const (
	maxRepeatedGraphRefusals = 2
	maxGraphRefusals         = 4
	graphWritePausedCode     = "graph_write_paused"
	graphWritePausedAdvice   = "Continue the requested work. Leave these graph changes unwritten unless new evidence becomes available."
)

// graphWriteRetry limits ordinary manager graph repairs between commits.
// The tool guard and the request's tool offer share state across model retries.
type graphWriteRetry struct {
	adk.BaseChatModelAgentMiddleware
	sources *graphDigestHandler

	mu          sync.Mutex
	lastRefusal [sha256.Size]byte
	repeated    int
	refused     int
	paused      bool
	seen        map[[sha256.Size]byte]bool
}

func (e *Engine) newGraphWriteRetry(turn *store.Turn) *graphWriteRetry {
	if !e.graphEnabled(turn) || turn.GraphReadOnly || turn.GraphReplay {
		return nil
	}
	return &graphWriteRetry{
		sources: e.graphDigestHandler(turn),
	}
}

func (g *graphWriteRetry) omitFromModel(name string) bool {
	if name != ToolUpdateGraph {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.paused
}

func (g *graphWriteRetry) WrapInvokableToolCall(_ context.Context, next adk.InvokableToolCallEndpoint, tCtx *adk.ToolContext) (adk.InvokableToolCallEndpoint, error) {
	if tCtx == nil || tCtx.Name != ToolUpdateGraph {
		return next, nil
	}
	return func(ctx context.Context, args string, opts ...tool.Option) (string, error) {
		// Graph writes in one parallel tool batch must share the same ceiling.
		g.mu.Lock()
		defer g.mu.Unlock()
		if err := context.Cause(ctx); err != nil {
			return "", err
		}
		if g.paused {
			return graphWritePausedResult("Graph writes are paused for this evidence."), nil
		}
		text, err := next(ctx, args, opts...)
		if err != nil {
			return text, err
		}
		return g.observeWriteResult(text), nil
	}, nil
}

func (g *graphWriteRetry) observeWriteResult(text string) string {
	var receipt struct {
		OK    *bool  `json:"ok"`
		Error string `json:"error"`
	}
	if json.Unmarshal([]byte(text), &receipt) != nil || receipt.OK == nil {
		return text
	}
	if *receipt.OK {
		if graphWriteCommitted(text) {
			g.clearRefusals()
		}
		return text
	}
	if receipt.Error == "" {
		return text
	}
	key := sha256.Sum256([]byte(receipt.Error))
	if key == g.lastRefusal {
		g.repeated++
	} else {
		g.lastRefusal = key
		g.repeated = 1
	}
	g.refused++
	g.paused = g.repeated >= maxRepeatedGraphRefusals || g.refused >= maxGraphRefusals
	if g.paused {
		return graphWritePausedResult(receipt.Error)
	}
	return text
}

func graphWritePausedResult(reason string) string {
	payload, _ := json.Marshal(struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
		Code  string `json:"code"`
		Next  string `json:"next"`
	}{Error: reason, Code: graphWritePausedCode, Next: graphWritePausedAdvice})
	return string(payload)
}

func (g *graphWriteRetry) clearRefusals() {
	g.refused = 0
	g.paused = false
	g.clearRepeatedRefusal()
}

func (g *graphWriteRetry) clearRepeatedRefusal() {
	g.lastRefusal = [sha256.Size]byte{}
	g.repeated = 0
}

func (g *graphWriteRetry) BeforeModelRewriteState(ctx context.Context, state *adk.ChatModelAgentState, _ *adk.ModelContext) (context.Context, *adk.ChatModelAgentState, error) {
	if state == nil || ctx.Err() != nil {
		return ctx, state, nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.seen == nil {
		g.seen = make(map[[sha256.Size]byte]bool)
		// This also seeds a recovered generation without treating evidence
		// already in its history as new work.
		for _, msg := range state.Messages {
			if key, ok := graphRetryEvidenceKey(msg); ok {
				g.seen[key] = true
			}
		}
		return ctx, state, nil
	}

	recent := make(map[string]bool)
	candidates := make(map[string][sha256.Size]byte)
	for i := len(state.Messages) - 1; i >= 0; i-- {
		msg := state.Messages[i]
		if msg == nil || msg.Role != schema.Tool {
			break
		}
		key, ok := graphRetryEvidenceKey(msg)
		if !ok || g.seen[key] {
			continue
		}
		if g.refused == 0 {
			g.seen[key] = true
			continue
		}
		candidates[msg.ToolCallID] = key
		recent[msg.ToolCallID] = true
	}
	if len(candidates) == 0 {
		return ctx, state, nil
	}

	// Reopening needs an actual durable call/result pair. Reuse the normal
	// evidence publication wait, since ADK can reach this request first.
	for _, source := range g.sources.modelEvidenceSources(ctx, recent, func(id string) bool {
		_, ok := candidates[id]
		return ok
	}, nil) {
		if key, ok := candidates[source.ToolCallID]; ok {
			g.seen[key] = true
			if g.paused {
				g.clearRefusals()
			} else {
				// New evidence permits a fresh repair but cannot erase
				// the overall ceiling before a pause or a commit.
				g.clearRepeatedRefusal()
			}
		}
	}
	return ctx, state, nil
}

func graphRetryEvidenceKey(msg *schema.Message) ([sha256.Size]byte, bool) {
	if msg == nil || msg.Role != schema.Tool || msg.ToolCallID == "" ||
		msg.Content == "" || workRecordToolResult(msg) {
		return [sha256.Size]byte{}, false
	}
	body := []byte(msg.Content)
	if msg.ToolName == einoexec.ToolName {
		// Replaying the same command can change its timing or session ID
		// without changing the evidence it returned.
		var fields map[string]json.RawMessage
		if json.Unmarshal(body, &fields) == nil && len(fields["exit_code"]) > 0 {
			delete(fields, "elapsed_ms")
			delete(fields, "background_wait_ms")
			delete(fields, "waited_for_background")
			delete(fields, "session_id")
			body, _ = json.Marshal(fields)
		}
	}
	return sha256.Sum256(body), true
}
