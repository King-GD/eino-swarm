package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
)

// Tool names travel in transcripts and Trace. Renaming one is a protocol change.
const (
	ToolScheduleWake   = "schedule_wake"
	ToolScheduleTask   = "schedule_task"
	ToolCancelSchedule = "cancel_schedule"
	ToolReportSchedule = "report_schedule"
)

const (
	scheduleWakeDesc = "Arm or replace a wait on this conversation. Call this when progress is gated on time or a condition that is not worth polling inside this turn. End the turn after the wait is armed. When remaining time is an estimate, bias delay_s/every_s to about a third of it; extra checks are fine. Do not schedule work that can finish now. Do not use a wait instead of asking the human. A human prohibition on parking this conversation overrides this guidance; only later direct human permission can lift it."
	scheduleTaskDesc = "Arm an independent job that keeps findings in its own conversation. Only from a human-originated turn — never from a continuation, a scheduled check, or an accepted-plan execute turn."
	cancelSchedDesc  = "Cancel a wait by id so it stops firing."
	reportSchedDesc  = "Report the result of a scheduled check. Empty findings mean nothing to surface. Call this only on a scheduled turn. With ok: true, report_pending: true means queued for review after this check. Do not resend or poll. next_in_s arms a repeating every_s interval; omitting it accepts the report without arming another check. If this wait is on an estimated remaining time and still open, recadence shorter, never stretch. Human prohibitions on parking this conversation forbid next_in_s; reporting without it and ending the wait remain available."
)

func scheduleCadenceParams() map[string]*schema.ParameterInfo {
	return map[string]*schema.ParameterInfo{
		"prompt":   {Type: schema.String, Required: true, Desc: "instruction for each fire"},
		"delay_s":  {Type: schema.Integer, Desc: "one-shot wait in seconds"},
		"every_s":  {Type: schema.Integer, Desc: "interval in seconds"},
		"cron":     {Type: schema.String, Desc: "5-field expression in the host timezone"},
		"title":    {Type: schema.String, Desc: "optional short label"},
		"max_runs": {Type: schema.Integer, Desc: "optional cap; 0 means until cancelled"},
		"until":    {Type: schema.String, Desc: "optional RFC3339 end time"},
	}
}

func scheduleWakeCadenceParams() map[string]*schema.ParameterInfo {
	params := scheduleCadenceParams()
	params["delay_s"] = &schema.ParameterInfo{Type: schema.Integer, Desc: "one-shot wait in seconds; for an estimated remaining time, pass about a third of it, not the full estimate"}
	params["every_s"] = &schema.ParameterInfo{Type: schema.Integer, Desc: "interval in seconds; prefer this when remaining time is an estimate, about a third of that estimate"}
	return params
}

// ScheduleWakeTool upserts a thread wake on the current conversation.
func ScheduleWakeTool(run func(args string) (string, error)) tool.BaseTool {
	// No id parameter. An optional id is a name the model invents on the
	// first arm, when this conversation has no wait to copy. The host
	// assigns the id. cancel_schedule is what takes one.
	return newScheduleTool(ToolScheduleWake, scheduleWakeDesc, scheduleWakeCadenceParams(), run)
}

// ScheduleTaskTool creates a standalone job. The handler must refuse
// synthetic turns (goal continue, schedule continue, plan implement).
func ScheduleTaskTool(run func(args string) (string, error)) tool.BaseTool {
	return newScheduleTool(ToolScheduleTask, scheduleTaskDesc, scheduleCadenceParams(), run)
}

// CancelScheduleTool stops a wait by id.
func CancelScheduleTool(run func(args string) (string, error)) tool.BaseTool {
	return newScheduleTool(ToolCancelSchedule, cancelSchedDesc, map[string]*schema.ParameterInfo{
		"id": {Type: schema.String, Required: true, Desc: "the wait to cancel"},
	}, run)
}

// ReportScheduleTool records findings for a scheduled turn. Empty findings
// produce a no-findings receipt. The terminal decides Chat visibility.
func ReportScheduleTool(run func(args string) (string, error)) tool.BaseTool {
	return newScheduleTool(ToolReportSchedule, reportSchedDesc, map[string]*schema.ParameterInfo{
		"findings":  {Type: schema.String, Desc: "what changed; empty means nothing to surface"},
		"keep":      {Type: schema.Boolean, Desc: "keep firing; false cancels the wait. Default true"},
		"next_in_s": {Type: schema.Integer, Desc: "optional repeating interval in seconds, persisted as every_s, not a one-shot delay; for an estimated remaining wait, bias short, never stretch"},
	}, run)
}

