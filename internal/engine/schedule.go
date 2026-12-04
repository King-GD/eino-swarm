package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// Schedule event kinds. Same stability rule as goal: Trace and the UI match
// on these strings, so renaming one is a protocol change.
const (
	KindSchedule          = "schedule"
	KindScheduleFired     = "schedule_fired"
	KindScheduleSkipped   = "schedule_skipped"
	KindScheduleReport    = "schedule_report"
	KindScheduleCancelled = "schedule_cancelled"
)

// ScheduleInput is the human or manager spec for one wait. Cadence is
// exactly one of DelayS, EveryS, or Cron — parseScheduleSpec enforces it.
type ScheduleInput struct {
	Kind            string
	ThreadID        string
	OriginThreadID  string
	ProjectID       string
	ProviderID      string
	Model           string
	ReasoningEffort string
	Title           string
	Prompt          string
	DelayS          int
	EveryS          int
	Cron            string
	MaxRuns         int
	UntilAt         *time.Time
	CreatedBy       string
}

// CreateSchedule arms a wait. It does not fire: the ticker (later) is what
// starts a turn. Thread wakes require an existing conversation.
func (e *Engine) CreateSchedule(in ScheduleInput) (*store.Schedule, error) {
	return e.createSchedule(in, nil)
}

func (e *Engine) createSchedule(in ScheduleInput, scope *store.GoalTurnScope) (*store.Schedule, error) {
	in.Kind = strings.TrimSpace(in.Kind)
	in.ThreadID = strings.TrimSpace(in.ThreadID)
	in.OriginThreadID = strings.TrimSpace(in.OriginThreadID)
	in.ProjectID = strings.TrimSpace(in.ProjectID)
	in.ProviderID = strings.TrimSpace(in.ProviderID)
	in.Model = strings.TrimSpace(in.Model)
	in.ReasoningEffort = strings.TrimSpace(in.ReasoningEffort)
	in.Title = strings.TrimSpace(in.Title)
	in.Prompt = strings.TrimSpace(in.Prompt)
	in.Cron = strings.TrimSpace(in.Cron)
	in.CreatedBy = strings.TrimSpace(in.CreatedBy)

	switch in.Kind {
	case store.ScheduleThread, store.ScheduleStandalone:
	default:
		return nil, fmt.Errorf("engine: unknown schedule kind")
	}
	if in.Prompt == "" {
		return nil, fmt.Errorf("engine: a schedule needs a prompt")
	}

	spec, err := parseScheduleSpec(in.DelayS, in.EveryS, in.Cron, e.scheduleMinInterval())
	if err != nil {
		return nil, err
	}

	if in.Kind == store.ScheduleThread {
		if in.ThreadID == "" {
			return nil, fmt.Errorf("engine: a thread wake needs a conversation")
		}
		if _, err := e.store.GetThread(in.ThreadID); err != nil {
			return nil, err
		}
		if in.OriginThreadID == "" {
			in.OriginThreadID = in.ThreadID
		}
	} else {
		// Standalone checks keep their own results. ThreadID is for wakes.
		in.ThreadID = ""
	}
	if in.OriginThreadID != "" {
		if _, err := e.store.GetThread(in.OriginThreadID); err != nil {
			return nil, err
		}
	}

	now := time.Now().UTC()
	next, err := firstRunAt(spec, now)
	if err != nil {
		return nil, err
	}

	title := in.Title
	titleAuto := false
	if title == "" {
		title = titleFrom(in.Prompt)
		titleAuto = true
	}

	row := &store.Schedule{
		Kind:            in.Kind,
		OriginThreadID:  in.OriginThreadID,
		ThreadID:        in.ThreadID,
		ProjectID:       in.ProjectID,
		ProviderID:      in.ProviderID,
		Model:           in.Model,
		ReasoningEffort: in.ReasoningEffort,
		Title:           title,
		TitleAuto:       titleAuto,
		Prompt:          in.Prompt,
		DelayS:          in.DelayS,
		EveryS:          in.EveryS,
		Cron:            in.Cron,
		Status:          store.ScheduleActive,
		NextRunAt:       next,
		MaxRuns:         in.MaxRuns,
		UntilAt:         in.UntilAt,
		CreatedBy:       in.CreatedBy,
	}
	if err := e.store.CreateScheduleForTurn(scope, row, e.maxActiveSchedules()); err != nil {
		if errors.Is(err, store.ErrScheduleCap) {
			return nil, fmt.Errorf("engine: too many active schedules")
		}
		return nil, err
	}
	e.recordScheduleArmed(row)
	e.kickScheduleTitle(row)
	return row, nil
}

