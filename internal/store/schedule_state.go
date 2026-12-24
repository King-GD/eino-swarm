package store

import "fmt"

// SchedulesWithState reads the inbox rows and their database-backed state in
// one query. Supplying IDs limits the result to those schedules.
func (s *Store) SchedulesWithState(ids ...string) ([]Schedule, error) {
	var views []struct {
		Schedule         `gorm:"embedded"`
		ResolvedThreadID string
		HasRunningRun    bool
	}
	result := standaloneResultThreadID(s.db).
		Where("COALESCE(result.project_id, '') = COALESCE(schedule.project_id, '')")
	query := s.db.Table("schedules AS schedule").Select(`
		schedule.*,
		COALESCE(CASE schedule.kind WHEN ? THEN bound.id WHEN ? THEN (?) END, '') AS resolved_thread_id,
		EXISTS(SELECT 1 FROM schedule_runs WHERE schedule_id = schedule.id AND status = ?) AS has_running_run
	`, ScheduleThread, ScheduleStandalone, result, ScheduleRunRunning).
		Joins("LEFT JOIN threads AS bound ON bound.id = schedule.thread_id").
		Order("schedule.next_run_at, schedule.id")
	if len(ids) > 0 {
		query = query.Where("schedule.id IN ?", ids)
	}
	if err := query.Find(&views).Error; err != nil {
		return nil, fmt.Errorf("store: read schedule destinations and running state: %w", err)
	}
	rows := make([]Schedule, len(views))
	for i, view := range views {
		rows[i] = view.Schedule
		rows[i].TargetThreadID = view.ResolvedThreadID
		rows[i].Running = view.HasRunningRun
	}
	return rows, nil
}
