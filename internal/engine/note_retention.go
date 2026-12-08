package engine

import (
	"context"
	"errors"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// RunNoteRetention runs after startup recovery until the app cancels it.
func (e *Engine) RunNoteRetention(ctx context.Context) {
	ticker := time.NewTicker(config.NotePruneInterval)
	defer ticker.Stop()
	e.runNoteRetention(ctx, ticker.C)
}

func (e *Engine) wakeNoteRetention() {
	select {
	case e.noteRetentionChanged <- struct{}{}:
	default:
	}
}

func (e *Engine) runNoteRetention(ctx context.Context, ticks <-chan time.Time) {
	for ctx.Err() == nil {
		e.archiveInactiveProjectNotes(ctx, e.clock())
		select {
		case <-ctx.Done():
			return
		case <-e.noteRetentionChanged:
		case <-ticks:
		}
	}
}

func (e *Engine) archiveInactiveProjectNotes(ctx context.Context, now time.Time) {
	if ctx.Err() != nil || !e.cfg.MemorySnapshot().NoteRetention().Enabled {
		return
	}
	release, err := e.beginAdmission()
	if err != nil {
		return
	}
	projects, err := e.store.ListMemoryEnabledProjectIDs(ctx)
	release()
	if err != nil {
		if ctx.Err() == nil {
			e.log.Warn("could not list projects for automatic note retention", "err", err)
		}
		return
	}
	for _, id := range projects {
		if ctx.Err() != nil {
			return
		}
		e.archiveInactiveProjectNotesFor(ctx, id, now)
	}
}

func (e *Engine) archiveInactiveProjectNotesFor(ctx context.Context, id string, now time.Time) {
	// Yield to foreground settings and project operations. Keep both locks
	// only while checking this catalog and archiving its eligible notes.
	if !e.configUpdateMu.TryLock() {
		return
	}
	defer e.configUpdateMu.Unlock()
	policy := e.cfg.MemorySnapshot().NoteRetention()
	if !policy.Enabled || !e.workspaceMu.TryLock() {
		return
	}
	defer e.workspaceMu.Unlock()
	release, err := e.beginAdmission()
	if err != nil {
		return
	}
	defer release()
	project, err := e.store.GetProject(id)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) && ctx.Err() == nil {
			e.log.Warn("could not check project for automatic note retention", "project", id, "err", err)
		}
		return
	}
	if !project.MemoryEnabled || ctx.Err() != nil {
		return
	}
	count, err := e.ProjectMemory(id).ArchiveStaleNotes(now, policy.InactiveDays, policy.MaxUses)
	if err != nil {
		e.log.Warn("could not archive inactive project notes", "project", id, "err", err)
	} else if count > 0 {
		e.log.Info("archived inactive project notes", "project", id, "count", count)
	}
}
