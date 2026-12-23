package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

// ErrProjectDescriptionConflict means the turn no longer owns a write against
// the description it saw. It must not resubmit its stale replacement.
var ErrProjectDescriptionConflict = errors.New("project description changed or the turn can no longer edit this project")

// CreateProject inserts a new project, filling in the id and timestamps.
func (s *Store) CreateProject(p *Project) error {
	if p.ID == "" {
		p.ID = NewID("pj_")
	}
	now := time.Now().UTC()
	p.CreatedAt, p.UpdatedAt = now, now
	if err := s.db.Create(p).Error; err != nil {
		return fmt.Errorf("store: create project: %w", err)
	}
	return nil
}

// GetProject loads one project.
func (s *Store) GetProject(id string) (*Project, error) {
	return s.GetProjectContext(context.Background(), id)
}

// GetProjectContext loads one project with cancellable connection acquisition.
func (s *Store) GetProjectContext(ctx context.Context, id string) (*Project, error) {
	var p Project
	err := s.db.WithContext(ctx).First(&p, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: get project: %w", err)
	}
	return &p, nil
}

// ListProjects returns every project in sidebar order. Rank 0 is never
// dragged: those rows interleave by last update with ranked rows. A
// conversation in a project bumps UpdatedAt, so last used still wins
// among unranked rows.
func (s *Store) ListProjects() ([]Project, error) {
	var out []Project
	if err := s.db.Order("sort_rank asc, updated_at desc").Find(&out).Error; err != nil {
		return nil, fmt.Errorf("store: list projects: %w", err)
	}
	return interleaveByTime(out, func(p Project) int { return p.SortRank }, func(p Project) time.Time { return p.UpdatedAt }), nil
}

// ListMemoryEnabledProjectIDs selects catalogs for automatic note retention.
func (s *Store) ListMemoryEnabledProjectIDs(ctx context.Context) ([]string, error) {
	var ids []string
	err := s.db.WithContext(ctx).Model(&Project{}).Where("memory_enabled = ?", true).Order("id").Pluck("id", &ids).Error
	if err != nil {
		return nil, fmt.Errorf("store: list memory-enabled projects: %w", err)
	}
	return ids, nil
}

