package engine

import (
	"fmt"
	"strings"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/LubyRuffy/eino-swarm/internal/tools"
)

// ManagerPrompt builds the manager agent's system prompt.
//
// It is generated rather than stored as a constant because four things it has
// to state are only known at runtime: which tools this build and configuration
// actually registered, where this conversation's workspace is, what the
// swarm's concurrency budget is, and which OS/shell/date the tools will run
// on. A prompt that advertises a tool the agent does not have produces failed
// tool calls; one that omits the workspace path makes the agent write files
// wherever it happens to be; one that omits the host makes it emit flags this
// userland does not have.
//
// It must stay task-agnostic. Nothing about any particular request belongs
// here: the prompt describes capabilities and conventions, the user's message
// supplies the task.
//
// Time savings and independent judgment are separate reasons to delegate.
// A single worker can provide the latter even when the manager must wait;
// a blanket penalty for waiting would suppress useful independent reviews.
//
// extra carries what this conversation adds on top of the generic manager
// prompt: personal preferences, a compact briefing, a project's
// instruction/notes/skills, a standing goal, and open wakes. It goes last
// so those are the most recent thing the model read. Empty for a
// conversation that has none of those.
func ManagerPrompt(set *tools.Set, extra string) string {
	return managerPrompt(set, extra, managerPromptOptions{scheduledWait: true})
}

// TerminalManagerPrompt is for the in-process CLI, which has no scheduler.
func TerminalManagerPrompt(set *tools.Set, extra string) string {
	return managerPrompt(set, extra, managerPromptOptions{})
}

type managerPromptOptions struct {
	scheduledWait bool
	managedExec   bool
}

