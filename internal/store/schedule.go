package store

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

// Schedule kinds. Thread wakes land on an existing conversation; standalone
// jobs use an independent results conversation.
const (
	ScheduleThread     = "thread"
	ScheduleStandalone = "standalone"
)

// Schedule status values.
const (
	ScheduleActive    = "active"
	SchedulePaused    = "paused"
	ScheduleDone      = "done"
	ScheduleCancelled = "cancelled"
)

// Schedule run status values.
const (
	ScheduleRunSkippedBusy = "skipped_busy"
	ScheduleRunRunning     = "running"
	ScheduleRunFindings    = "findings"
	ScheduleRunQuiet       = "quiet"
	ScheduleRunError       = "error"
)

// Who created the schedule. Tools vs the human REST form.
const (
	ScheduleCreatedHuman   = "human"
	ScheduleCreatedManager = "manager"
)

// ErrScheduleCap means an insert, resume, or done→active rearm would
// exceed the active ceiling. Count and write share one transaction; a
// check-then-write pair is a race.
var ErrScheduleCap = errors.New("store: too many active schedules")

// ErrScheduleChanged means a guarded deletion observed a different destination
// or a thread wait that already left active/paused status.
var ErrScheduleChanged = errors.New("store: schedule changed before deletion")

// Schedule is a wall-clock wait: either a wake on an existing conversation
// or a standalone job with its own results conversation.
type Schedule struct {
	ID             string `gorm:"primaryKey;size:64" json:"id"`
	Kind           string `gorm:"size:32" json:"kind"`
	OriginThreadID string `gorm:"index;size:64" json:"origin_thread_id"`
	// ThreadID is the conversation a wake lands on. Empty for standalone
	// rows: those do not reuse the origin conversation.
	ThreadID        string `gorm:"index;size:64" json:"thread_id"`
	ProjectID       string `gorm:"index;size:64" json:"project_id"`
	ProviderID      string `gorm:"size:64" json:"provider_id"`
	Model           string `gorm:"size:200" json:"model"`
	ReasoningEffort string `gorm:"size:16" json:"reasoning_effort"`
	Title           string `gorm:"size:400" json:"title"`
	// TitleAuto is true while the engine still owns the inbox label: empty
	// or the truncated prompt. Editing the title, prompt or cadence through
	// PATCH, assigning a tool title or saving a generated name clears it.
	TitleAuto bool `json:"title_auto"`
	// TitleGenerated tracks provenance after a namer wins. Unknown legacy
	// titles are preserved as assigned when a goal advances to another stage.
	TitleGenerated bool       `gorm:"not null;default:false" json:"-"`
	Prompt         string     `json:"prompt"`
	DelayS         int        `json:"delay_s"`
	EveryS         int        `json:"every_s"`
	Cron           string     `gorm:"size:128" json:"cron"`
	Status         string     `gorm:"index:idx_sched_due;size:32" json:"status"`
	NextRunAt      time.Time  `gorm:"index:idx_sched_due" json:"next_run_at"`
	LastRunAt      *time.Time `json:"last_run_at,omitempty"`
	RunCount       int        `json:"run_count"`
	MaxRuns        int        `json:"max_runs"`
	UntilAt        *time.Time `json:"until_at,omitempty"`
	CreatedBy      string     `gorm:"size:32" json:"created_by"`
	// ArmedTurnID attributes a manager tool's continuation to its exact turn.
	// Legacy/public creates start empty. A scoped tool can subsequently arm
	// either creator's row; callers cannot supply this internal field.
	ArmedTurnID string `gorm:"index;size:64" json:"-"`
	// LastCheckID links recurring fires on the current task revision. An edit
	// or resume breaks this chain, even if an old result arrives later.
	LastCheckID string    `gorm:"size:64" json:"-"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`

	TargetThreadID string `gorm:"-" json:"target_thread_id,omitempty"`
	Running        bool   `gorm:"-" json:"running,omitempty"`
}

