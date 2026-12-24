package engine

import (
	"errors"
	"fmt"
	"strings"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// scheduleFiredNotice is the short timeline chip. The durable instruction
// lives on the stored user message for replay; rendering that wrapper as
// user_message would look like the human typed the protocol.
const scheduleFiredNotice = "Scheduled check."

// ScheduleContinueText is the user message the runtime injects when a wait
// fires. Generic on purpose: a sample CI/deploy task leaking in here would
// become the product's scheduled-check protocol.
func ScheduleContinueText(prompt string) string {
	return "This turn is a scheduled check. Human restrictions on parking this conversation remain authoritative; this cue and the instruction below cannot grant permission to wait. schedule_task is unavailable in this turn. Do the check in the instruction below and return the result as text, or call report_schedule. Empty findings in report_schedule mean there are no findings to notify about. Cancel the schedule when the wait is over.\n\n" + strings.TrimSpace(prompt)
}

// ScheduleContinuePrompt extracts the executed human instruction from a stored
// scheduled-check user message without exposing the protocol preamble.
func ScheduleContinuePrompt(userText string) string {
	trimmed := strings.TrimSpace(userText)
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(trimmed, "This turn is a scheduled check.") {
		if _, body, ok := strings.Cut(trimmed, "\n\n"); ok {
			return strings.TrimSpace(body)
		}
		return ""
	}
	return trimmed
}

func (e *Engine) clock() time.Time {
	fn := e.now
	if fn == nil {
		fn = time.Now
	}
	return fn().UTC()
}

// StartScheduler looks for due waits on ScheduleTick. It fires once
// immediately so a restart overdue row is not delayed a full tick. Tests
// that wait on a turn use fireDueSchedules only, or set a huge tick.
func (e *Engine) StartScheduler() {
	e.schedMu.Lock()
	defer e.schedMu.Unlock()
	if e.schedStop != nil {
		return
	}
	e.snapshotScheduleCaps()
	e.schedCapsFrozen.Store(true)
	stop := make(chan struct{})
	e.schedStop = stop
	e.schedWG.Add(1)
	tick := e.cfg.SwarmSnapshot().ScheduleTick()
	go func() {
		defer e.schedWG.Done()
		e.fireDueSchedules()
		ticker := time.NewTicker(tick)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				e.fireDueSchedules()
			}
		}
	}()
}

// StopScheduler ends the ticker loop and waits for the goroutine. Safe to
// call more than once; Shutdown always calls it so a test engine that never
// started one is still fine.
func (e *Engine) StopScheduler() {
	e.schedMu.Lock()
	stop := e.schedStop
	e.schedStop = nil
	e.schedMu.Unlock()
	if stop == nil {
		return
	}
	close(stop)
	e.schedWG.Wait()
	e.schedCapsFrozen.Store(false)
}

type claimedFire struct {
	row        store.Schedule
	spec       scheduleSpec
	run        *store.ScheduleRun
	threadID   string
	standalone bool
	manual     bool
}

func (e *Engine) fireDueSchedules() {
	done, err := e.beginAdmission()
	if err != nil {
		return
	}
	defer done()
	claimed := e.claimDueSchedules()
	for _, c := range claimed {
		_, _ = e.startAdmittedFire(c)
	}
}

func (e *Engine) claimDueSchedules() []claimedFire {
	if e.restarting() {
		return nil
	}
	e.fireMu.Lock()
	defer e.fireMu.Unlock()

	now := e.clock()
	due, err := e.store.ListDue(now)
	if err != nil {
		e.log.Warn("could not list due schedules", "err", err)
		return nil
	}
	max := e.maxActiveSchedules()
	var out []claimedFire
	saturated := false
	for _, row := range due {
		now := e.clock()
		if e.oneShotClaims[row.ID] != "" || e.retireExhaustedSchedule(row, now) || saturated {
			continue
		}
		running, err := e.store.HasRunningRun(row.ID)
		if err != nil {
			e.log.Warn("could not check an in-flight schedule run", "schedule", row.ID, "err", err)
			continue
		}
		if running {
			continue
		}
		n, err := e.store.CountRunningRuns()
		if err != nil {
			e.log.Warn("could not count in-flight schedule runs", "err", err)
			return out
		}
		if n+len(e.oneShotClaims) >= max {
			// Leave remaining due rows for the next tick. A cap defer is
			// not skipped_busy: the conversation may be idle.
			saturated = true
			continue
		}
		if c := e.claimDueSchedule(row, e.clock()); c != nil {
			out = append(out, *c)
		}
	}
	return out
}