func newScheduleTool(name, desc string, params map[string]*schema.ParameterInfo, run func(string) (string, error)) tool.BaseTool {
	if run == nil {
		run = func(string) (string, error) {
			return scheduleToolFailure("%s is not wired", name), nil
		}
	}
	return &jsonArgsTool{name: name, desc: desc, params: params, run: run}
}

type jsonArgsTool struct {
	name, desc string
	params     map[string]*schema.ParameterInfo
	run        func(args string) (string, error)
	runContext func(context.Context, string) (string, error)
}

func (t *jsonArgsTool) Info(context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{
		Name:        t.name,
		Desc:        t.desc,
		ParamsOneOf: schema.NewParamsOneOfByParams(t.params),
	}, nil
}

func (t *jsonArgsTool) InvokableRun(ctx context.Context, args string, _ ...tool.Option) (string, error) {
	var out string
	var err error
	if t.runContext != nil {
		out, err = t.runContext(ctx, args)
	} else {
		out, err = t.run(args)
	}
	if err != nil {
		return scheduleToolFailure("%s", err.Error()), nil
	}
	if strings.TrimSpace(out) == "" {
		return `{"ok":true}`, nil
	}
	return out, nil
}

func denyScheduleTools() []tool.BaseTool {
	deny := func(string) (string, error) {
		return scheduleToolFailure("%s", "workers cannot schedule"), nil
	}
	return []tool.BaseTool{
		ScheduleWakeTool(deny),
		ScheduleTaskTool(deny),
		CancelScheduleTool(deny),
		ReportScheduleTool(deny),
	}
}

// scheduleWakeFloorNote states the enforced minimum beside the guidance that
// pushes a wait below it: a third of a short estimate is under the floor.
func scheduleWakeFloorNote(min time.Duration) string {
	n := minSeconds(min)
	return fmt.Sprintf(" delay_s and every_s must be at least %d seconds; a shorter wait is refused, so when a third of the estimate is below that, use %d.", n, n)
}

func (rt *runtime) managerScheduleTools(turn *store.Turn) []tool.BaseTool {
	e := rt.engine
	tid := rt.threadID
	turnID := ""
	if turn != nil {
		turnID = turn.ID
	}
	wake := ScheduleWakeTool(nil).(*jsonArgsTool)
	wake.desc += scheduleWakeFloorNote(e.scheduleMinInterval())
	wake.runContext = func(ctx context.Context, args string) (string, error) {
		return e.scheduleWakeContextJSON(ctx, tid, turnID, args)
	}
	report := ReportScheduleTool(nil).(*jsonArgsTool)
	report.runContext = func(ctx context.Context, args string) (string, error) {
		return e.reportScheduleContextJSON(ctx, tid, turnID, args)
	}
	return []tool.BaseTool{
		wake,
		ScheduleTaskTool(func(args string) (string, error) {
			return e.scheduleTaskJSON(tid, turnID, args)
		}),
		CancelScheduleTool(func(args string) (string, error) {
			return e.cancelScheduleJSON(tid, turnID, args)
		}),
		report,
	}
}

type scheduleToolArgs struct {
	ID             string `json:"id"`
	Prompt         string `json:"prompt"`
	Title          string `json:"title"`
	DelayS         int    `json:"delay_s"`
	EveryS         int    `json:"every_s"`
	Cron           string `json:"cron"`
	MaxRuns        int    `json:"max_runs"`
	Until          string `json:"until"`
	Findings       string `json:"findings"`
	Keep           *bool  `json:"keep"`
	NextInS        int    `json:"next_in_s"`
	NextInSPresent bool   `json:"-"`
}

