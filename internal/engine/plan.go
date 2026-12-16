package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/memory"
	"github.com/LubyRuffy/eino-swarm/internal/slash"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/LubyRuffy/eino-swarm/internal/tools"
	"github.com/cloudwego/eino/components/tool"
)

// Plan event kinds. Same stability rule as goal: the UI and Trace match on
// these strings, so renaming one is a protocol change.
const (
	KindPlan            = "plan"
	KindPlanUpdated     = "plan_updated"
	KindPlanImplemented = store.KindPlanImplemented
	KindPlanCancelled   = "plan_cancelled"
)

// ToolProposePlan is the manager-only tool that writes the conversation's
// plan file. Renaming it is a protocol change.
const ToolProposePlan = "propose_plan"

// PlanMaxRunes bounds a published plan, including a client approval snapshot.
const PlanMaxRunes = 100_000

// A plan can become an execution instruction. Shortening it can discard
// conditions at the end, so the editor and proposer must retry explicitly.
var ErrPlanTooLong = fmt.Errorf("plan exceeds %d characters. Shorten it before saving or approving it", PlanMaxRunes)

// PreparePlanMarkdown validates the entire body before publishing a draft or
// approving one persisted by a previous version.
func PreparePlanMarkdown(markdown string) (string, error) {
	markdown = strings.TrimSpace(markdown)
	if markdown == "" {
		return "", fmt.Errorf("engine: no plan content")
	}
	if utf8.RuneCountInString(markdown) > PlanMaxRunes {
		return "", ErrPlanTooLong
	}
	return markdown, nil
}

const planImplementedNotice = "The human accepted the plan. Execute it."