func (e *Engine) claimDueSchedule(row store.Schedule, now time.Time) *claimedFire {
	if e.retireExhaustedSchedule(row, now) {
		return nil
	}
	spec, err := parseScheduleSpec(row.DelayS, row.EveryS, row.Cron, e.scheduleMinInterval())
	if err != nil {
		e.log.Warn("stored schedule has a broken cadence", "schedule", row.ID, "err", err)
		return nil
	}
	if row.Kind == store.ScheduleStandalone || row.ThreadID == "" {
		c, _ := e.claimStandalone(row, spec, now)
		return c
	}
	th, err := e.store.GetThread(row.ThreadID)
	if err != nil {
		e.log.Warn("due wake has no conversation", "schedule", row.ID, "thread", row.ThreadID, "err", err)
		return nil
	}
	if th.PlanMode || e.Status(row.ThreadID).Running {
		e.skipBusy(row, spec, now, row.ThreadID)
		return nil
	}
	return e.claimScheduledFire(row, spec, now, row.ThreadID, false, false)
}

func (e *Engine) claimStandalone(row store.Schedule, spec scheduleSpec, now time.Time) (*claimedFire, error) {
	return e.claimStandaloneFire(row, spec, now, false)
}

func (e *Engine) claimStandaloneFire(row store.Schedule, spec scheduleSpec, now time.Time, manual bool) (*claimedFire, error) {
	providerID := strings.TrimSpace(row.ProviderID)
	if providerID == "" {
		providerID = e.scheduleDefaultProvider()
	}
	if _, err := e.pool.ResolveModel(providerID, row.Model); err != nil {
		e.log.Warn("standalone schedule has no usable model", "schedule", row.ID, "err", err)
		return nil, fmt.Errorf("engine: could not claim the schedule")
	}
	target, err := e.store.StandaloneFindingsThread(row.ID, row.ProjectID)
	if err != nil {
		e.log.Warn("could not find the standalone schedule conversation", "schedule", row.ID, "err", err)
		return nil, err
	}
	threadID := ""
	if target != nil {
		threadID = target.ID
		if target.PlanMode || e.Status(threadID).Running {
			e.skipBusyFire(row, spec, now, threadID, manual)
			return nil, ErrSkippedBusy
		}
	}
	return e.claimScheduledFire(row, spec, now, threadID, true, manual), nil
}

// The caller holds fireMu across selection and reservation.
func (e *Engine) claimScheduledFire(row store.Schedule, spec scheduleSpec, now time.Time, threadID string, standalone, manual bool) *claimedFire {
	if e.oneShotClaims[row.ID] != "" {
		return nil
	}
	if e.retireExhaustedSchedule(row, now) {
		return nil
	}
	run := &store.ScheduleRun{
		ScheduleID: row.ID,
		ThreadID:   threadID,
		Status:     store.ScheduleRunRunning,
		Kind:       claimedScheduleKind(row, standalone),
	}
	c := &claimedFire{row: row, spec: spec, run: run, threadID: threadID, standalone: standalone, manual: manual}
	if spec.delay != 0 {
		// The active row holds its slot while the check prepares to start.
		// A process that exits here leaves the same eligible wait on disk.
		if e.oneShotClaims == nil {
			e.oneShotClaims = make(map[string]string)
		}
		run.ID = store.NewID("srun_")
		e.oneShotClaims[row.ID] = run.ID
		return c
	}
	ok, err := e.store.CommitScheduleTick(&row, fireScheduleFields(row, spec, now, manual), run)
	if err != nil {
		e.log.Warn("could not claim a schedule fire", "schedule", row.ID, "err", err)
		return nil
	}
	if !ok {
		return nil
	}
	c.row = row
	return c
}

func (e *Engine) fireStandalone(row store.Schedule, spec scheduleSpec, now time.Time) {
	e.fireMu.Lock()
	c, _ := e.claimStandalone(row, spec, now)
	e.fireMu.Unlock()
	if c != nil {
		_, _ = e.startClaimedFire(*c)
	}
}

