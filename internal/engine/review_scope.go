package engine

import (
	"context"
	"errors"
)

// Task tools and reviewers can outlive the project or switches
// that allowed them to run. Bind each to its original catalog.
type memoryScope struct {
	engine                      *Engine
	threadID, turnID, projectID string
	automatic                   bool
}

var errReviewScopeChanged = errors.New("The conversation or memory settings changed. This review can no longer save changes.")

func (e *Engine) turnMemoryScope(threadID, turnID string, pc *projectContext, automatic bool) *memoryScope {
	scope := &memoryScope{engine: e, threadID: threadID, turnID: turnID, automatic: automatic}
	if !pc.library {
		scope.projectID = pc.reviewKey()
	}
	return scope
}

func (r *memoryScope) checkTarget(ctx context.Context, readOnly bool) error {
	active, err := r.engine.store.TurnMemoryAccess(ctx, r.threadID, r.turnID, r.projectID)
	if err != nil {
		return err
	}
	if !active.Read || !readOnly && !active.Write {
		return errReviewScopeChanged
	}
	return nil
}

// A review requires the original destination at each model request.
func (r *memoryScope) check(ctx context.Context) error {
	if r == nil {
		return nil
	}
	settings := r.engine.cfg.MemorySnapshot()
	if !settings.Enabled || r.automatic && !settings.AutoReview {
		return errReviewScopeChanged
	}
	return r.checkTarget(ctx, false)
}

func (r *memoryScope) publish(ctx context.Context, save func()) error {
	return r.local(ctx, false, save)
}

// Use the same lock order as project distillation. Moves, deletion and
// history edits must not separate the ownership check from the local write.
// No provider call, tool response or event publication runs under these locks.
func (r *memoryScope) local(ctx context.Context, readOnly bool, save func()) error {
	if r == nil {
		// Manual distillation owns its target check and commit boundary.
		save()
		return nil
	}
	e := r.engine
	e.workspaceMu.Lock()
	defer e.workspaceMu.Unlock()
	e.recordMu.Lock()
	defer e.recordMu.Unlock()
	if err := r.checkTarget(ctx, readOnly); err != nil {
		return err
	}
	if !e.cfg.WithMemoryWrite(r.automatic, save) {
		return errReviewScopeChanged
	}
	return nil
}