// firstRunAt is the initial due time. nextAfter is for the fire AFTER a
// successful run; a one-shot delay is due now+delay here and zero later.
func firstRunAt(spec scheduleSpec, now time.Time) (time.Time, error) {
	switch {
	case spec.delay != 0:
		return now.Add(spec.delay), nil
	case spec.every != 0:
		return now.Add(spec.every), nil
	default:
		next := spec.nextAfter(now)
		if next.IsZero() {
			return time.Time{}, fmt.Errorf("engine: cron has no next run")
		}
		return next, nil
	}
}

func (e *Engine) recordScheduleArmed(row *store.Schedule) {
	if row == nil {
		return
	}
	threadID := row.OriginThreadID
	if threadID == "" {
		return
	}
	// One check that both replaces the wait and recadences it must not
	// leave two identical chips. The live card reads the row, so the
	// second write is already on the first chip. A cancel in between is
	// a different fact and still gets a new chip.
	e.armChipMu.Lock()
	defer e.armChipMu.Unlock()
	turnID := e.lastTurnID(threadID)
	if e.sameTurnAlreadyArmed(threadID, turnID, row.ID) {
		return
	}
	// Prompt and thread_id ride the chip payload so the inbox/banner can
	// paint before GET /api/schedules returns. Keys are additive.
	text, _ := json.Marshal(struct {
		ID             string    `json:"id"`
		Kind           string    `json:"kind"`
		Title          string    `json:"title"`
		Prompt         string    `json:"prompt"`
		ThreadID       string    `json:"thread_id"`
		OriginThreadID string    `json:"origin_thread_id"`
		Status         string    `json:"status"`
		NextRunAt      time.Time `json:"next_run_at"`
	}{
		ID: row.ID, Kind: row.Kind, Title: row.Title, Prompt: row.Prompt,
		ThreadID: row.ThreadID, OriginThreadID: row.OriginThreadID,
		Status: row.Status, NextRunAt: row.NextRunAt,
	})
	e.record(store.Event{
		ThreadID: threadID, TurnID: turnID,
		Kind: KindSchedule, AgentID: swarm.DefaultManagerID,
		Text: string(text),
	})
}

// sameTurnAlreadyArmed is true when this turn already showed this wait
// and has not cancelled it since. A read error records the chip: hiding
// the only notice is worse than a duplicate.
func (e *Engine) sameTurnAlreadyArmed(threadID, turnID, scheduleID string) bool {
	if e == nil || e.store == nil || threadID == "" || turnID == "" || scheduleID == "" {
		return false
	}
	evs, err := e.store.ListEventsByTurn(threadID, turnID)
	if err != nil {
		return false
	}
	for i := len(evs) - 1; i >= 0; i-- {
		ev := evs[i]
		switch ev.Kind {
		case KindScheduleCancelled:
			if strings.TrimSpace(ev.Text) == scheduleID {
				return false
			}
		case KindSchedule:
			if scheduleEventID(ev.Text) == scheduleID {
				return true
			}
		}
	}
	return false
}

func scheduleEventID(text string) string {
	var body struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(text), &body); err != nil {
		return ""
	}
	return strings.TrimSpace(body.ID)
}

// cancelSchedule is the manager's cancellation, which ends one wait without
// changing the human's permission for later waits.
func (e *Engine) cancelSchedule(id string) error {
	row, err := e.store.CancelSchedule(id)
	if err != nil {
		return err
	}
	if row == nil {
		return nil
	}
	e.recordScheduleCancelled(row)
	e.continueGoalAfterWakeStop(row)
	return nil
}