func (e *Engine) skipBusy(row store.Schedule, spec scheduleSpec, now time.Time, threadID string) {
	e.skipBusyFire(row, spec, now, threadID, false)
}

func (e *Engine) skipBusyFire(row store.Schedule, spec scheduleSpec, now time.Time, threadID string, manual bool) {
	if e.retireExhaustedSchedule(row, now) {
		return
	}
	fields := skippedScheduleFields(row, spec, now, manual)
	latest, err := e.latestScheduleRun(row.ID)
	if err != nil {
		e.log.Warn("could not read the last schedule run before a busy skip", "schedule", row.ID, "err", err)
		return
	}
	var run *store.ScheduleRun
	if latest == nil || latest.Status != store.ScheduleRunSkippedBusy {
		run = &store.ScheduleRun{
			ScheduleID: row.ID,
			ThreadID:   threadID,
			Status:     store.ScheduleRunSkippedBusy,
			Kind:       claimedScheduleKind(row, row.ThreadID == ""),
		}
	}
	ok, err := e.store.CommitScheduleTick(&row, fields, run)
	if err != nil {
		e.log.Warn("could not record a skipped schedule tick", "schedule", row.ID, "err", err)
		return
	}
	if !ok || run == nil {
		return
	}
	e.record(store.Event{
		ThreadID: threadID, TurnID: e.lastTurnID(threadID),
		Kind: KindScheduleSkipped, AgentID: swarm.DefaultManagerID,
		Text: row.ID,
	})
}

func (e *Engine) latestScheduleRun(scheduleID string) (*store.ScheduleRun, error) {
	runs, err := e.store.ListRuns(scheduleID)
	if err != nil || len(runs) == 0 {
		return nil, err
	}
	return &runs[len(runs)-1], nil
}

func preserveStandaloneManualNext(row store.Schedule, now time.Time, manual bool) bool {
	return manual && (row.Kind == store.ScheduleStandalone || row.ThreadID == "") &&
		!row.NextRunAt.IsZero() && row.NextRunAt.After(now)
}

func skippedScheduleFields(row store.Schedule, spec scheduleSpec, now time.Time, manual bool) map[string]any {
	fields := map[string]any{}
	if spec.delay != 0 {
		// A one-shot that hits a busy tick stays due. Do not write
		// status=active: that would resurrect a cancelled wait. Only
		// bump next_run_at=now so the next idle tick retries.
		fields["next_run_at"] = now
	} else if !preserveStandaloneManualNext(row, now, manual) {
		// Advance from now, not from the stale next_run_at. Missed
		// interval or cron beats are not queued as follow-ups.
		next := spec.nextAfter(now)
		if !next.IsZero() {
			fields["next_run_at"] = next
		}
	}
	return fields
}

func (e *Engine) startScheduledTurn(row store.Schedule, spec scheduleSpec, now time.Time, threadID string) {
	e.fireMu.Lock()
	c := e.claimScheduledFire(row, spec, now, threadID, false, false)
	e.fireMu.Unlock()
	if c == nil {
		return
	}
	_, _ = e.startClaimedFire(*c)
}

func (e *Engine) startClaimedFire(c claimedFire) (*store.Turn, error) {
	done, err := e.beginAdmission()
	if err != nil {
		e.releaseOneShotClaim(c)
		return nil, err
	}
	defer done()
	return e.startAdmittedFire(c)
}

func (e *Engine) startAdmittedFire(c claimedFire) (*store.Turn, error) {
	var oneShot *claimedFire
	if c.spec.delay != 0 {
		oneShot = &c
		defer e.releaseOneShotClaim(c)
	}
	threadID := c.threadID
	var standalone *store.Schedule
	var newThread *store.Thread
	if c.standalone {
		standalone = &c.row
		if threadID == "" {
			th, prepared, err := e.newStandaloneFireThread(c.row, oneShot != nil)
			if err != nil {
				return nil, e.failScheduleFire(c, threadID, err)
			}
			threadID = th.ID
			if prepared {
				newThread = th
			}
		}
	}
	turn, err := e.startTurnInput(threadID, UserInput{
		Text:               ScheduleContinueText(c.row.Prompt),
		ContinueSchedule:   true,
		ScheduleID:         c.row.ID,
		ScheduleRunID:      c.run.ID,
		scheduleRunNow:     c.manual,
		standaloneSchedule: standalone,
		oneShotFire:        oneShot,
		newScheduleThread:  newThread,
	})
	if err != nil {
		if newThread != nil {
			e.discardPreparedThread(newThread)
		}
		return nil, e.failScheduleFire(c, threadID, err)
	}
	return turn, nil
}

