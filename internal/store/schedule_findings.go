package store

import (
	"fmt"
	"slices"

	"gorm.io/gorm"
)

// Standalone findings and provenance both rely on the kind recorded at claim.
// Retargeting freezes the kind on older runs before changing the schedule.
const standaloneRunKind = `(runs.kind = 'standalone' OR
	(COALESCE(runs.kind, '') = '' AND schedule.kind = 'standalone'))`

// standaloneResultThreadID selects the reusable conversation for the outer
// schedule row. Historical duplicates keep their turns and individual run links.
func standaloneResultThreadID(db *gorm.DB) *gorm.DB {
	return db.Table("schedule_runs AS runs").
		Select("result.id").
		Joins("JOIN threads AS result ON result.id = runs.thread_id").
		Where("runs.schedule_id = schedule.id AND result.archived = ?", false).
		Where("runs.status IN ?", []string{ScheduleRunFindings, ScheduleRunError, ScheduleRunRunning}).
		Where(standaloneRunKind).
		Order("runs.created_at, runs.id").Limit(1)
}

// StandaloneFindingsThread finds the first unarchived result, including failed
// and in-progress runs, in the requested project.
func (s *Store) StandaloneFindingsThread(scheduleID, projectID string) (*Thread, error) {
	var thread Thread
	result := standaloneResultThreadID(s.db).Where("COALESCE(result.project_id, '') = ?", projectID)
	res := s.db.Table("schedules AS schedule").
		Select("threads.*").Joins("JOIN threads ON threads.id = (?)", result).
		Where("schedule.id = ?", scheduleID).Find(&thread)
	if res.Error != nil {
		return nil, fmt.Errorf("store: find standalone result conversation: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return nil, nil
	}
	return &thread, nil
}

// HasStandaloneFindings reports whether the conversation contains findings
// from a standalone fire of this schedule.
func (s *Store) HasStandaloneFindings(threadID, scheduleID string) (bool, error) {
	return s.hasStandaloneRun(threadID, scheduleID, ScheduleRunFindings)
}

// HasStandaloneCompletedResult protects findings and errors from being
// archived by a later quiet check, including after a destination edit.
func (s *Store) HasStandaloneCompletedResult(threadID, scheduleID string) (bool, error) {
	return s.hasStandaloneRun(threadID, scheduleID, ScheduleRunFindings, ScheduleRunError)
}

func (s *Store) hasStandaloneRun(threadID, scheduleID string, statuses ...string) (bool, error) {
	var run ScheduleRun
	res := s.db.Table("schedule_runs AS runs").Select("runs.id").
		Joins("JOIN schedules AS schedule ON schedule.id = runs.schedule_id").
		Where("runs.thread_id = ? AND runs.schedule_id = ? AND runs.status IN ?", threadID, scheduleID, statuses).
		Where(standaloneRunKind).Limit(1).Find(&run)
	if res.Error != nil {
		return false, fmt.Errorf("store: check standalone result: %w", res.Error)
	}
	return res.RowsAffected > 0, nil
}

// ScheduleSource describes the standalone job responsible for a conversation.
// The origin is optional for schedules created directly in the inbox.
type ScheduleSource struct {
	ScheduleID      string `json:"schedule_id"`
	OriginThreadID  string `json:"origin_thread_id,omitempty"`
	OriginTitle     string `json:"origin_title,omitempty"`
	OriginAvailable bool   `json:"origin_available,omitempty"`
}

// GetThreadWithScheduleSource adds provenance for clients rendering an
// individual conversation row, including the paired phone's live roster.
func (s *Store) GetThreadWithScheduleSource(id string) (*Thread, error) {
	thread, err := s.GetThread(id)
	if err != nil {
		return nil, err
	}
	rows := []Thread{*thread}
	if err := s.loadScheduleSources(rows); err != nil {
		return nil, err
	}
	return &rows[0], nil
}

// ListThreadsWithScheduleSources is the conversation directory view for
// clients. Engine recovery and backups continue to read thread rows directly.
func (s *Store) ListThreadsWithScheduleSources(includeArchived bool, projectID string) ([]Thread, error) {
	threads, err := s.ListThreads(includeArchived, projectID)
	if err != nil {
		return nil, err
	}
	if err := s.loadScheduleSources(threads); err != nil {
		return nil, err
	}
	return threads, nil
}

func (s *Store) loadScheduleSources(threads []Thread) error {
	// Batch within SQLite's parameter limit. The existing run thread_id
	// index supplies the first matching row in insertion order.
	for batch := range slices.Chunk(threads, 500) {
		ids := make([]string, 0, len(batch))
		for _, th := range batch {
			ids = append(ids, th.ID)
		}
		var rows []struct {
			ResultID string
			ScheduleSource
		}
		err := s.db.Raw(`
			SELECT result.id AS result_id, source.id AS schedule_id, source.origin_thread_id,
			       origin.title AS origin_title, origin.id IS NOT NULL AS origin_available
			FROM threads AS result
			JOIN schedule_runs AS chosen ON chosen.id = (
				SELECT runs.id FROM schedule_runs AS runs
				JOIN schedules AS schedule ON schedule.id = runs.schedule_id
				WHERE runs.thread_id = result.id AND `+standaloneRunKind+`
				ORDER BY runs.rowid LIMIT 1
			)
			JOIN schedules AS source ON source.id = chosen.schedule_id
			LEFT JOIN threads AS origin ON origin.id = source.origin_thread_id
			WHERE result.id IN ?`, ids).Scan(&rows).Error
		if err != nil {
			return fmt.Errorf("store: load conversation schedule sources: %w", err)
		}
		sources := make(map[string]*ScheduleSource, len(rows))
		for i := range rows {
			sources[rows[i].ResultID] = &rows[i].ScheduleSource
		}
		for i := range batch {
			batch[i].ScheduleSource = sources[batch[i].ID]
		}
	}
	return nil
}