func parseScheduleToolArgs(args string) (scheduleToolArgs, error) {
	var a scheduleToolArgs
	s := strings.TrimSpace(args)
	if s == "" || s == "{}" {
		return a, nil
	}
	if err := json.Unmarshal([]byte(args), &a); err != nil {
		return a, fmt.Errorf("could not read the arguments: %v", err)
	}
	var fields map[string]json.RawMessage
	// The typed parse above already verified that this is a JSON object.
	_ = json.Unmarshal([]byte(args), &fields)
	for name := range fields {
		if strings.EqualFold(name, "next_in_s") {
			a.NextInSPresent = true
			break
		}
	}
	return a, nil
}

func parseUntilAt(raw string) (*time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return nil, fmt.Errorf("until must be RFC3339")
	}
	u := t.UTC()
	return &u, nil
}

func (e *Engine) scheduleInputFromArgs(a scheduleToolArgs) (ScheduleInput, error) {
	until, err := parseUntilAt(a.Until)
	if err != nil {
		return ScheduleInput{}, err
	}
	prompt := strings.TrimSpace(a.Prompt)
	if prompt == "" {
		return ScheduleInput{}, fmt.Errorf("a schedule needs a prompt")
	}
	return ScheduleInput{
		Prompt:  prompt,
		Title:   strings.TrimSpace(a.Title),
		DelayS:  a.DelayS,
		EveryS:  a.EveryS,
		Cron:    strings.TrimSpace(a.Cron),
		MaxRuns: a.MaxRuns,
		UntilAt: until,
	}, nil
}

func (e *Engine) scheduleWakeJSON(threadID, turnID, args string) (string, error) {
	return e.scheduleWakeContextJSON(context.Background(), threadID, turnID, args)
}

func (e *Engine) scheduleWakeContextJSON(ctx context.Context, threadID, turnID, args string) (string, error) {
	if err := e.verifyThreadWakePolicy(ctx, threadID, turnID); err != nil {
		return threadWakeFailure(err), nil
	}
	e.goalWakeMu.Lock()
	defer e.goalWakeMu.Unlock()
	scope, err := e.wakeGoalScope(threadID, turnID)
	if err != nil {
		return goalScheduleFailure(err), nil
	}
	if msg, err := e.interruptedWakeRefusal(threadID); err != nil {
		return scheduleToolFailure("%s", err.Error()), nil
	} else if msg != "" {
		return scheduleToolFailure("%s", msg), nil
	}
	a, err := parseScheduleToolArgs(args)
	if err != nil {
		return scheduleToolFailure("%s", err.Error()), nil
	}
	in, err := e.scheduleInputFromArgs(a)
	if err != nil {
		return scheduleToolFailure("%s", err.Error()), nil
	}
	in.Kind = store.ScheduleThread
	in.ThreadID = threadID
	in.OriginThreadID = threadID
	in.CreatedBy = store.ScheduleCreatedManager
	th, err := e.store.GetThreadContext(ctx, threadID)
	if err != nil {
		return goalScheduleFailure(err), nil
	}
	in.ProjectID = th.ProjectID
	// The tool schema has no id. A leftover one is only honored when it
	// names a live wait on this conversation, because a previous tool
	// result showed that id. Anything else is not a name: follow the
	// omit-id path instead of returning the store sentinel. A row that is
	// not a live wake on this conversation still fails.
	if id := strings.TrimSpace(a.ID); id != "" {
		_, err := e.store.GetSchedule(id)
		if err == nil {
			row, err := e.replaceThreadWake(threadID, id, in, scope)
			if err != nil {
				return goalScheduleFailure(err), nil
			}
			return scheduleArmedOK(row), nil
		}
		if !errors.Is(err, store.ErrNotFound) {
			return scheduleToolFailure("%s", err.Error()), nil
		}
	}
	found, listErr := e.openThreadWakeID(threadID)
	if listErr != nil {
		return scheduleToolFailure("%s", listErr.Error()), nil
	}
	if found != "" {
		row, err := e.replaceThreadWake(threadID, found, in, scope)
		if err == nil {
			return scheduleArmedOK(row), nil
		}
		if !errors.Is(err, store.ErrNotFound) {
			return goalScheduleFailure(err), nil
		}
	}
	row, err := e.createSchedule(in, scope)
	if err != nil {
		return goalScheduleFailure(err), nil
	}
	return scheduleArmedOK(row), nil
}