func (e *Engine) releaseOneShotClaim(c claimedFire) {
	if c.spec.delay == 0 {
		return
	}
	e.fireMu.Lock()
	defer e.fireMu.Unlock()
	if e.oneShotClaims[c.row.ID] == c.run.ID {
		delete(e.oneShotClaims, c.row.ID)
	}
}

func (e *Engine) failScheduleFire(c claimedFire, threadID string, err error) error {
	if errors.Is(err, ErrBusy) || errors.Is(err, store.ErrPlanChanged) {
		now := e.clock()
		if c.spec.delay != 0 {
			e.skipBusyFire(c.row, c.spec, now, threadID, c.manual)
		} else {
			next := c.spec.nextAfter(now)
			if preserveStandaloneManualNext(c.row, now, c.manual) {
				next = c.row.NextRunAt
			}
			if settled, writeErr := e.store.FinishBusySkippedClaim(c.row, c.run.ID, err.Error(), next); writeErr != nil {
				e.log.Warn("could not settle a busy schedule claim", "schedule", c.row.ID, "err", writeErr)
			} else if settled {
				e.record(store.Event{
					ThreadID: threadID, TurnID: e.lastTurnID(threadID),
					Kind: KindScheduleSkipped, AgentID: swarm.DefaultManagerID,
					Text: c.row.ID,
				})
			}
		}
		return ErrSkippedBusy
	}
	if c.spec.delay != 0 {
		if !errors.Is(err, store.ErrScheduleFireChanged) && !errors.Is(err, store.ErrScheduleRunConflict) {
			if writeErr := e.recordOneShotStartFailure(c, err.Error()); writeErr != nil {
				e.log.Warn("could not record a failed one-shot", "schedule", c.row.ID, "err", writeErr)
			}
		}
	} else if !errors.Is(err, store.ErrScheduleRunConflict) {
		if writeErr := e.store.FinishRun(c.run.ID, store.ScheduleRunError, err.Error(), true); writeErr != nil {
			e.log.Warn("could not close a failed schedule claim", "schedule", c.row.ID, "err", writeErr)
		}
	}
	e.log.Warn("could not start a scheduled turn", "schedule", c.row.ID, "err", err)
	return err
}

func (e *Engine) recordOneShotStartFailure(c claimedFire, summary string) error {
	latest, err := e.latestScheduleRun(c.row.ID)
	if err != nil {
		return err
	}
	if latest != nil && latest.Status == store.ScheduleRunError && latest.TurnID == "" &&
		latest.Summary == summary && !latest.CreatedAt.Before(c.row.UpdatedAt) {
		return nil
	}
	run, ended := *c.run, time.Now().UTC()
	run.Status, run.Summary, run.Unread, run.EndedAt = store.ScheduleRunError, summary, true, &ended
	_, err = e.store.CommitScheduleTick(&c.row, nil, &run)
	return err
}

func (e *Engine) newStandaloneFireThread(row store.Schedule, oneShot bool) (*store.Thread, bool, error) {
	if !oneShot {
		th, err := e.mintStandaloneThread(row)
		return th, false, err
	}
	e.workspaceMu.Lock()
	defer e.workspaceMu.Unlock()
	th, err := e.prepareThread(row.Title, row.ProviderID, row.ProjectID)
	if err != nil {
		return nil, false, err
	}
	if strings.TrimSpace(row.Model) != "" {
		th.Model = row.Model
	}
	if strings.TrimSpace(row.ReasoningEffort) != "" {
		th.ReasoningEffort = row.ReasoningEffort
	}
	return th, true, nil
}

