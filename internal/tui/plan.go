package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/memory"
	"github.com/LubyRuffy/eino-swarm/internal/tools"
	"github.com/cloudwego/eino/components/tool"
)

const tuiPlanThread = "tui"

// PlanState is the terminal session's planning flag and PLAN.md. The app
// keeps those on the conversation; this shell has no store.
type PlanState struct {
	mu        sync.Mutex
	on        bool
	markdown  string
	approved  string // one submitted /implement, consumed before model installation
	path      string
	cfg       *config.Config
	toolset   *tools.Set
	extraBase string
	goalExtra string
	goalTools []tool.BaseTool
	goalHold  bool
	waitAsk   func(context.Context, []engine.AskQuestion) (engine.AskAnswers, error)
}

func NewPlanState(cfg *config.Config, set *tools.Set, extra string, waitAsk func(context.Context, []engine.AskQuestion) (engine.AskAnswers, error)) *PlanState {
	path := ""
	if cfg != nil {
		path = cfg.ThreadPlanFile(tuiPlanThread)
	}
	return &PlanState{
		cfg:       cfg,
		toolset:   set,
		extraBase: extra,
		path:      path,
		waitAsk:   waitAsk,
	}
}

func (p *PlanState) On() bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.on
}

func (p *PlanState) GoalHeld() bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.goalHold
}

func (p *PlanState) Markdown() string {
	if p == nil {
		return ""
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.markdown
}

func (p *PlanState) SetGoal(extra string, tools []tool.BaseTool) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.goalExtra = extra
	p.goalTools = tools
}

func (p *PlanState) SetOn(on bool) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.on = on
	p.approved = ""
	if on {
		p.goalHold = true
	}
}

// approve snapshots the exact draft for the next submitted turn. Leaving
// planning through SetOn(false) never takes this path.
func (p *PlanState) approve() bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.on || p.markdown == "" {
		return false
	}
	p.on = false
	p.approved = p.markdown
	return true
}

func (p *PlanState) takeApproval() string {
	if p == nil {
		return ""
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	md := p.approved
	p.approved = ""
	return md
}

func (p *PlanState) SetMarkdown(markdown string) error {
	return p.saveMarkdown(markdown, false)
}

func (p *PlanState) saveMarkdown(markdown string, fromTool bool) error {
	if p == nil {
		return nil
	}
	markdown, err := engine.PreparePlanMarkdown(markdown)
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if fromTool && !p.on {
		return errors.New("the conversation is not planning")
	}
	if p.path != "" {
		if err := os.MkdirAll(filepath.Dir(p.path), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(p.path, []byte(markdown), 0o600); err != nil {
			return err
		}
	}
	p.markdown = markdown
	return nil
}

func (p *PlanState) ManagerTools() []tool.BaseTool {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	set := p.toolset
	if p.on {
		set = tools.ExploreOnly(set)
	}
	var ts []tool.BaseTool
	if set != nil {
		ts = append(ts, set.Tools...)
	}
	if p.on {
		ts = dropPlanMutating(ts)
		ts = append(ts, engine.ProposePlanTool(func(md string) (string, error) {
			if err := p.saveMarkdown(md, true); err != nil {
				return "", err
			}
			return `{"ok":true}`, nil
		}))
	} else if !p.goalHold {
		ts = append(ts, p.goalTools...)
	}
	ts = append(ts, engine.AskUserTool(p.waitAsk))
	return ts
}

// WorkerSurface keeps the terminal's delegated workspace tools and search
// instructions in the same mode as its manager. No plan or goal tools here.
func (p *PlanState) WorkerSurface() ([]tool.BaseTool, string) {
	set := p.toolset
	if set == nil {
		return nil, ""
	}
	if p.On() {
		set = tools.ExploreOnly(set)
	}
	return set.Tools, engine.JoinPromptSections(engine.WorkerEnvironmentPrompt(set.WorkspaceDir), engine.ExecFileSearchPrompt(set.Names))
}

func (p *PlanState) Instruction() string {
	return p.instruction("")
}

func (p *PlanState) instruction(approved string) string {
	if p == nil {
		return ""
	}
	p.mu.Lock()
	on, md, extra, goal, set := p.on, p.markdown, p.extraBase, p.goalExtra, p.toolset
	if p.goalHold {
		goal = ""
	}
	p.mu.Unlock()
	if on {
		set = tools.ExploreOnly(set)
	} else {
		md = approved
	}
	joined := engine.JoinPromptSections(extra, goal, engine.PlanPrompt(on, md))
	return engine.TerminalManagerPrompt(set, joined)
}

func dropPlanMutating(ts []tool.BaseTool) []tool.BaseTool {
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