func (e *Engine) recordScheduleCancelled(row *store.Schedule) {
	threadID := row.OriginThreadID
	if threadID == "" {
		threadID = row.ThreadID
	}
	if threadID == "" {
		return
	}
	e.record(store.Event{
		ThreadID: threadID, TurnID: e.lastTurnID(threadID),
		Kind: KindScheduleCancelled, AgentID: swarm.DefaultManagerID,
		Text: row.ID,
	})
}

// ListSchedules returns every stored wait. Filtering belongs to the inbox.
func (e *Engine) ListSchedules() ([]store.Schedule, error) {
	return e.store.ListSchedules()
}

// ListSchedulesForThread returns waits aimed at a conversation and waits
// that minted it. The conversation rail reads this; the inbox still lists
// every row.
func (e *Engine) ListSchedulesForThread(threadID string) (store.ConversationSchedules, error) {
	return e.store.SchedulesForThread(threadID)
}

// PatchSchedule pauses or resumes one wait. Cancel is CancelSchedule.
func (e *Engine) PatchSchedule(id, status string) (*store.Schedule, error) {
	status = strings.TrimSpace(status)
	switch status {
	case store.SchedulePaused, store.ScheduleActive:
	default:
		return nil, fmt.Errorf("engine: schedule patch is pause or resume")
	}
	row, err := e.store.GetSchedule(id)
	if err != nil {
		return nil, err
	}
	if row.Status == status {
		return row, nil
	}
	if row.Status != store.ScheduleActive && row.Status != store.SchedulePaused {
		return nil, fmt.Errorf("engine: schedule is not pauseable")
	}
	if status == store.ScheduleActive {
		got, err := e.store.ResumeScheduleUnderCap(id, e.maxActiveSchedules())
		if errors.Is(err, store.ErrScheduleCap) {
			return nil, fmt.Errorf("engine: too many active schedules")
		}
		return got, err
	}
	if err := e.store.UpdateSchedule(id, map[string]any{"status": status}); err != nil {
		return nil, err
	}
	got, err := e.store.GetSchedule(id)
	if err == nil {
		// Pausing the last wake removes the next owner of parked workers.
		// Apply the same idle handoff as cancel_schedule.
		e.continueGoalAfterWakeStop(got)
	}
	return got, err
}

// GetSchedule loads one wait. Missing ids are ErrNotFound.
func (e *Engine) GetSchedule(id string) (*store.Schedule, error) {
	return e.store.GetSchedule(id)
}

// ListRuns returns every fire of one wait, oldest first.
func (e *Engine) ListRuns(scheduleID string) ([]store.ScheduleRun, error) {
	return e.store.ListRuns(scheduleID)
}

// MarkRunRead clears unread on one fire.
func (e *Engine) MarkRunRead(id string) error {
	return e.store.MarkRunRead(id)
}

// CountUnreadRuns is the inbox badge.
func (e *Engine) CountUnreadRuns() (int, error) {
	return e.store.CountUnreadRuns()
}

// ScheduleFields is an HTTP PATCH. Status is pause/resume; cadence is
// exactly one of DelayS, EveryS, or Cron when any of those is set.
// Kind set means a destination edit: thread_id and project_id travel
// with it. Omit Kind to leave where the next fire lands alone.
type ScheduleFields struct {
	Status    *string
	Title     *string
	Prompt    *string
	DelayS    *int
	EveryS    *int
	Cron      *string
	Kind      *string
	ThreadID  *string
	ProjectID *string
}