func (rt *runtime) recordingPlanImplement() bool {
	if rt == nil {
		return false
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.planImplement
}

// PlanImplementText is the user message injected when a plan is accepted.
// Generic on purpose: a sample task leaking in here would become the product's
// execution protocol.
func PlanImplementText() string {
	return "The human accepted the plan. Execute it. The plan is in your prompt. Implementation tools are mounted."
}

func (e *Engine) threadPlanFile(threadID string) string {
	if e == nil || e.cfg == nil {
		return ""
	}
	return e.cfg.ThreadPlanFile(threadID)
}

func (e *Engine) writePlanFile(threadID, markdown string) error {
	path := e.threadPlanFile(threadID)
	if path == "" {
		return fmt.Errorf("engine: no plan path")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(markdown), 0o600)
}

// applySlashPlan intercepts `/plan` the way `/goal` is intercepted: it is
// never a chat line. A live turn cannot switch tool tables, so it is rejected.
func (e *Engine) applySlashPlan(threadID string, in *UserInput) (turn *store.Turn, done bool, err error) {
	if in == nil || in.ContinueGoal || in.ImplementPlan || in.ContinueSchedule {
		return nil, false, nil
	}
	arg, ok := slash.Lookup(in.Text, "plan")
	if !ok {
		return nil, false, nil
	}
	if e.Status(threadID).Running {
		return nil, false, ErrBusy
	}
	if err := e.SetPlanMode(threadID, true); err != nil {
		return nil, false, err
	}
	if strings.TrimSpace(arg) == "" {
		return nil, true, nil
	}
	in.Text = arg
	return nil, false, nil
}

// SetPlanMode enters or leaves planning. Entering while a turn is running is
// ErrBusy: the tool table for that turn is already built. Entering pauses an
// open standing objective. Leaving does not start a turn.
func (e *Engine) SetPlanMode(id string, on bool) error {
	done, err := e.beginAdmission()
	if err != nil {
		return err
	}
	defer done()
	rt := e.runtimeFor(id)
	rt.mu.Lock()
	busy := rt.running
	rt.mu.Unlock()
	if busy {
		return ErrBusy
	}
	rt.planStateMu.Lock()
	defer rt.planStateMu.Unlock()
	// Match project moves and generation observers. Tool preparation stays
	// outside these locks, while its claim and the mode write are serialized.
	e.generations.Lock()
	defer e.generations.Unlock()
	rt.mu.Lock()
	defer rt.mu.Unlock()
	th, err := e.store.GetThread(id)
	if err != nil {
		return err
	}
	if rt.running {
		return ErrBusy
	}
	if th.PlanMode == on {
		return nil
	}
	if err := e.store.UpdateThread(id, map[string]any{"plan_mode": on}); err != nil {
		return err
	}
	if on {
		e.pauseOpenGoalOnInterrupt(id)
		e.record(store.Event{
			ThreadID: id, TurnID: e.lastTurnID(id),
			Kind: KindPlan, AgentID: swarm.DefaultManagerID,
			Text: "planning",
		})
		return nil
	}
	e.record(store.Event{
		ThreadID: id, TurnID: e.lastTurnID(id),
		Kind: KindPlanCancelled, AgentID: swarm.DefaultManagerID,
		Text: "left planning",
	})
	return nil
}

// SavePlanMarkdown stores a human edit of the plan. File is the on-disk copy;
// the thread column is what GET returns.
func (e *Engine) SavePlanMarkdown(id, markdown string) error {
	return e.SavePlanMarkdownIfCurrent(id, markdown, nil)
}

// SavePlanMarkdownIfCurrent compares the edit's original draft under the
// same lock as proposals, other editors and approval. An empty original
// means the editor opened without a draft. Only legacy edits omit it.
func (e *Engine) SavePlanMarkdownIfCurrent(id, markdown string, original *string) error {
	rt := e.runtimeFor(id)
	rt.planStateMu.Lock()
	defer rt.planStateMu.Unlock()
	th, err := e.store.GetThread(id)
	if err != nil {
		return err
	}
	if original != nil && (!th.PlanMode || th.PlanMarkdown != *original) {
		return store.ErrPlanChanged
	}
	if !th.PlanMode {
		return fmt.Errorf("engine: the conversation is not planning")
	}
	markdown, err = PreparePlanMarkdown(markdown)
	if err != nil {
		return err
	}
	return e.publishPlanLocked(id, markdown)
}

// The caller holds planStateMu from the comparison through publication.
func (e *Engine) publishPlanLocked(id, markdown string) error {
	if err := e.writePlanFile(id, markdown); err != nil {
		return err
	}
	if err := e.store.UpdateThread(id, map[string]any{"plan_markdown": markdown}); err != nil {
		return err
	}
	e.record(store.Event{
		ThreadID: id, TurnID: e.lastTurnID(id),
		Kind: KindPlanUpdated, AgentID: swarm.DefaultManagerID,
		Text: markdown,
	})
	return nil
}

// Bind proposals to the manager prompt. A manager may revise its own
// successful drafts, but a delayed call must not discard an intervening edit.
// The captured draft is also protected by planStateMu for parallel calls.
func (rt *runtime) planProposer(original string) func(string) (string, error) {
	return func(markdown string) (string, error) {
		markdown, err := PreparePlanMarkdown(markdown)
		if err != nil {
			return askToolFailure("%s", err.Error()), nil
		}
		rt.planStateMu.Lock()
		defer rt.planStateMu.Unlock()
		th, err := rt.engine.store.GetThread(rt.threadID)
		if err != nil {
			return askToolFailure("%s", err.Error()), nil
		}
		if !th.PlanMode {
			return askToolFailure("the conversation is not planning"), nil
		}
		if th.PlanMarkdown != original {
			return `{"ok":false,"code":"plan_changed","error":"The saved plan changed while you were drafting. Your proposal was not saved. Leave the current draft intact and report the conflict. Do not retry in this turn."}`, nil
		}
		if err := rt.engine.publishPlanLocked(rt.threadID, markdown); err != nil {
			return askToolFailure("%s", err.Error()), nil
		}
		original = markdown
		return `{"ok":true}`, nil
	}
}

// ImplementPlan leaves planning and starts an execute turn with the current
// plan in the manager prompt. It does not resume a paused /goal.
func (e *Engine) ImplementPlan(id string) (*store.Turn, error) {
	return e.ImplementPlanIfCurrent(id, nil)
}

// ImplementPlanIfCurrent binds a reviewed draft to the same bytes at
// preparation and durable turn admission. A nil expectation explicitly
// selects the current saved plan, as in ImplementPlan.
func (e *Engine) ImplementPlanIfCurrent(id string, reviewed *string) (*store.Turn, error) {
	th, err := e.store.GetThread(id)
	if err != nil {
		return nil, err
	}
	if reviewed != nil && (!th.PlanMode || th.PlanMarkdown != *reviewed) {
		return nil, store.ErrPlanChanged
	}
	if e.Status(id).Running {
		return nil, ErrBusy
	}
	if !th.PlanMode {
		return nil, fmt.Errorf("engine: the conversation is not planning")
	}
	// Only the thread row is published to the plan editor. The file can
	// contain a pending or failed save that the user has never seen.
	markdown, err := PreparePlanMarkdown(th.PlanMarkdown)
	if err != nil {
		return nil, err
	}
	return e.StartTurnInput(id, UserInput{
		Text: PlanImplementText(), ImplementPlan: true,
		planImplementation: &store.PlanImplementation{ExpectedMarkdown: th.PlanMarkdown, Markdown: markdown},
	})
}

func dropPlanMutatingManagerTools(ts []tool.BaseTool) []tool.BaseTool {
	drop := map[string]bool{
		memory.ToolMemory:      true,
		memory.ToolSkillManage: true,
	}
	for _, name := range tools.MutatingCatalogNames() {
		drop[name] = true
	}
	var out []tool.BaseTool
	for _, t := range ts {
		if t == nil {
			continue
		}
		info, err := t.Info(context.Background())
		if err != nil || info == nil || drop[info.Name] {
			continue
		}
		out = append(out, t)
	}
	return out
}

// PlanPrompt is the planning section for hosts that are not the conversation
// engine (the one-shot TUI). Outside planning, pass only a draft explicitly
// approved for this run. A saved draft alone is not authorization.
func PlanPrompt(mode bool, markdown string) string {
	return strings.TrimSpace(planSection(mode, markdown))
}

func planSection(mode bool, markdown string) string {
	markdown = strings.TrimSpace(markdown)
	if !mode && markdown == "" {
		return ""
	}
	if mode {
		body := "## Plan\n\nYou are planning. Implementation tools (write, edit, exec, and similar) are not mounted. Explore with read and search, ask material tradeoffs with ask_user, then call propose_plan with a complete markdown plan. Do not start the work. Revise by calling propose_plan again.\n"
		if markdown != "" {
			body += "\nThe current draft:\n\n" + markdown + "\n"
		}
		return body
	}
	return "## Plan\n\nThe human accepted the plan below. Execute it. Implementation tools are mounted.\n\n" + markdown + "\n"
}
