package engine

import (
	"context"
	"errors"
)

// A project gate serializes reviewers. It doesn't keep the conversation,
// its original destination or the switches alive while a model is running.
type reviewScope struct {
	engine                      *Engine
	threadID, turnID, projectID string
	automatic                   bool
}

var errReviewScopeChanged = errors.New("The conversation or memory settings changed. This review can no longer save changes.")

func (e *Engine) turnReviewScope(threadID, turnID string, pc *projectContext, automatic bool) *reviewScope {
	scope := &reviewScope{engine: e, threadID: threadID, turnID: turnID, automatic: automatic}
	if !pc.library {
		scope.projectID = pc.reviewKey()
	}
	return scope
}

func (r *reviewScope) checkTarget(ctx context.Context) error {
	active, err := r.engine.store.ReviewTargetActive(ctx, r.threadID, r.turnID, r.projectID)
	if err != nil {
		return err
	}
	if !active {
		return errReviewScopeChanged
	}
	return nil
}

// Recheck after the queue and before sending any repair request. Other
// users of the same model adapter have their own admission checks.
func (r *reviewScope) check(ctx context.Context) error {
	if r == nil {
		return nil
	}
	settings := r.engine.cfg.MemorySnapshot()
	if !settings.Enabled || r.automatic && !settings.AutoReview {
		return errReviewScopeChanged
	}
	return r.checkTarget(ctx)
}

// Use the same lock order as project distillation. Moves, deletion and
// history edits must not separate the ownership check from the local write.
// No provider call, tool response or event publication runs under these locks.
func (r *reviewScope) publish(ctx context.Context, save func()) error {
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
	if err := r.checkTarget(ctx); err != nil {
		return err
	}
	if !e.cfg.WithMemoryReviewWrite(r.automatic, save) {
		return errReviewScopeChanged
	}
	return nil
}
