package engine

import (
	"context"
	"errors"
	"slices"

	"github.com/LubyRuffy/eino-swarm/internal/memory"
	"github.com/cloudwego/eino/components/tool"
)

// The provider can return an earlier tool call after its offer was withdrawn.
// Guard the local memory implementation only. Tool and event middleware must
// remain outside the publication locks.
type scopedMemoryTool struct {
	tool.InvokableTool
	target *memoryWriteScope
}

const memoryScopeChangedResult = `{"success":false,"code":"scope_changed","error":"The conversation or memory settings changed. This request did not change any notes or skills."}`
const memoryScopeUnknownResult = `{"success":false,"code":"memory_scope_unavailable","error":"The current memory destination could not be verified. This request did not change any notes or skills."}`

func (t *scopedMemoryTool) InvokableRun(ctx context.Context, args string, opts ...tool.Option) (string, error) {
	var result string
	var invokeErr error
	err := t.target.publish(ctx, func() { result, invokeErr = t.InvokableTool.InvokableRun(ctx, args, opts...) })
	if errors.Is(err, errReviewScopeChanged) {
		return memoryScopeChangedResult, nil
	}
	if err != nil {
		return memoryScopeUnknownResult, nil
	}
	return result, invokeErr
}

// mounted is the project suffix of this manager's private tool list. Leave
// workspace, worker and inspection tools untouched.
func (r *memoryWriteScope) bindTaskWrites(ctx context.Context, mounted []tool.BaseTool) error {
	for i, base := range mounted {
		info, err := base.Info(ctx)
		if err != nil {
			return err
		}
		if info == nil {
			return errors.New("memory: missing project tool descriptor")
		}
		if !slices.Contains(memory.WriteNames(), info.Name) {
			continue
		}
		write, ok := base.(tool.InvokableTool)
		if !ok {
			return errors.New("memory: project writer must be invokable")
		}
		mounted[i] = &scopedMemoryTool{InvokableTool: write, target: r}
	}
	return nil
}