// PatchScheduleFields applies an inbox edit atomically, including the active
// cap when resuming. Rejected status edits must not partially move a wake.
func (e *Engine) PatchScheduleFields(id string, p ScheduleFields) (*store.Schedule, error) {
	row, err := e.store.GetSchedule(id)
	if err != nil {
		return nil, err
	}
	fields := map[string]any{}
	if p.Status != nil {
		status := strings.TrimSpace(*p.Status)
		if status != store.SchedulePaused && status != store.ScheduleActive {
			return nil, fmt.Errorf("engine: schedule patch is pause or resume")
		}
		if row.Status != store.ScheduleActive && row.Status != store.SchedulePaused {
			return nil, fmt.Errorf("engine: schedule is not pauseable")
		}
		fields["status"] = status
	}
	if p.Kind != nil {
		dest, err := e.destinationFields(row, p)
		if err != nil {
			return nil, err
		}
		for k, v := range dest {
			fields[k] = v
		}
	}
	if p.Title != nil {
		fields["title"] = strings.TrimSpace(*p.Title)
		fields["title_auto"] = false
	}
	if p.Prompt != nil {
		prompt := strings.TrimSpace(*p.Prompt)
		if prompt == "" {
			return nil, fmt.Errorf("engine: a schedule needs a prompt")
		}
		fields["prompt"] = prompt
	}
	if p.DelayS != nil || p.EveryS != nil || p.Cron != nil {
		delay, every, cron := 0, 0, ""
		if p.DelayS != nil {
			delay = *p.DelayS
		}
		if p.EveryS != nil {
			every = *p.EveryS
		}
		if p.Cron != nil {
			cron = strings.TrimSpace(*p.Cron)
		}
		spec, err := parseScheduleSpec(delay, every, cron, e.scheduleMinInterval())
		if err != nil {
			return nil, err
		}
		next, err := firstRunAt(spec, time.Now().UTC())
		if err != nil {
			return nil, err
		}
		fields["delay_s"] = delay
		fields["every_s"] = every
		fields["cron"] = cron
		fields["next_run_at"] = next
	}
	if len(fields) > 0 {
		previous, err := e.store.PatchScheduleFields(id, fields, e.maxActiveSchedules())
		if errors.Is(err, store.ErrScheduleCap) {
			return nil, fmt.Errorf("engine: too many active schedules")
		}
		if err != nil {
			return nil, err
		}
		row = previous
	}
	if row.Kind == store.ScheduleThread &&
		((p.Kind != nil && (fields["kind"] != store.ScheduleThread || fields["thread_id"] != row.ThreadID)) ||
			(fields["status"] == store.SchedulePaused && row.Status != store.SchedulePaused)) {
		e.continueGoalAfterWakeStop(row)
	}
	return e.store.GetSchedule(id)
}

// noteContextOverflow pauses a repeating schedule after a window rejection
// and returns the transcript line. A one-shot has no next tick to stop.
// Anything that is not the context-window sentence is returned unchanged.
func (e *Engine) noteContextOverflow(turn *store.Turn, errText string) string {
	if e == nil || turn == nil || errText != publicContextOverflow {
		return errText
	}
	if !e.pauseRepeatingSchedule(turn) {
		return errText
	}
	return publicContextOverflowPaused
}

// pauseRepeatingSchedule stops the wait that started this turn when it
// will fire again. A delay one-shot is left alone: that fire is the last.
func (e *Engine) pauseRepeatingSchedule(turn *store.Turn) bool {
	if turn == nil || !turn.ScheduleContinue {
		return false
	}
	runID := strings.TrimSpace(turn.ScheduleRunID)
	if runID == "" {
		return false
	}
	run, err := e.store.GetRun(runID)
	if err != nil {
		return false
	}
	row, err := e.store.GetSchedule(run.ScheduleID)
	if err != nil || row == nil || row.Status != store.ScheduleActive {
		return false
	}
	if row.EveryS <= 0 && strings.TrimSpace(row.Cron) == "" {
		return false
	}
	if _, err := e.PatchSchedule(row.ID, store.SchedulePaused); err != nil {
		e.log.Warn("could not pause a failed recurring schedule",
			"schedule", row.ID, "err", err)
		return false
	}
	return true
}

// finishScheduledRun closes a scheduled turn without a terminal Chat disposition.
func (e *Engine) finishScheduledRun(turn *store.Turn, status, final, errText string) bool {
	return e.settleScheduledRun(turn, status, final, errText, nil)
}