func (e *Engine) mintStandaloneThread(row store.Schedule) (*store.Thread, error) {
	th, err := e.CreateThread(row.Title, row.ProviderID, row.ProjectID)
	if err != nil {
		return nil, err
	}
	fields := map[string]any{}
	if strings.TrimSpace(row.Model) != "" {
		fields["model"] = row.Model
	}
	if strings.TrimSpace(row.ReasoningEffort) != "" {
		fields["reasoning_effort"] = row.ReasoningEffort
	}
	if len(fields) > 0 {
		if err := e.store.UpdateThread(th.ID, fields); err != nil {
			e.log.Warn("could not copy schedule model onto the minted conversation", "schedule", row.ID, "err", err)
		}
	}
	return th, nil
}

func fireScheduleFields(row store.Schedule, spec scheduleSpec, now time.Time, manual bool) map[string]any {
	fields := map[string]any{
		"last_run_at": now,
		"run_count":   row.RunCount + 1,
	}
	if row.MaxRuns > 0 && row.RunCount+1 >= row.MaxRuns {
		fields["status"] = store.ScheduleDone
	} else if !preserveStandaloneManualNext(row, now, manual) {
		from := now
		// Run-now before a thread-wait cron slot consumes that slot so the
		// wait banner and ticker do not repeat it. Standalone Run-now is an
		// ad-hoc trigger and keeps its future scheduled slot intact above.
		if spec.every == 0 && !row.NextRunAt.IsZero() && row.NextRunAt.After(now) {
			from = row.NextRunAt
		}
		next := spec.nextAfter(from)
		if !next.IsZero() {
			fields["next_run_at"] = next
		}
	}
	return fields
}

func (e *Engine) retireExhaustedSchedule(row store.Schedule, now time.Time) bool {
	if !row.FireLimitReached(now) {
		return false
	}
	ok, err := e.store.CommitScheduleTick(&row, map[string]any{"status": store.ScheduleDone}, nil)
	if err != nil {
		e.log.Warn("could not retire an exhausted schedule", "schedule", row.ID, "err", err)
	} else if ok {
		e.continueGoalAfterWakeStop(&row)
	}
	return true
}

// RunScheduleNow fires one wait immediately, even when next_run_at is
// still in the future. The ticker path is ListDue; this is the inbox
// button. fireMu is only held while claiming — StartTurn is outside it.
func (e *Engine) RunScheduleNow(id string) (*store.Turn, error) {
	done, err := e.beginAdmission()
	if err != nil {
		return nil, err
	}
	defer done()
	c, err := e.claimRunNow(id)
	if err != nil {
		return nil, err
	}
	c.manual = true
	return e.startAdmittedFire(*c)
}

func (e *Engine) claimRunNow(id string) (*claimedFire, error) {
	if e.restarting() {
		return nil, ErrRestarting
	}
	e.fireMu.Lock()
	defer e.fireMu.Unlock()

	row, err := e.store.GetSchedule(id)
	if err != nil {
		return nil, err
	}
	if row.Status != store.ScheduleActive {
		return nil, fmt.Errorf("engine: schedule is not active")
	}
	if e.oneShotClaims[row.ID] != "" {
		return nil, ErrSkippedBusy
	}
	if e.retireExhaustedSchedule(*row, e.clock()) {
		return nil, fmt.Errorf("engine: schedule has reached its run limit or end time")
	}
	running, err := e.store.HasRunningRun(row.ID)
	if err != nil {
		return nil, err
	}
	if running {
		return nil, ErrSkippedBusy
	}
	spec, err := parseScheduleSpec(row.DelayS, row.EveryS, row.Cron, e.scheduleMinInterval())
	if err != nil {
		return nil, err
	}
	now := e.clock()
	if row.Kind == store.ScheduleStandalone || row.ThreadID == "" {
		c, err := e.claimStandaloneFire(*row, spec, now, true)
		if err != nil {
			return nil, err
		}
		if c == nil {
			return nil, fmt.Errorf("engine: could not claim the schedule")
		}
		return c, nil
	}
	th, err := e.store.GetThread(row.ThreadID)
	if err != nil {
		return nil, err
	}
	if th.PlanMode || e.Status(row.ThreadID).Running {
		e.skipBusyFire(*row, spec, now, row.ThreadID, true)
		return nil, ErrSkippedBusy
	}
	c := e.claimScheduledFire(*row, spec, now, row.ThreadID, false, true)
	if c == nil {
		return nil, fmt.Errorf("engine: could not claim the schedule")
	}
	return c, nil
}