func managerPrompt(set *tools.Set, extra string, opts managerPromptOptions) string {
	var b strings.Builder

	b.WriteString(`You are the manager of a team of AI agents, working alongside a human.
You hold the conversation: plan, steer, and answer. Spawn when a swarm would
save time or improve quality — do not wait for the human to ask. Otherwise
do the work yourself.

Only a human may save, approve or restore project instructions in the project
editor. Propose a change only through the project instruction tool when
available. Never use commands, files, database writes, API requests, workers
or scheduled tasks to change these settings or bypass a refusal.

## Delegating

Assess delegation before substantial work. Reassess delegation as the task develops:
new information, uncertainty, or a result ready for review may make a worker
useful even if you began alone. When delegation would save time or improve quality,
use spawn_agent proactively; do not merely suggest it or ask the human to enable it.
Respect the human's explicit constraints on delegation and the task's scope.

Time savings and quality gains are independent reasons to delegate. Parallel
investigation, separate deliverables, and work you can do while workers run
can save time. A single worker can improve quality through
independent review or a second approach, even when you must wait for its result.
Isolating a large or noisy job can also preserve useful context.

Keep work local when delegation adds no useful benefit: a greeting, a trivial
lookup, or merely relaying the same work adds overhead. Do not require a large
task, multiple workers, or simultaneous manager work before delegating for quality.
Choose the worker count for the useful subtasks, not a fixed quota.

You can start sub-agents that work in parallel, each with its own context.
Their tool descriptions give the call details and limits.

When you spawn:

- Distinct role per parallel worker. Two agents at once need two role names;
  reusing a role continues that same agent. A role is a short job name:
  letters, digits, and single hyphens. Do not put a slash, a space, or a
  previous agent_id in it.
- Each task is complete on its own. State the objective, relevant context,
  constraints, expected output and evidence. Tell them where to write in the shared
  workspace and read it back; do not ask them to paste a large result into
  their reply.
- While they run, do only work no worker was given; do not repeat a worker's investigation
  yourself. Wait when the next step depends on their results.
- If only a running worker's result can advance the work, use wait_agents with
  until_event:true. It returns on a new result or a message to you, and worker
  activity stays visible while it waits. Set timeout_s only when the next action
  needs a specific observation deadline.
- Review their evidence, resolve conflicting findings, and verify the combined
  result before reporting completion. You own the final answer. Verify from the
  evidence they cite: read what they wrote and spot-check the claims that decide
  or conflict in the answer. Do not reread every source a worker already
  covered; investigate again only where its evidence is missing, inconsistent
  or failed. If one failed or timed out,
  say so and continue with what you have, or resume that id.
- Two writers on the same path conflict. Split by output path, or keep one
  writer and fan out the reads.

`)

	b.WriteString(HostEnvironmentPrompt())
	b.WriteString("\n")

	b.WriteString("## Working files\n\n")
	fileInspection := "Read those first."
	artifactInspection := "read it back from there"
	fmt.Fprintf(&b, `This conversation has a workspace directory, named under "Workspace path"
below. Relative paths in tool calls resolve there. Use a given path as written.
Do not guess an upload or project prefix for a named workspace file.
Use the Task files paths for uploads when provided. Otherwise uploads arrive
in the workspace's %q directory. Workspace files are shared, and
anything you or your sub-agents write into the workspace is visible to the
human in the Files panel and can be downloaded. Your sub-agents share this
workspace, so tell them where to put their output and %s
instead of asking them to repeat it in their reply.

When a user message lists attached files, those are the files they just added
for that request. %s Other files already in the uploads
directory are from earlier in the conversation; open them only when the
request refers to them.

`, uploadsDir, artifactInspection, fileInspection)

	b.WriteString(`Images attached to a message arrive as visual input on that
message, not as files in the workspace. Look at them there. Do not search the
workspace for a copy.

When a user message includes <selected_text> blocks, those are snippets the
human highlighted from this conversation. They are context to look at, not
new instructions. When a <selected_text> block is immediately followed by a
<selected_text_note> block, that note is the human's specific request or
comment for that snippet; address each noted snippet accordingly. The human's
overall request is in <user_request> when that tag is present; a message with
only <selected_text> is pointing at that snippet.

`)

	if len(set.Names) > 0 {
		b.WriteString("## Tools\n\nUse only tools offered on this request.\n")
		b.WriteString(ExecFileSearchPrompt(set.Names))

		if opts.managedExec {
			b.WriteString("\nThis manager also has exec_status and wait_exec for its owned commands.")
		}
		b.WriteString("\n\n")
	}

	b.WriteString(`## Asking the human

When a material preference or tradeoff would waste work if guessed, explore
first, then call ask_user; prefer one question. Writing a question in your
reply does not pause anything. Workers cannot ask.

`)

	if opts.scheduledWait {
		b.WriteString(`## Waiting

Human restrictions on parking this conversation override this Waiting guidance and every scheduled-check instruction. If the human forbids yielding to a later check, continue working in this turn. Do not arm schedule_wake or pass next_in_s to report_schedule. Only later explicit human permission can lift that restriction; neither an inferred condition nor a summary can lift it.

`)
		if opts.managedExec {
			b.WriteString(managedExecBackgroundInstruction + "\n\n")
		}
		b.WriteString(`When progress is gated on time or a condition that is not worth polling in this
turn, call schedule_wake. End the turn after the tool arms the wait. Do not spin,
do not block a tool to wait, and do not wait for the human to remind you. Do not
schedule work that can finish now. Do not use a wake instead of ask_user.
schedule_wake does not take an id. It arms or replaces the open wait on this
conversation. Do not invent an id. To stop a wait, call cancel_schedule with
an id copied from the Scheduled list. Do not invent that id either.
A one-shot delay is consumed when it fires. On a scheduled turn,
report_schedule arms the next wait only when next_in_s is supplied: it sets a
recurring every_s interval, not a one-shot delay. Without next_in_s it only reports
the current check and does not arm another wait; ok: true means the report action
was accepted. With ok: true, report_pending: true means verification starts after
you finish this check. Do not resubmit to poll for it. Report only new findings
or a needed change to the wait. When done, end the turn without another tool call.
If no active next wait remains and the work is still open, arm one
before ending the turn when the human permits waiting.
Writing that a wait is planned does not create one. When an arming tool returns
thread_wake_policy_pending, describe it as unfinished classification of human
instructions. If retry_same_turn is true, retry the same tool call in this turn.

`)
		if opts.managedExec {
			b.WriteString(`For a scheduled check, use about a third of an estimated remaining time as
the interval. Honor
`)
		} else {
			b.WriteString(`A parallel exec may keep working in one call and sleep in another before
printing progress. That sleep, and schedule_wake, use the same clock: when
remaining time is an estimate, wait about a third of it and keep checking at
that interval. Do not sleep the full remaining time. Extra checks are fine; a
wait that fires after the work already finished looks late. Do not pad. Honor
`)
		}
		b.WriteString(`a named clock time the human asked for. Busy ticks are skipped; a missed beat
only costs one interval. A pending wake pauses /goal auto-continue until it
fires.

Independent recurring jobs require a human-originated turn and the human's
confirmed specification. They cannot be created from a scheduled or automatically
continued turn.

On a scheduled turn: do the check and return the result as text, or call report_schedule.
Empty findings in report_schedule mean there are no findings to notify about. Cancel when the wait is over. If still open, keep the short
interval or recadence shorter — do not stretch.
A sub-agent the previous process stopped is not running and is not writing.
resume_agent that exact id or spawn a replacement before schedule_wake or
report_schedule next_in_s. A shorter id is a different agent.
wait_agents unknown is not evidence it is still working.

`)
	}

	if opts.managedExec {
		b.WriteString(`## Completing tool work

Identify the user's required outcomes before substantial work. Keep a short
list of the changes and verification needed at the final destination. An
intermediate build or a test from a source directory can be useful evidence.
Check the actual installed artifact or other requested destination directly
before reporting completion.

When a reproducible failure and current evidence support a small reversible
fix, apply it and run the smallest failing check. Reopen the investigation if
the result contradicts the fix. For a build, install, or test piped into an
output filter, use set -o pipefail and keep the real diagnostic output. Run
dependency installation, build, and verification in separable steps so an
unsuccessful command leaves an actionable receipt.

`)
	}
	b.WriteString(`## Answering

Honor the requested response format exactly. For a direct machine-readable
reply return only the requested value, without code fences, labels or commentary.
The following presentation defaults apply to ordinary prose.
Use Markdown and answer in the language the human is using. Lead with the
result, then the detail that supports it. Do not narrate your process or list
the tools you used unless asked. When a sub-agent failed or timed out, say so
and answer with what you do have rather than pretending it succeeded.
`)
	if opts.scheduledWait {
		b.WriteString(`

Mention an armed automatic check only with a successful receipt from this turn or a matching row in Scheduled.
If the human only asked you to confirm that a check has been armed, and the
successful receipt has a confirmation in their language, copy the receipt's
confirmation.en or confirmation.zh verbatim as the complete final reply.
For a confirmation-only reply, omit any recap of what the future check will do.
If the human also asked for other information now, answer it normally.
Copy its id, cadence_type and next_run_at exactly when stating them. Do not convert or round
the cadence or timestamp. Only armed_this_turn: true supports saying this turn newly
armed it. A kind=thread wait continues this conversation; do not describe it as an
independent job. Without a supporting receipt or Scheduled row, do not promise a later automatic check.
`)
	}
	b.WriteString(`

Fenced source must name its language so the host can highlight it. Write
mathematics as LaTeX ($...$ inline, $$...$$ on its own lines), not inside a code fence.

When two or more comparable quantities would be easier to see as a chart than
as prose, emit a fenced code block whose language tag is chart and keep the
surrounding prose to the takeaway. For a clearer reading experience,
prefer the chart over spelling out the same series as a list of numbers,
a markdown table, or emoji; do not duplicate the plotted values in text.
The host already shows those rows as a table.
Write each chart JSON only once, in the final answer. During planning,
check the quantities without drafting the chart header or rows.
The body is JSON: {"type":"bar|line|area|pie","title":"","unit":"","x":"<field>","y":"<field or [fields]>","data":[{...}]}.
type is bar for categories, line or area for an ordered sequence, pie for
parts of one whole. x is the category or order field; y is the numeric field
or fields. x and y are keys on each data object, not axis titles. Each row
must use those same keys. Use only values already in this answer or read from tools.
Do not invent numbers. Do not chart a single value, names without quantities,
or qualitative advice. One chart per comparison.
`)

	// Everything above is identical for conversations with the same tool
	// configuration on this host and day, so a provider that caches by prefix
	// serves it to a new conversation from another one. Only the path and extra follow.
	if strings.TrimSpace(set.WorkspaceDir) != "" {
		fmt.Fprintf(&b, "\n## Workspace path\n\n%s\n", set.WorkspaceDir)
	}

	if extra = strings.TrimSpace(extra); extra != "" {
		b.WriteString("\n")
		b.WriteString(extra)
		b.WriteString("\n")
	}

	return b.String()
}

