package engine

import (
	"context"
	"fmt"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// ReadThreadGraph is the panel's view of a conversation's graph. Credentials
// are named and withheld here: the desktop masks them, the phone never gets
// them, and only the model's by-id read sees a value.
func (e *Engine) ReadThreadGraph(ctx context.Context, threadID string, q store.GraphQuery) (store.GraphView, error) {
	owner, err := e.store.ThreadGraphOwner(ctx, threadID)
	if err != nil {
		return store.GraphView{}, err
	}
	return e.readGraphOwner(ctx, owner, q)
}

// ReadProjectGraph is the same for a project's shared graph.
func (e *Engine) ReadProjectGraph(ctx context.Context, projectID string, q store.GraphQuery) (store.GraphView, error) {
	if _, err := e.store.GetProject(projectID); err != nil {
		return store.GraphView{}, err
	}
	return e.readGraphOwner(ctx, projectID, q)
}

func (e *Engine) ProjectGraphTag(ctx context.Context, projectID string) (string, error) {
	if _, err := e.store.GetProject(projectID); err != nil {
		return "", err
	}
	if e.graphPreviewToken(projectID) != 0 {
		return "", nil
	}
	generation, err := e.DataGeneration()
	if err != nil {
		return "", err
	}
	stamp, err := e.store.GraphReadStamp(ctx, projectID, true)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(`W/"graph-v1-%d-%s"`, generation, stamp), nil
}

// MergeTaskGraph promotes an explicitly requested snapshot to the task's project.
func (e *Engine) MergeTaskGraph(ctx context.Context, threadID, projectID string) (store.GraphMergeResult, error) {
	e.configUpdateMu.Lock()
	defer e.configUpdateMu.Unlock()
	if !e.cfg.SwarmSnapshot().Graph {
		return store.GraphMergeResult{}, ErrGraphDisabled
	}
	return e.store.MergeTaskGraph(ctx, threadID, projectID)
}

func (e *Engine) readGraphOwner(ctx context.Context, owner string, q store.GraphQuery) (store.GraphView, error) {
	q.IncludeSupersededTodos = q.All
	view, err := e.store.ReadGraph(ctx, owner, q)
	if err != nil {
		return store.GraphView{}, err
	}
	e.overlayGraphPreview(owner, &view, q)
	catalog := graph.MustDefault()
	for i := range view.Subjects {
		subject := &view.Subjects[i]
		attrs, credentials := catalog.PublicAttrs(subject.Kind, subject.Attrs)
		subject.Attrs = attrs
		if len(credentials) > 0 {
			subject.Credentials = credentials
		}
	}
	return view, nil
}

// ThreadGraphRevision is the cheap "did anything change" probe the stream and
// the phone poll with.
func (e *Engine) ThreadGraphRevision(ctx context.Context, threadID string) (int64, error) {
	owner, err := e.store.ThreadGraphOwner(ctx, threadID)
	if err != nil {
		return 0, err
	}
	return e.store.GraphRevisionOf(ctx, owner)
}

// ThreadGraphWatch reports the current owner, that owner's revision and the
// preview token. Two owners can have the same revision.
func (e *Engine) ThreadGraphWatch(ctx context.Context, threadID string) (string, int64, uint64, error) {
	owner, err := e.store.ThreadGraphOwner(ctx, threadID)
	if err != nil {
		return "", 0, 0, err
	}
	rev, err := e.store.GraphRevisionOf(ctx, owner)
	if err != nil {
		return "", 0, 0, err
	}
	return owner, rev, e.graphPreviewToken(owner), nil
}
