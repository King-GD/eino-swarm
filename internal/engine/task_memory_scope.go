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
	target *memoryScope
	name   string
}

const memoryScopeChangedResult = `{"success":false,"code":"scope_changed","error":"The conversation or memory settings changed. No memory content was returned or changed."}`
const memoryScopeUnknownResult = `{"success":false,"code":"memory_scope_unavailable","error":"Access to this catalog could not be verified. No memory content was returned or changed."}`

func (t *scopedMemoryTool) InvokableRun(ctx context.Context, args string, opts ...tool.Option) (string, error) {
	var result string
	var invokeErr error
	invoke := func() { result, invokeErr = t.InvokableTool.InvokableRun(ctx, args, opts...) }
	var err error
	if t.name == memory.ToolProjectTopic {
		if err = t.target.checkTopic(ctx); err == nil {
			invoke()
			err = t.target.checkTopic(ctx)
		}
	} else {
		// Opening a skill also persists a view. Keep both within one check.
		err = t.target.local(ctx, t.name == memory.ToolSkillView, invoke)
	}
	if errors.Is(err, errReviewScopeChanged) {
		return memoryScopeChangedResult, nil
	}
	if err != nil {
		return memoryScopeUnknownResult, nil
	}
	return result, invokeErr
}

// Only wrap the catalog tools on this turn's private copy. The project
// suffix may also contain a loader for independent external skills.
func (r *memoryScope) bindTaskTools(ctx context.Context, mounted []tool.BaseTool) error {
	for i, base := range mounted {
		if base == nil {
			return errors.New("memory: missing catalog tool")
		}
		info, err := base.Info(ctx)
		if err != nil {
			return err
		}
		if info == nil {
			return errors.New("memory: missing project tool descriptor")
		}
		if info.Name != memory.ToolSkillView && info.Name != memory.ToolProjectTopic && !slices.Contains(memory.WriteNames(), info.Name) {
			continue
		}
		call, ok := base.(tool.InvokableTool)
		if !ok {
			return errors.New("memory: catalog tool must be invokable")
		}
		mounted[i] = &scopedMemoryTool{InvokableTool: call, target: r, name: info.Name}
	}
	return nil
}

// A checked offer can only subtract from the tools originally mounted.
// Workers, planners and the shared catalog do not acquire writers here.
type taskMemoryOffer struct {
	skill, topic, write bool
}

func (r *memoryScope) offer(ctx context.Context) taskMemoryOffer {
	if r == nil {
		return taskMemoryOffer{skill: true, topic: true, write: true}
	}
	settings := r.engine.cfg.MemorySnapshot()
	if !settings.Enabled {
		return taskMemoryOffer{}
	}
	a, err := r.engine.store.TurnMemoryAccess(ctx, r.threadID, r.turnID, r.projectID)
	if err != nil {
		return taskMemoryOffer{}
	}
	return taskMemoryOffer{skill: a.Read, topic: a.Read && settings.RelevantContext, write: a.Write}
}

func (a taskMemoryOffer) allows(name string) bool {
	switch name {
	case memory.ToolSkillView:
		return a.skill
	case memory.ToolProjectTopic:
		return a.topic
	default:
		return a.write || !slices.Contains(memory.WriteNames(), name)
	}
}

// A topic lookup never increments usage. It can resolve source references
// through the database. Avoid holding publication locks over that work and
// discard its result if access was withdrawn before returning.
func (r *memoryScope) checkTopic(ctx context.Context) error {
	settings := r.engine.cfg.MemorySnapshot()
	if !settings.Enabled || !settings.RelevantContext {
		return errReviewScopeChanged
	}
	return r.checkTarget(ctx, true)
}