// ScheduleRun is one fire (or a skipped tick) of a schedule.
type ScheduleRun struct {
	ID         string `gorm:"primaryKey;size:64" json:"id"`
	ScheduleID string `gorm:"index;size:64" json:"schedule_id"`
	ThreadID   string `gorm:"index;size:64" json:"thread_id"`
	TurnID     string `gorm:"size:64" json:"turn_id"`
	// Kind is the schedule kind at claim time. Quiet archive reads this,
	// not the row after a later destination edit. Empty on fires claimed
	// before the column existed: retarget freezes the old kind first.
	Kind            string     `gorm:"size:32" json:"kind,omitempty"`
	PreviousCheckID string     `gorm:"size:64" json:"-"`
	PreambleStreak  int        `gorm:"not null;default:0" json:"preamble_streak,omitempty"`
	Status          string     `gorm:"size:32" json:"status"`
	Summary         string     `json:"summary"`
	Unread          bool       `json:"unread"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	EndedAt         *time.Time `json:"ended_at,omitempty"`
}

func prepareSchedule(row *Schedule) {
	if row.ID == "" {
		row.ID = NewID("sch_")
	}
	if row.Status == "" {
		row.Status = ScheduleActive
	}
	now := time.Now().UTC()
	row.CreatedAt, row.UpdatedAt = now, now
	row.NextRunAt = row.NextRunAt.UTC()
	if row.UntilAt != nil {
		u := row.UntilAt.UTC()
		row.UntilAt = &u
	}
	if row.LastRunAt != nil {
		u := row.LastRunAt.UTC()
		row.LastRunAt = &u
	}
}

func insertSchedule(db *gorm.DB, row *Schedule) error {
	prepareSchedule(row)
	if err := db.Create(row).Error; err != nil {
		return fmt.Errorf("store: create schedule: %w", err)
	}
	return nil
}

// CreateSchedule inserts a schedule, filling in the id and timestamps.
func (s *Store) CreateSchedule(row *Schedule) error {
	return insertSchedule(s.db, row)
}

// CreateScheduleUnderCap inserts an active row only if CountActive is
// still below cap. The count and the insert share one transaction.
func (s *Store) CreateScheduleUnderCap(row *Schedule, cap int) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		n, err := countActive(tx)
		if err != nil {
			return err
		}
		if n >= cap {
			return ErrScheduleCap
		}
		return insertSchedule(tx, row)
	})
}

func countActive(db *gorm.DB) (int, error) {
	var n int64
	// A recurring schedule on its final claim retains its slot while the
	// turn is unbound so a busy refusal can restore the same active row.
	if err := db.Model(&Schedule{}).Where(`status = ? OR (
		status = ? AND max_runs > 0 AND run_count >= max_runs AND EXISTS (
			SELECT 1 FROM schedule_runs
			WHERE schedule_id = schedules.id AND status = ? AND COALESCE(turn_id, '') = ''
		)
	)`, ScheduleActive, ScheduleDone, ScheduleRunRunning).Count(&n).Error; err != nil {
		return 0, fmt.Errorf("store: count active schedules: %w", err)
	}
	return int(n), nil
}

// GetSchedule loads one schedule.
func (s *Store) GetSchedule(id string) (*Schedule, error) {
	var row Schedule
	err := s.db.First(&row, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: get schedule: %w", err)
	}
	return &row, nil
}

// ListDue returns active schedules ready for a tick, including exhausted
// rows that need to retire even when their next fire time is still ahead.
// Paused rows stay out even if they are overdue.
func (s *Store) ListDue(now time.Time) ([]Schedule, error) {
	var out []Schedule
	err := s.db.Where(`status = ? AND
		(next_run_at <= ? OR (max_runs > 0 AND run_count >= max_runs) OR until_at <= ?)`,
		ScheduleActive, now.UTC(), now.UTC()).
		Order("next_run_at asc").Find(&out).Error
	if err != nil {
		return nil, fmt.Errorf("store: list due schedules: %w", err)
	}
	return out, nil
}

// CountActive returns the slots occupied by armed schedules and final
// recurring claims still awaiting turn admission.
func (s *Store) CountActive() (int, error) {
	return countActive(s.db)
}

// ListRuns returns every fire of one schedule, oldest first.
func (s *Store) ListRuns(scheduleID string) ([]ScheduleRun, error) {
	var out []ScheduleRun
	err := s.db.Where("schedule_id = ?", scheduleID).Order("created_at asc, id asc").Find(&out).Error
	if err != nil {
		return nil, fmt.Errorf("store: list schedule runs: %w", err)
	}
	return out, nil
}

// CountRunningRuns is how many fires this process has claimed and not yet
// finished. The ticker uses it as the concurrent-fire cap.
func (s *Store) CountRunningRuns() (int, error) {
	var n int64
	if err := s.db.Model(&ScheduleRun{}).Where("status = ?", ScheduleRunRunning).Count(&n).Error; err != nil {
		return 0, fmt.Errorf("store: count running schedule runs: %w", err)
	}
	return int(n), nil
}

// HasPendingThreadWake is true when this conversation still has a thread
// wake that should own the next turn: an armed row, or an admitted fire
// whose run is still running after the schedule stops being active.
func (s *Store) HasPendingThreadWake(threadID string) (bool, error) {
	if threadID == "" {
		return false, nil
	}
	var n int64
	err := s.db.Model(&Schedule{}).
		Where("kind = ? AND thread_id = ? AND status = ?", ScheduleThread, threadID, ScheduleActive).
		Limit(1).Count(&n).Error
	if err != nil {
		return false, fmt.Errorf("store: has pending thread wake: %w", err)
	}
	if n > 0 {
		return true, nil
	}
	err = s.db.Model(&ScheduleRun{}).
		Joins("JOIN schedules ON schedules.id = schedule_runs.schedule_id").
		Where(`schedule_runs.status = ? AND (
			(schedule_runs.kind = ? AND schedule_runs.thread_id = ?) OR
			((schedule_runs.kind = '' OR schedule_runs.kind IS NULL) AND schedules.kind = ?
				AND (schedules.thread_id = ? OR schedule_runs.thread_id = ?)))`,
			ScheduleRunRunning, ScheduleThread, threadID, ScheduleThread, threadID, threadID).
		Limit(1).Count(&n).Error
	if err != nil {
		return false, fmt.Errorf("store: has pending thread wake: %w", err)
	}
	return n > 0, nil
}

// ActiveThreadWake is the soonest armed thread wait on this conversation.
// Nil when nothing is parked. The phone banner and Run now / Cancel wait
// target this row; dumping every schedule onto pairlink would be the inbox.
func (s *Store) ActiveThreadWake(threadID string) (*Schedule, error) {
	if threadID == "" {
		return nil, nil
	}
	var row Schedule
	err := s.db.Where("kind = ? AND thread_id = ? AND status = ?", ScheduleThread, threadID, ScheduleActive).
		Order("next_run_at ASC").
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: active thread wake: %w", err)
	}
	return &row, nil
}

// PendingWakeThreadIDs is every conversation whose next turn is a parked
// wait: an armed thread wake, or a claimed thread fire still running.
// The sidebar listing uses this in one pass so it does not query per row.
func (s *Store) PendingWakeThreadIDs() ([]string, error) {
	var armed []string
	err := s.db.Model(&Schedule{}).
		Where("kind = ? AND status = ? AND thread_id <> ?", ScheduleThread, ScheduleActive, "").
		Distinct("thread_id").Pluck("thread_id", &armed).Error
	if err != nil {
		return nil, fmt.Errorf("store: pending wake thread ids: %w", err)
	}
	var claimed []string
	err = s.db.Model(&ScheduleRun{}).
		Joins("JOIN schedules ON schedules.id = schedule_runs.schedule_id").
		Where(`schedule_runs.status = ? AND (schedule_runs.kind = ? OR
			((schedule_runs.kind = '' OR schedule_runs.kind IS NULL) AND schedules.kind = ?))`,
			ScheduleRunRunning, ScheduleThread, ScheduleThread).
		Pluck("schedule_runs.thread_id", &claimed).Error
	if err != nil {
		return nil, fmt.Errorf("store: pending wake run thread ids: %w", err)
	}
	var fromSched []string
	err = s.db.Model(&ScheduleRun{}).
		Joins("JOIN schedules ON schedules.id = schedule_runs.schedule_id").
		Where(`schedule_runs.status = ? AND (schedule_runs.kind = '' OR schedule_runs.kind IS NULL)
			AND schedules.kind = ? AND schedules.thread_id <> ?`,
			ScheduleRunRunning, ScheduleThread, "").
		Pluck("schedules.thread_id", &fromSched).Error
	if err != nil {
		return nil, fmt.Errorf("store: pending wake schedule thread ids: %w", err)
	}
	seen := map[string]struct{}{}
	out := make([]string, 0, len(armed)+len(claimed)+len(fromSched))
	for _, id := range append(append(armed, claimed...), fromSched...) {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out, nil
}

// HasRunningRun is true when this wait already has a claimed fire. Two ticks
// must not start two turns for one row.
func (s *Store) HasRunningRun(scheduleID string) (bool, error) {
	var n int64
	err := s.db.Model(&ScheduleRun{}).
		Where("schedule_id = ? AND status = ?", scheduleID, ScheduleRunRunning).
		Limit(1).Count(&n).Error
	if err != nil {
		return false, fmt.Errorf("store: has running schedule run: %w", err)
	}
	return n > 0, nil
}

// SetRunTurn binds the turn the fire started. Claim happens before
// CreateTurn, so the id lands afterwards.
func (s *Store) SetRunTurn(id, turnID string) error {
	now := time.Now().UTC()
	res := s.db.Model(&ScheduleRun{}).Where("id = ?", id).Updates(map[string]any{
		"turn_id":    turnID,
		"updated_at": now,
	})
	if res.Error != nil {
		return fmt.Errorf("store: bind schedule run turn: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// CreateRun inserts a fire, filling in the id and timestamps.
func (s *Store) CreateRun(run *ScheduleRun) error {
	return insertScheduleRun(s.db, run)
}

func insertScheduleRun(db *gorm.DB, run *ScheduleRun) error {
	if run.ID == "" {
		run.ID = NewID("srun_")
	}
	if run.Status == "" {
		run.Status = ScheduleRunRunning
	}
	now := time.Now().UTC()
	run.CreatedAt, run.UpdatedAt = now, now
	result := db.Create(run)
	if result.Error != nil {
		return fmt.Errorf("store: create schedule run: %w", result.Error)
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("store: create schedule run wrote %d rows", result.RowsAffected)
	}
	return nil
}

// GetRun loads one schedule fire.
func (s *Store) GetRun(id string) (*ScheduleRun, error) {
	var run ScheduleRun
	err := s.db.First(&run, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: get schedule run: %w", err)
	}
	return &run, nil
}

// MarkRunRead clears unread on one fire. Map Updates so false is written;
// a struct patch would leave findings stuck unread. Missing ids are
// ErrNotFound. Already-read is a no-op, not a 404.
func (s *Store) MarkRunRead(id string) error {
	now := time.Now().UTC()
	res := s.db.Model(&ScheduleRun{}).Where("id = ?", id).Updates(map[string]any{
		"unread":     false,
		"updated_at": now,
	})
	if res.Error != nil {
		return fmt.Errorf("store: mark schedule run read: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		if _, err := s.GetRun(id); err != nil {
			return err
		}
	}
	return nil
}

// CountUnreadRuns is the inbox badge: findings and errors, not quiet.
func (s *Store) CountUnreadRuns() (int, error) {
	var n int64
	if err := s.db.Model(&ScheduleRun{}).Where("unread = ?", true).Count(&n).Error; err != nil {
		return 0, fmt.Errorf("store: count unread schedule runs: %w", err)
	}
	return int(n), nil
}

// FinishRun closes a fire with the status the inbox reads. Unread is passed
// as a map value so a quiet run can actually clear the flag — struct Updates
// would drop the false.
func (s *Store) FinishRun(id, status, summary string, unread bool) error {
	now := time.Now().UTC()
	res := s.db.Model(&ScheduleRun{}).Where("id = ?", id).Updates(map[string]any{
		"status":     status,
		"summary":    summary,
		"unread":     unread,
		"updated_at": now,
		"ended_at":   now,
	})
	if res.Error != nil {
		return fmt.Errorf("store: finish schedule run: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// CancelSchedulesForThread marks wakes that target this conversation
// cancelled. Standalone jobs that only originated here keep running: they
// use their own results conversations.
func (s *Store) CancelSchedulesForThread(threadID string) error {
	if err := cancelWakesForThread(s.db, threadID); err != nil {
		return fmt.Errorf("store: cancel schedules for thread: %w", err)
	}
	return nil
}

func cancelWakesForThread(db *gorm.DB, threadID string) error {
	if threadID == "" {
		return nil
	}
	now := time.Now().UTC()
	return db.Model(&Schedule{}).
		Where("thread_id = ? AND status IN ?", threadID, []string{ScheduleActive, SchedulePaused}).
		Updates(map[string]any{
			"status":     ScheduleCancelled,
			"updated_at": now,
		}).Error
}

// ListSchedules returns every row, due or not. The inbox filters; the
// ticker uses ListDue.
func (s *Store) ListSchedules() ([]Schedule, error) {
	var out []Schedule
	err := s.db.Order("next_run_at asc, id asc").Find(&out).Error
	if err != nil {
		return nil, fmt.Errorf("store: list schedules: %w", err)
	}
	return out, nil
}

// CancelSchedule marks one wait cancelled if it is still active or paused.
// Already-cancelled (or done) rows return (nil, nil) so the engine does
// not write a second cancelled event. Missing ids are ErrNotFound.
func (s *Store) CancelSchedule(id string) (*Schedule, error) {
	return s.cancelSchedule(id, "", "", false, false, "", false, ScheduleActive, SchedulePaused)
}

// CancelScheduleAtDestination refuses a cancellation when a concurrent edit
// moved the wait away from the destination admitted by its caller.
func (s *Store) CancelScheduleAtDestination(id, kind, threadID string) (*Schedule, error) {
	return s.cancelSchedule(id, kind, threadID, true, false, "", false, ScheduleActive, SchedulePaused)
}

// CancelIndependentScheduleAtDestination handles human deletion of an
// independent schedule, including completed history.
func (s *Store) CancelIndependentScheduleAtDestination(id, kind, threadID string) (*Schedule, error) {
	return s.cancelSchedule(id, kind, threadID, true, false, "", false, ScheduleActive, SchedulePaused, ScheduleDone)
}

// CancelIndependentScheduleGuarded cancels an independent schedule only while it
// still matches its destination, optional project scope, and optional live state.
func (s *Store) CancelIndependentScheduleGuarded(id, kind, threadID string, checkProject bool, projectID string, requireLive bool) (*Schedule, error) {
	if requireLive {
		return s.cancelSchedule(id, kind, threadID, true, checkProject, projectID, true, ScheduleActive, SchedulePaused)
	}
	return s.cancelSchedule(id, kind, threadID, true, checkProject, projectID, false, ScheduleActive, SchedulePaused, ScheduleDone)
}

func (s *Store) cancelSchedule(id, kind, threadID string, checkDestination, checkProject bool, projectID string, requireLive bool, statuses ...string) (*Schedule, error) {
	now := time.Now().UTC()
	query := s.db.Model(&Schedule{}).
		Where("id = ? AND status IN ?", id, statuses)
	if checkDestination {
		query = query.Where("kind = ? AND COALESCE(thread_id, '') = ?", kind, threadID)
	}
	if checkProject {
		query = query.Where("COALESCE(project_id, '') = ?", projectID)
	}
	res := query.Updates(map[string]any{
		"status":     ScheduleCancelled,
		"updated_at": now,
	})
	if res.Error != nil {
		return nil, fmt.Errorf("store: cancel schedule: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		row, err := s.GetSchedule(id)
		if err != nil {
			return nil, err
		}
		if checkDestination && (row.Kind != kind || row.ThreadID != threadID) {
			return nil, fmt.Errorf("%w: wait destination changed before cancellation", ErrScheduleChanged)
		}
		if checkProject && row.ProjectID != projectID {
			return nil, fmt.Errorf("%w: wait project changed before cancellation", ErrScheduleChanged)
		}
		if requireLive && row.Status != ScheduleCancelled {
			return nil, fmt.Errorf("%w: wait is no longer active or paused", ErrScheduleChanged)
		}
		return nil, nil
	}
	return s.GetSchedule(id)
}

// ResumeScheduleUnderCap flips a paused row to active only if CountActive
// is still below cap. Already-active is a no-op so a row does not count
// against itself. Count and update share one transaction.
func (s *Store) ResumeScheduleUnderCap(id string, cap int) (*Schedule, error) {
	var out *Schedule
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var row Schedule
		if err := tx.First(&row, "id = ?", id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return fmt.Errorf("store: get schedule: %w", err)
		}
		if row.Status == ScheduleActive {
			out = &row
			return nil
		}
		if row.Status != SchedulePaused {
			return fmt.Errorf("store: schedule is not paused")
		}
		n, err := countActive(tx)
		if err != nil {
			return err
		}
		if n >= cap {
			return ErrScheduleCap
		}
		now := time.Now().UTC()
		// Same transaction as the count, and this process has one SQLite
		// connection: the row we just saw paused cannot change under us.
		if err := tx.Model(&Schedule{}).Where("id = ?", id).Updates(map[string]any{
			"status":        ScheduleActive,
			"last_check_id": "",
			"updated_at":    now,
		}).Error; err != nil {
			return fmt.Errorf("store: update schedule: %w", err)
		}
		row.Status = ScheduleActive
		row.LastCheckID = ""
		row.UpdatedAt = now
		out = &row
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ActivateDoneUnderCap rearms a finished one-shot. Count and the status
// flip share one transaction so a parallel create cannot sneak past the cap.
// Cancelled and paused rows stay dead — next_in_s is not an undo.
func (s *Store) ActivateDoneUnderCap(id string, cap int, fields map[string]any) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		var row Schedule
		if err := tx.First(&row, "id = ?", id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return fmt.Errorf("store: get schedule: %w", err)
		}
		if row.Status != ScheduleDone {
			return fmt.Errorf("store: schedule is not done")
		}
		n, err := countActive(tx)
		if err != nil {
			return err
		}
		if n >= cap {
			return ErrScheduleCap
		}
		patch := map[string]any{}
		for k, v := range fields {
			patch[k] = v
		}
		patch["status"] = ScheduleActive
		patch["updated_at"] = time.Now().UTC()
		res := tx.Model(&Schedule{}).Where("id = ? AND status = ?", id, ScheduleDone).Updates(patch)
		if res.Error != nil {
			return fmt.Errorf("store: update schedule: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			return fmt.Errorf("store: schedule is not done")
		}
		return nil
	})
}

// ApplyAutoScheduleTitle sets the inbox label only while the wait is still
// machine-named. A human or tool title in between is a no-op (ok=false),
// not an error: the namer lost the race and must not clobber the list.
func (s *Store) ApplyAutoScheduleTitle(id, prompt, title string) (bool, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return false, nil
	}
	fields := map[string]any{
		"title":           title,
		"title_auto":      false,
		"title_generated": true,
		"updated_at":      time.Now().UTC(),
	}
	res := s.db.Model(&Schedule{}).Where("id = ? AND title_auto = ? AND prompt = ?", id, true, prompt).Updates(fields)
	if res.Error != nil {
		return false, fmt.Errorf("store: apply auto schedule title: %w", res.Error)
	}
	return res.RowsAffected > 0, nil
}

// UpdateSchedule applies a field patch. Unknown ids report ErrNotFound
// rather than silently doing nothing.
func (s *Store) UpdateSchedule(id string, fields map[string]any) error {
	_, err := s.PatchScheduleFields(id, fields, 0)
	return err
}

// PatchScheduleFields preserves legacy fire ownership before changing a
// destination. The optional active cap, history freeze and field update
// commit together. The returned old row is the actual displaced wake owner,
// even if another edit landed after the engine's validation read.
func (s *Store) PatchScheduleFields(id string, fields map[string]any, cap int) (*Schedule, error) {
	return s.PatchScheduleFieldsWithResume(id, fields, cap, nil)
}

// PatchScheduleFieldsWithResume allows the engine to compute a new due time
// from the row being resumed in this transaction. A zero time keeps its slot.
func (s *Store) PatchScheduleFieldsWithResume(id string, fields map[string]any, cap int, nextOnResume func(Schedule) (time.Time, error)) (*Schedule, error) {
	if len(fields) == 0 {
		return nil, nil
	}
	var before Schedule
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&before, "id = ?", id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return fmt.Errorf("store: get schedule: %w", err)
		}
		if cap > 0 && fields["status"] == ScheduleActive && before.Status != ScheduleActive {
			if before.Status != SchedulePaused {
				return fmt.Errorf("store: schedule is not paused")
			}
			n, err := countActive(tx)
			if err != nil {
				return err
			}
			if n >= cap {
				return ErrScheduleCap
			}
		}
		if cap > 0 && fields["status"] == SchedulePaused && before.Status != ScheduleActive && before.Status != SchedulePaused {
			return fmt.Errorf("store: schedule is not pauseable")
		}
		if _, explicit := fields["next_run_at"]; !explicit && nextOnResume != nil &&
			before.Status == SchedulePaused && fields["status"] == ScheduleActive {
			next, err := nextOnResume(before)
			if err != nil {
				return err
			}
			if !next.IsZero() {
				fields["next_run_at"] = next
			}
		}
		if _, moves := fields["kind"]; moves {
			if before.Status != ScheduleActive && before.Status != SchedulePaused {
				return fmt.Errorf("store: schedule destination can only change while the wait is active or paused")
			}
			if _, attributesProject := fields["project_id"]; attributesProject && fields["kind"] == ScheduleThread {
				threadID, _ := fields["thread_id"].(string)
				bound, err := getThread(tx.Select("project_id", "archived"), threadID)
				if errors.Is(err, ErrNotFound) || (err == nil && bound.Archived) {
					return fmt.Errorf("store: that conversation is not available")
				}
				if err != nil {
					return err
				}
				fields["project_id"] = bound.ProjectID
			}
			if err := tx.Model(&ScheduleRun{}).
				Where("schedule_id = ? AND (kind = '' OR kind IS NULL)", id).
				UpdateColumn("kind", before.Kind).Error; err != nil {
				return fmt.Errorf("store: freeze schedule run kind: %w", err)
			}
		}
		if _, assigned := fields["title"]; assigned {
			fields["title_generated"] = false
		}
		for _, key := range []string{"status", "kind", "thread_id", "project_id", "provider_id", "model", "reasoning_effort", "prompt", "delay_s", "every_s", "cron"} {
			if _, edited := fields[key]; edited {
				fields["last_check_id"] = ""
				break
			}
		}
		fields["updated_at"] = time.Now().UTC()
		res := tx.Model(&Schedule{}).Where("id = ?", id).Updates(fields)
		if res.Error != nil {
			return fmt.Errorf("store: update schedule: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			return ErrNotFound
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &before, nil
}

// UpdateActiveSchedule patches an armed row. Zero rows means it is no
// longer active (cancelled, done, paused) — the ticker must stop, not
// resurrect it by writing status=active.
func (s *Store) UpdateActiveSchedule(id string, fields map[string]any) (bool, error) {
	if len(fields) == 0 {
		return true, nil
	}
	fields["updated_at"] = time.Now().UTC()
	res := s.db.Model(&Schedule{}).Where("id = ? AND status = ?", id, ScheduleActive).Updates(fields)
	if res.Error != nil {
		return false, fmt.Errorf("store: update active schedule: %w", res.Error)
	}
	return res.RowsAffected > 0, nil
}

// BindRun writes the conversation and turn a claimed fire landed on.
func (s *Store) BindRun(id, threadID, turnID string) error {
	now := time.Now().UTC()
	fields := map[string]any{"updated_at": now}
	if threadID != "" {
		fields["thread_id"] = threadID
	}
	if turnID != "" {
		fields["turn_id"] = turnID
	}
	res := s.db.Model(&ScheduleRun{}).Where("id = ?", id).Updates(fields)
	if res.Error != nil {
		return fmt.Errorf("store: bind schedule run: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// cancelSchedulesForProject marks standalone jobs pinned to this project
// cancelled. Origin-only rows with an empty project_id stay: they are not
// bound to this workspace.
func cancelSchedulesForProject(db *gorm.DB, projectID string) error {
	if projectID == "" {
		return nil
	}
	now := time.Now().UTC()
	return db.Model(&Schedule{}).
		Where("project_id = ? AND status IN ?", projectID, []string{ScheduleActive, SchedulePaused}).
		Updates(map[string]any{
			"status":     ScheduleCancelled,
			"updated_at": now,
		}).Error
}