// openThreadWakeID is the live wake on this conversation, if any. Omitting
// id from schedule_wake must replace that row instead of minting a second.
// A list error must fail the tool: swallowing it stacked a second wake.
func (e *Engine) openThreadWakeID(threadID string) (string, error) {
	if threadID == "" || e.store == nil {
		return "", nil
	}
	rows, err := e.store.ListSchedules()
	if err != nil {
		return "", fmt.Errorf("engine: list schedules: %w", err)
	}
	var id string
	var next time.Time
	for _, row := range rows {
		if row.Kind != store.ScheduleThread || row.ThreadID != threadID {
			continue
		}
		if row.Status != store.ScheduleActive {
			continue
		}
		if id == "" || row.NextRunAt.Before(next) {
			id = row.ID
			next = row.NextRunAt
		}
	}
	return id, nil
}

func (e *Engine) replaceThreadWake(threadID, id string, in ScheduleInput, scope *store.GoalTurnScope) (*store.Schedule, error) {
	row, err := e.store.GetSchedule(id)
	if err != nil {
		return nil, err
	}
	if row.Kind != store.ScheduleThread || row.ThreadID != threadID {
		return nil, fmt.Errorf("engine: that wait is not a wake on this conversation")
	}
	if row.Status != store.ScheduleActive && row.Status != store.SchedulePaused {
		return nil, fmt.Errorf("engine: that wait is no longer active")
	}
	spec, err := parseScheduleSpec(in.DelayS, in.EveryS, in.Cron, e.scheduleMinInterval())
	if err != nil {
		return nil, err
	}
	next, err := firstRunAt(spec, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	fields := map[string]any{
		"prompt":      in.Prompt,
		"project_id":  in.ProjectID,
		"delay_s":     in.DelayS,
		"every_s":     in.EveryS,
		"cron":        in.Cron,
		"max_runs":    in.MaxRuns,
		"until_at":    in.UntilAt,
		"next_run_at": next,
	}
	if in.Title != "" {
		fields["title"] = in.Title
		fields["title_auto"] = false
	}
	if err := e.store.ReplaceThreadWakeForTurn(scope, threadID, id, fields); err != nil {
		return nil, err
	}
	got, err := e.store.GetSchedule(id)
	if err != nil {
		return nil, err
	}
	e.recordScheduleArmed(got)
	e.kickScheduleTitle(got)
	return got, nil
}

func (e *Engine) scheduleTaskJSON(threadID, turnID, args string) (string, error) {
	if err := e.requireHumanOriginatedTurn(threadID, turnID); err != nil {
		return scheduleToolFailure("%s", err.Error()), nil
	}
	a, err := parseScheduleToolArgs(args)
	if err != nil {
		return scheduleToolFailure("%s", err.Error()), nil
	}
	in, err := e.scheduleInputFromArgs(a)
	if err != nil {
		return scheduleToolFailure("%s", err.Error()), nil
	}
	in.Kind = store.ScheduleStandalone
	in.OriginThreadID = threadID
	in.CreatedBy = store.ScheduleCreatedManager
	if th, err := e.store.GetThread(threadID); err == nil {
		in.ProjectID = th.ProjectID
		in.ProviderID = th.ProviderID
		in.Model = th.Model
		in.ReasoningEffort = th.ReasoningEffort
	}
	row, err := e.CreateSchedule(in)
	if err != nil {
		return scheduleToolFailure("%s", err.Error()), nil
	}
	return scheduleArmedOK(row), nil
}

func (e *Engine) requireHumanOriginatedTurn(threadID, turnID string) error {
	turn, err := e.store.GetTurn(turnID)
	if err != nil {
		return err
	}
	if turn.ThreadID != threadID {
		return fmt.Errorf("engine: that turn is not on this conversation")
	}
	if turn.GoalContinue {
		return fmt.Errorf("engine: a standing-objective continuation cannot arm an independent job")
	}
	if turn.ScheduleContinue {
		return fmt.Errorf("engine: a scheduled check cannot arm an independent job")
	}
	// The durable marker identifies an implementation even without its
	// original runtime.
	if e.runtimeFor(threadID).recordingPlanImplement() || e.turnHasKind(turnID, KindPlanImplemented) {
		return fmt.Errorf("engine: an accepted-plan execute turn cannot arm an independent job")
	}
	return nil
}

func (e *Engine) cancelScheduleJSON(_, _, args string) (string, error) {
	a, err := parseScheduleToolArgs(args)
	if err != nil {
		return scheduleToolFailure("%s", err.Error()), nil
	}
	id := strings.TrimSpace(a.ID)
	if id == "" {
		return scheduleToolFailure("%s", "id is required"), nil
	}
	if err := e.cancelSchedule(id); err != nil {
		return scheduleToolFailure("%s", err.Error()), nil
	}
	body, _ := json.Marshal(map[string]any{"ok": true, "id": id})
	return string(body), nil
}

func (e *Engine) reportScheduleJSON(threadID, turnID, args string) (string, error) {
	return e.reportScheduleContextJSON(context.Background(), threadID, turnID, args)
}

// rearmScheduleInterval is report_schedule next_in_s. A delay one-shot is
// already marked done at claim; writing every_s without flipping status
// left a future next_run_at that the ticker would never fire. Cancelled
// and paused rows stay dead — recadence is not an undo.
func (e *Engine) rearmScheduleInterval(sch *store.Schedule, nextInS int) error {
	return e.rearmScheduleIntervalForTurn(sch, nextInS, nil)
}

func (e *Engine) rearmScheduleIntervalForTurn(sch *store.Schedule, nextInS int, scope *store.GoalTurnScope) error {
	if sch == nil || nextInS == 0 {
		return nil
	}
	next := time.Now().UTC().Add(time.Duration(nextInS) * time.Second)
	fields := map[string]any{
		"every_s":     nextInS,
		"delay_s":     0,
		"cron":        "",
		"next_run_at": next,
	}
	if err := e.store.RearmScheduleForTurn(scope, sch.ID, e.maxActiveSchedules(), fields); err != nil {
		if errors.Is(err, store.ErrScheduleCap) {
			return fmt.Errorf("engine: too many active schedules")
		}
		return err
	}
	got, err := e.store.GetSchedule(sch.ID)
	if err != nil {
		return err
	}
	e.recordScheduleArmed(got)
	*sch = *got
	return nil
}

func (e *Engine) scheduleForTurn(turn *store.Turn) *store.Schedule {
	if turn == nil || turn.ScheduleRunID == "" {
		return nil
	}
	run, err := e.store.GetRun(turn.ScheduleRunID)
	if err != nil {
		return nil
	}
	sch, err := e.store.GetSchedule(run.ScheduleID)
	if err != nil {
		return nil
	}
	return sch
}

// scheduleArmedOK quotes the persisted arming facts for manager prose.
// Admission still checks the current plan, since it may subsequently change.
func scheduleArmedOK(row *store.Schedule) string {
	body, _ := json.Marshal(scheduleArmedReceiptFields(row))
	return string(body)
}

func scheduleArmedFields(row *store.Schedule) map[string]any {
	kind := "thread"
	if row.Kind == store.ScheduleStandalone {
		kind = "independent"
	}
	cadenceType := "delay"
	if row.Cron != "" {
		cadenceType = "cron"
	} else if row.EveryS > 0 {
		cadenceType = "every"
	}
	out := map[string]any{
		"ok": true, "id": row.ID, "kind": kind, "cadence_type": cadenceType,
		"delay_s": row.DelayS, "every_s": row.EveryS, "cron": row.Cron,
		"next_run_at": row.NextRunAt.Format(time.RFC3339Nano), "armed_this_turn": true,
	}
	if note := scheduleCadenceNote(row); note != "" {
		out["cadence"] = note
	}
	return out
}

func scheduleCadenceNote(row *store.Schedule) string {
	switch {
	case row == nil:
		return ""
	case row.Cron != "":
		return fmt.Sprintf("recurring: fires on cron %q until cancelled, max_runs or until_at.", row.Cron)
	case row.EveryS > 0:
		return fmt.Sprintf("recurring: fires every %ds until cancelled, max_runs or until_at.", row.EveryS)
	case row.DelayS > 0:
		return fmt.Sprintf("one-shot: fires once, %ds from now. It does not repeat; a further check needs another %s call, or arm every_s for a repeating wait.", row.DelayS, ToolScheduleWake)
	}
	return ""
}

func scheduleToolFailure(format string, args ...any) string {
	body, _ := json.Marshal(map[string]any{
		"ok":    false,
		"error": fmt.Sprintf(format, args...),
	})
	return string(body)
}