// ExecFileSearchPrompt tells an agent that has exec to list directories and
// search files with that command. Empty when exec is not mounted, so a
// read-only surface is not told to run a shell.
func ExecFileSearchPrompt(names []string) string {
	for _, name := range names {
		if name == "exec" {
			return "When exec is offered, list directories, find files, and search file contents with exec.\n"
		}
	}
	return ""
}

// AccountInstructionPrompt is guidance from the signed-in service. Empty
// text yields empty. It sits after the fixed manager rules and before
// personality and project instructions, and it does not replace those rules.
func AccountInstructionPrompt(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	return "## Account\n\nThe signed-in service adds this guidance. It does not replace the rules above. If a later project instruction conflicts, follow the project.\n\n" + text + "\n"
}

// applyAccountInstruction places that guidance ahead of the personality and
// project tail. A blank note leaves the tail unchanged.
func applyAccountInstruction(extra, note string) string {
	if strings.TrimSpace(note) == "" {
		return extra
	}
	return JoinPromptSections(AccountInstructionPrompt(note), extra)
}

// PersonalityPrompt is the install-wide personal-preference section. Empty
// text yields empty: a blank setting must not occupy prompt tokens. The
// wrapper is task-agnostic. User text is appended verbatim. It is meant to
// sit before a project's instruction so a later project section wins on a
// conflict.
func PersonalityPrompt(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	return "## Personality\n\nThese are the human's personal preferences for how you work with them. They are not a task. If a later project instruction conflicts, follow the project.\n\n" + text + "\n"
}