// settleScheduledRun closes the claimed fire after FinishTurn. It does not
// take fireMu: the ticker only claims, and this turn is already done racing
// StartTurn. A run that is no longer `running` is a no-op so a second call
// cannot flip findings back to quiet. A true result means standalone
// activity has already been handled and the caller must not touch recency.
func (e *Engine) settleScheduledRun(turn *store.Turn, status, final, errText string, scheduleQuiet *bool) bool {
	if turn == nil || !turn.ScheduleContinue {
		return false
	}
	runID := strings.TrimSpace(turn.ScheduleRunID)
	if runID == "" {
		return false
	}
	run, err := e.store.GetRun(runID)
	if err != nil || run.Status != store.ScheduleRunRunning {
		return false
	}
	if status != store.TurnDone {
		if err := e.store.FinishRun(runID, store.ScheduleRunError, strings.TrimSpace(errText), true); err != nil {
			e.log.Warn("could not close a failed schedule run", "run", runID, "err", err)
		}
		return false
	}
	standalone := e.isStandaloneRun(run)
	quiet, summary := e.scheduledRunOutcome(turn.ID, final)
	if quiet {
		hide := scheduleQuiet == nil || *scheduleQuiet
		if hide {
			if err := e.store.UpdateTurn(turn.ID, map[string]any{"quiet": true}); err != nil {
				e.log.Warn("could not stamp a quiet scheduled turn", "turn", turn.ID, "err", err)
			}
			if standalone {
				e.archiveQuietStandalone(turn, run)
			}
		}
		if err := e.store.FinishRun(runID, store.ScheduleRunQuiet, "", false); err != nil {
			e.log.Warn("could not close a quiet schedule run", "run", runID, "err", err)
		}
		return standalone
	}
	if standalone {
		if err := e.store.TouchThread(turn.ThreadID); err != nil {
			e.logPersistFailure("could not update scheduled findings activity", err, "thread", turn.ThreadID)
		}
	}
	if err := e.store.FinishRun(runID, store.ScheduleRunFindings, summary, true); err != nil {
		e.log.Warn("could not close a findings schedule run", "run", runID, "err", err)
	}
	return standalone
}

func (e *Engine) archiveQuietStandalone(turn *store.Turn, run *store.ScheduleRun) {
	hasFindings, err := e.store.HasStandaloneFindings(turn.ThreadID, run.ScheduleID)
	if err != nil {
		e.log.Warn("could not check existing standalone findings", "thread", turn.ThreadID, "err", err)
		return
	}
	if !hasFindings {
		if err := e.SetThreadArchived(turn.ThreadID, true); err != nil {
			e.logPersistFailure("could not archive a quiet standalone fire", err, "thread", turn.ThreadID)
		}
	}
}

// A fixed-size context rejection will recur on every fire until the model
// budget or conversation changes. Pause only that recurring schedule, leaving
// its failed run visible and resumable by the user.
func (e *Engine) pauseScheduledContextOverflow(turn *store.Turn, runErr error) bool {
	if turn == nil || !turn.ScheduleContinue || !isContextOverflow(runErr) {
		return false
	}
	sch := e.scheduleForTurn(turn)
	if sch == nil || sch.Status != store.ScheduleActive || (sch.EveryS <= 0 && sch.Cron == "") {
		return false
	}
	if _, err := e.PatchSchedule(sch.ID, store.SchedulePaused); err != nil {
		e.log.Warn("could not pause a recurring schedule after context overflow", "schedule", sch.ID, "err", err)
		return false
	}
	return true
}

func (e *Engine) scheduledRunOutcome(turnID, final string) (quiet bool, summary string) {
	events, err := e.store.ListTurnEvents(turnID)
	if err == nil {
		var payload struct {
			Findings string `json:"findings"`
			Quiet    bool   `json:"quiet"`
		}
		found := false
		for _, ev := range events {
			if ev.Kind != KindScheduleReport {
				continue
			}
			if json.Unmarshal([]byte(ev.Text), &payload) != nil {
				continue
			}
			found = true
		}
		if found {
			findings := strings.TrimSpace(payload.Findings)
			if payload.Quiet || findings == "" {
				return true, ""
			}
			return false, findings
		}
	}
	final = strings.TrimSpace(final)
	if final == "" {
		return true, ""
	}
	return false, final
}