// UpdateProject applies a field patch to one project. Unknown ids report
// ErrNotFound rather than silently doing nothing.
func (s *Store) UpdateProject(id string, fields map[string]any) error {
	if len(fields) == 0 {
		return nil
	}
	fields["updated_at"] = time.Now().UTC()
	res := s.db.Model(&Project{}).Where("id = ?", id).Updates(fields)
	if res.Error != nil {
		return fmt.Errorf("store: update project: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// UpdateProjectDescriptionForTurn compares the manager's snapshot and verifies
// its live project membership in the same statement that saves the description.
func (s *Store) UpdateProjectDescriptionForTurn(ctx context.Context, projectID, turnID, previous, description string) error {
	res := s.db.WithContext(ctx).Model(&Project{}).
		Where("id = ? AND COALESCE(system_prompt, '') = ?", projectID, previous).
		Where(`EXISTS (
			SELECT 1 FROM turns JOIN threads ON threads.id = turns.thread_id
			WHERE turns.id = ? AND turns.status = ? AND turns.project_id = projects.id
				AND COALESCE(turns.goal_continue, false) = false AND COALESCE(turns.schedule_continue, false) = false
				AND COALESCE(turns.schedule_run_id, '') = '' AND turns.graph_replay = false AND turns.image_command = false
				AND threads.project_id = projects.id AND COALESCE(threads.plan_mode, false) = false
		)`, turnID, TurnRunning).
		Updates(map[string]any{"system_prompt": description, "updated_at": time.Now().UTC()})
	if res.Error != nil {
		return fmt.Errorf("store: update project description: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrProjectDescriptionConflict
	}
	return nil
}

// DeleteProject removes a project and every conversation in it. Wakes that
// targeted those conversations, and standalone jobs pinned to the project,
// are cancelled in the same transaction. The directories on disk are the
// caller's to remove, the same way DeleteThread leaves the workspace to
// the engine.
func (s *Store) DeleteProject(id string) error {
	if _, err := s.GetProject(id); err != nil {
		return err
	}
	var threadIDs []string
	err := s.db.Transaction(func(tx *gorm.DB) error {
		// Derive owned drafts from the same snapshot that deletes their owners.
		// A pre-transaction list can miss a newly created thread's private bytes.
		if err := tx.Model(&Thread{}).Where("project_id = ?", id).Pluck("id", &threadIDs).Error; err != nil {
			return err
		}
		checks, err := deleteLegacyRows(tx, id, threadIDs)
		if err != nil {
			return err
		}
		if err := deleteGraphOwners(tx, append([]string{id}, threadIDs...)); err != nil {
			return err
		}
		draftKeys := []string{"new:" + id}
		for _, tid := range threadIDs {
			draftKeys = append(draftKeys, "thread:"+tid)
		}
		if err := deleteComposerDraftScopes(tx, draftKeys); err != nil {
			return err
		}
		for _, tid := range threadIDs {
			if err := cancelWakesForThread(tx, tid); err != nil {
				return err
			}
		}
		if err := tombstonePeerRecords(tx, id, threadIDs); err != nil {
			return err
		}
		if err := cancelSchedulesForProject(tx, id); err != nil {
			return err
		}
		if len(threadIDs) > 0 {
			for _, m := range []any{&Message{}, &Turn{}, &Event{}, &LLMCall{}, &Attachment{}, &Followup{}, &ThreadWakeDecision{}, &PendingScheduleAnswer{}, &PeerDraft{}} {
				if err := tx.Where("thread_id IN ?", threadIDs).Delete(m).Error; err != nil {
					return err
				}
			}
			if err := tx.Where("project_id = ?", id).Delete(&Thread{}).Error; err != nil {
				return err
			}
		}
		if err := tx.Delete(&ProjectDistillationSource{}, "project_id = ?", id).Error; err != nil {
			return err
		}
		if err := tx.Delete(&ProjectDistillation{}, "project_id = ?", id).Error; err != nil {
			return err
		}
		if err := tx.Where("id = ?", id).Delete(&Project{}).Error; err != nil {
			return err
		}
		return verifyDeletion(tx, append(checks,
			deletionCheck{"projects", "id = ?", []any{id}},
			deletionCheck{"threads", "project_id = ?", []any{id}},
		))
	})
	if err != nil {
		return fmt.Errorf("store: delete project: %w", err)
	}
	s.mu.Lock()
	for _, tid := range threadIDs {
		delete(s.evtSeq, tid)
		delete(s.msgSeq, tid)
		delete(s.turnSeq, tid)
		delete(s.followupSeq, tid)
	}
	s.mu.Unlock()
	return nil
}

// ListThreadIDsByProject returns the conversations in one project. The engine
// needs the ids to stop their runtimes before the rows go away.
func (s *Store) ListThreadIDsByProject(projectID string) ([]string, error) {
	var out []string
	if err := s.db.Model(&Thread{}).Where("project_id = ?", projectID).
		Pluck("id", &out).Error; err != nil {
		return nil, fmt.Errorf("store: list project conversations: %w", err)
	}
	return out, nil
}

// SetThreadProject moves a conversation into a project, or out of every
// project when projectID is empty. Invalidate affected Collaboration views
// in the same transaction as the membership change.
func (s *Store) SetThreadProject(threadID, projectID string) error {
	projectID = strings.TrimSpace(projectID)
	return s.db.Transaction(func(tx *gorm.DB) error {
		var thread Thread
		if err := tx.Select("project_id").First(&thread, "id = ?", threadID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return fmt.Errorf("store: read project membership: %w", err)
		}
		result := tx.Model(&Thread{}).Where("id = ?", threadID).Updates(map[string]any{
			"project_id": projectID, "updated_at": time.Now().UTC(),
		})
		if result.Error != nil {
			return fmt.Errorf("store: update thread: %w", result.Error)
		}
		if result.RowsAffected == 0 {
			return ErrNotFound
		}
		if thread.ProjectID == projectID {
			return nil
		}
		// A wake follows its target when project membership changes.
		if err := tx.Model(&Schedule{}).
			Where("kind = ? AND thread_id = ?", ScheduleThread, threadID).
			UpdateColumn("project_id", projectID).Error; err != nil {
			return fmt.Errorf("store: update wake project: %w", err)
		}
		return nil
	})
}