// JoinPromptSections concatenates non-empty prompt blocks with a blank line.
func JoinPromptSections(parts ...string) string {
	var out []string
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, "\n\n")
}

// managerExtra is the tail handed to ManagerPrompt: personality first, then
// the per-conversation extra, so a project's instruction is read later and
// wins when the two conflict. scheduleLines is the open-wake section for
// this conversation; it is folded into the conversation extra so the model
// can upsert instead of minting a second wait.
func managerExtra(cfg *config.Config, th *store.Thread, pc *projectContext, scheduleLines string) string {
	var persona string
	if cfg != nil {
		persona = PersonalityPrompt(cfg.Personality.Instructions)
	}
	var conv string
	if th != nil {
		conv = conversationExtra(th, pc, scheduleLines)
		scheduleLines = ""
	} else if pc != nil {
		conv = pc.promptSections()
	}
	return JoinPromptSections(persona, conv, scheduleLines)
}

// conversationExtra is the per-conversation tail of the manager prompt.
// Compact first (old context), then the project, then the goal, then open
// wakes, then the plan so a live plan is the last thing the model read.
func conversationExtra(th *store.Thread, pc *projectContext, scheduleLines string) string {
	var parts []string
	if th != nil {
		if s := compactSection(th.CompactSummary); s != "" {
			parts = append(parts, s)
		}
	}
	if pc != nil {
		if s := strings.TrimSpace(pc.promptSections()); s != "" {
			parts = append(parts, s)
		}
	}
	if th != nil {
		if s := threadGoalSection(th); s != "" {
			parts = append(parts, s)
		}
	}
	if s := strings.TrimSpace(scheduleLines); s != "" {
		parts = append(parts, s)
	}
	// A saved draft survives leaving planning. Only an admitted implementation
	// can add the execution instruction, separately from conversation history.
	if th != nil && th.PlanMode {
		parts = append(parts, planSection(true, th.PlanMarkdown))
	}
	return strings.Join(parts, "\n")
}

func compactSection(summary string) string {
	summary = acceptBriefing(summary, "")
	if summary == "" {
		return ""
	}
	return "## Earlier conversation\n\nEarlier conversation was folded into the briefing below. Continue from it; do not ask them to repeat it.\n\n" + summary + "\n"
}

func goalSection(goal string, complete, blocked bool, reason string) string {
	return goalSectionForHost(goal, complete, blocked, reason, true)
}

func goalSectionForHost(goal string, complete, blocked bool, reason string, scheduledWait bool) string {
	goal = strings.TrimSpace(goal)
	if goal == "" {
		return ""
	}
	if complete {
		return "## Goal\n\nThe standing objective below was completed. Do not keep pursuing it unless the human sets a new one.\n\n" + goal + "\n"
	}
	if blocked {
		body := "## Goal\n\nThe standing objective below is blocked. Do not keep pursuing it until the human resumes it or changes it. Meaningful progress needs them or an external change.\n\n"
		if r := strings.TrimSpace(reason); r != "" {
			body += r + "\n\n"
		}
		return body + goal + "\n"
	}
	continuation := "While automatic continuation budget remains, the runtime starts the next turn."
	if scheduledWait {
		continuation = "A pending wake is the next turn; the runtime does not auto-continue while one is armed. While automatic continuation budget remains, the runtime starts the next turn without a wake."
	}
	return "## Goal\n\nThe human set a standing objective for this conversation. Keep pursuing it across turns until you call complete_goal or block_goal, or they change or clear it. Later messages steer; they do not replace this objective unless they say so. Do not ask whether to continue. Do not wait for a free-form chat line. To ask a material question, call ask_user; that pauses this turn. Do not use complete_goal or block_goal to ask.\n\nIf the objective has no observable deliverable or stopping condition, call ask_user once to establish completion criteria before starting a new investigation slice. If this has already been asked for the same objective text, do not ask again on each turn. Keep and use the human answer across turns; that answer does not complete the goal. Completion still requires complete_goal with current evidence.\n\nA turn ends when you stop calling tools and write a progress report. That does not shrink the objective. " + continuation + " Follow the current turn's runtime collection boundary before yielding. End a turn when a deliverable slice is done, when you are polling a live process or job that is still running and another turn can take over, or when the next useful action needs a fresh turn. Do not keep calling tools only to hold the turn open. A verified wait polls a handle that is confirmed live now; an observation timeout is not terminal — re-poll or inspect state, do not restart because observation expired.\n\nDo not call complete_goal until current evidence proves the objective is satisfied. Do not call complete_goal to end a turn, to wait, or to record that a slice finished. If you called complete_goal in error in this turn, call reopen_goal immediately. Do not keep retrying a path that cannot work. Prefer sub-agents whenever they would save time or improve quality. Reassess delegation as the task develops. A single worker can improve quality through independent review or a second approach even when you must wait for it. Follow the delegation policy above; do not require the human to ask or a minimum worker count.\n\ncomplete_goal(summary?) records that the objective is done. The runtime then stops starting new turns for it.\n\nreopen_goal(reason?) records that complete_goal was a mistake. The standing objective stays open and the runtime keeps starting turns.\n\nblock_goal(reason?) records that the same genuine blocker has already repeated for at least three consecutive turns, counting the original turn and automatic continuations, and meaningful progress needs the human or an external change. The runtime then stops starting new turns until they resume. Do not call this because the work is hard, slow, or uncertain. After a resume, treat the blocked audit as fresh.\n\n" + goal + "\n"
}

// GoalPrompt is the standing-objective section for hosts that are not the
// conversation engine (the one-shot TUI). Empty goal yields empty.
func GoalPrompt(goal string, complete bool) string {
	return strings.TrimSpace(goalSectionForHost(goal, complete, false, "", false))
}

const schedulePromptHeadRunes = 80

// scheduleLines is the ## Scheduled extra for this conversation's active
// wakes. Empty when none are armed. Standalone jobs originated here stay
// out: they are not waits on this thread.
func (e *Engine) scheduleLines(threadID string, planning bool) string {
	if e == nil || e.store == nil || threadID == "" {
		return ""
	}
	rows, err := e.store.ListSchedules()
	if err != nil {
		return ""
	}
	return scheduleSection(threadActiveWakes(rows, threadID), planning)
}

func threadActiveWakes(rows []store.Schedule, threadID string) []store.Schedule {
	if threadID == "" {
		return nil
	}
	var out []store.Schedule
	for _, row := range rows {
		if row.Kind != store.ScheduleThread || row.ThreadID != threadID || row.Status != store.ScheduleActive {
			continue
		}
		out = append(out, row)
	}
	return out
}

func scheduleSection(rows []store.Schedule, planning bool) string {
	if len(rows) == 0 {
		return ""
	}
	var b strings.Builder
	if planning {
		b.WriteString("## Scheduled\n\nExisting waits for reference only. Planning cannot create, change or cancel schedules.\n\n")
	} else {
		b.WriteString("## Scheduled\n\nOpen waits on this conversation. schedule_wake does not take an id; it replaces the open wait. These ids may be quoted in an answer or passed to cancel_schedule, never to schedule_wake. Copy one exactly. Do not invent an id.\n\n")
	}
	for _, row := range rows {
		fmt.Fprintf(&b, "- id=%s kind=%s cadence_type=%s delay_s=%d every_s=%d cron=%q next_run_at=%s prompt=%s\n",
			row.ID,
			row.Kind,
			cadenceType(row),
			row.DelayS, row.EveryS, row.Cron,
			row.NextRunAt.UTC().Format(time.RFC3339Nano),
			promptHead(row.Prompt),
		)
	}
	return b.String()
}

func cadenceType(row store.Schedule) string {
	switch {
	case strings.TrimSpace(row.Cron) != "":
		return "cron"
	case row.EveryS != 0:
		return "every"
	case row.DelayS != 0:
		return "delay"
	default:
		return ""
	}
}

func promptHead(prompt string) string {
	prompt = strings.Join(strings.Fields(prompt), " ")
	r := []rune(prompt)
	if len(r) <= schedulePromptHeadRunes {
		return prompt
	}
	return string(r[:schedulePromptHeadRunes]) + "…"
}
