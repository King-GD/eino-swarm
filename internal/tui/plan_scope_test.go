package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/tools"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
)

// The terminal has no durable admission record. Only the local Implement
// action may attach the accepted draft, even when model installation fails.
func TestTerminalLeavesTheDraftWithoutAuthorizingTheNextTask(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	const draft = "Save the pending catalog."
	p := NewPlanState(nil, &tools.Set{}, "", nil)
	p.SetOn(true)
	if err := p.SetMarkdown(draft); err != nil {
		t.Fatal(err)
	}
	out := make(chan notificationMsg, 32)
	prompts := make(chan string, 1)
	m := newModel(nil)
	m.interactive = true
	m.prompts = prompts
	m.plan = p
	run := 0
	install := 0
	sw := &Switcher{Rebuild: func(model, effort string) error {
		install++
		if install == 5 {
			return errors.New("unavailable")
		}
		return nil
	}}
	done := make(chan struct{})
	go func() {
		defer close(done)
		pumpSession(ctx, Session{Plan: p, Interactive: true, Switcher: sw}, func(ctx context.Context, cfg swarm.RunConfig, emit func(swarm.Notification)) (swarm.RunResult, error) {
			run++
			approved := strings.Contains(cfg.Instruction, "accepted the plan")
			shown := strings.Contains(cfg.Instruction, draft)
			if approved != (run == 2) || shown != (run == 2) {
				t.Errorf("turn %d approved=%v saved=%v", run, approved, shown)
			}
			if len(cfg.Messages) == 0 {
				return swarm.RunResult{Transcript: []*schema.Message{schema.UserMessage(cfg.Task)}}, nil
			}
			cues := 0
			for _, message := range cfg.Messages {
				if message.Role == schema.User && message.Content == engine.PlanImplementText() {
					cues++
				}
			}
			if want := []int{0, 1, 0, 1, 2}[run-1]; cues != want {
				t.Errorf("turn %d contains %d user approvals, expected %d", run, cues, want)
			}
			return swarm.RunResult{Transcript: cfg.Messages}, nil
		}, out, prompts)
	}()
	m.submitPlan("leave")
	for _, input := range []string{"Which entries are open?", "/implement", "Check the count.", engine.PlanImplementText(), "/implement", engine.PlanImplementText()} {
		if input == "/implement" {
			m.submitPlan("")
		}
		m.input = input
		cmd := m.submit()
		if cmd == nil {
			t.Fatalf("did not submit %q", input)
		}
		cmd()
		waitIdle(t, out)
		m.busy = false
	}
	cancel()
	<-done
	if run != 5 || install != 6 || p.Markdown() != draft {
		t.Fatalf("bad requests %d/%d", run, install)
	}
}

type terminalApprovalModel struct{ inputs chan []*schema.Message }

func (m *terminalApprovalModel) Generate(_ context.Context, input []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	m.inputs <- input
	return schema.AssistantMessage("Recorded.", nil), nil
}

func (m *terminalApprovalModel) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	msg, err := m.Generate(ctx, input, opts...)
	return schema.StreamReaderFromArray([]*schema.Message{msg}), err
}

// Exercise the real registry because a synthetic first task and later
// transcript history take different paths to the model.
func TestTerminalDoesNotReplayAnApprovalAfterTheApprovedRun(t *testing.T) {
	reg := swarm.NewRegistry()
	defer reg.Close()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	defer func() { cancel(); <-done }()
	observed := make(chan []*schema.Message, 8)
	reg.ModelBuilder = func(role, id string) model.BaseChatModel { return &terminalApprovalModel{inputs: observed} }
	plan := NewPlanState(nil, &tools.Set{}, "", nil)
	prompts := make(chan string, 1)
	out := make(chan notificationMsg, 64)
	go func() {
		defer close(done)
		pumpSession(ctx, Session{Plan: plan, Interactive: true, Registry: reg}, nil, out, prompts)
	}()
	const draft = "# Approved action\nCheck the saved work."
	plan.SetOn(true)
	if err := plan.SetMarkdown(draft); err != nil || !plan.approve() {
		t.Fatal("missing approval", err)
	}
	for i, request := range []string{engine.PlanImplementText(), "Inspect current entries.", engine.PlanImplementText(), "Review the last result."} {
		prompts <- request
		waitIdle(t, out)
		select {
		case actual := <-observed:
			cues, answers := 0, 0
			for _, msg := range actual {
				if msg.Role == schema.User && msg.Content == engine.PlanImplementText() {
					cues++
				}
				if msg.Role == schema.Assistant && msg.Content == "Recorded." {
					answers++
				}
			}
			if len(actual) == 0 || strings.Contains(actual[0].Content, draft) != (i == 0) || answers != i || cues != []int{1, 0, 1, 1}[i] {
				t.Errorf("run %d: approvals=%d answers=%d", i+1, cues, answers)
			}
		default:
			t.Fatal("no actual model request")
		}
	}
}

type planningModel struct{ observations chan []string }

func (p *planningModel) Generate(_ context.Context, _ []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	var names []string
	for _, info := range model.GetCommonOptions(nil, opts...).Tools {
		names = append(names, info.Name)
	}
	p.observations <- names
	return schema.AssistantMessage("Observed.", nil), nil
}

func (p *planningModel) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	msg, _ := p.Generate(ctx, input, opts...)
	return schema.StreamReaderFromArray([]*schema.Message{msg}), nil
}

// A planning manager must not recover the write capability by asking a worker.
// Reuse the role across execution, planning, then execution again. Check what
// actually reaches the worker model, including the resume path.
func TestTerminalPlanningRestrictsDelegatedToolsAtModelInput(t *testing.T) {
	set, err := tools.Build(t.Context(), config.Default(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	reg := swarm.NewRegistry()
	defer reg.Close()
	observed := make(chan []string, 12)
	reg.ModelBuilder = func(role, id string) model.BaseChatModel { return &planningModel{observations: observed} }
	reg.SubAgentTools = set.Tools
	p := NewPlanState(nil, set, "", nil)
	for i, on := range []bool{false, true, true, false} {
		p.SetOn(on)
		cfg := sessionConfig(Session{Registry: reg, Plan: p}, "Check the catalog.", nil)
		if tuiToolNamed(cfg.ManagerTools, "write") == on || !tuiToolNamed(cfg.ManagerTools, "read") {
			t.Fatalf("wrong manager turn %d", i)
		}
		var spawn tool.InvokableTool
		for _, tl := range reg.Tools() {
			info, _ := tl.Info(t.Context())
			if info.Name == "spawn_agent" {
				spawn = tl.(tool.InvokableTool)
			}
		}
		args := `{"role":"inspector","task":"Inspect the catalog."}`
		if i >= 2 {
			args = `{"role":"audit","task":"Inspect the timeline."}`
		}
		reply, err := spawn.InvokableRun(t.Context(), args)
		if err != nil || !strings.Contains(reply, "agent_id") {
			t.Fatalf("%v %s", err, reply)
		}
		if err := reg.Wait(t.Context(), 5*time.Second); err != nil {
			t.Fatal(err)
		}
		var names []string
		select {
		case names = <-observed:
		case <-time.After(2 * time.Second):
			t.Fatalf("no worker request on turn %d", i)
		}
		present := map[string]bool{}
		for _, n := range names {
			present[n] = true
		}
		if !present["read"] || present["write"] == on || present["edit"] == on || present["exec"] == on || present[engine.ToolProposePlan] {
			t.Errorf("worker turn %d planning=%t, tools=%v", i, on, names)
		}
	}
}

func TestTerminalCannotCarryAnUnsentApproval(t *testing.T) {
	m := newModel(nil)
	p := NewPlanState(nil, nil, "", nil)
	m.plan = p
	m.prompts = make(chan string, 1)
	for _, plan := range []*PlanState{nil, p} {
		m.plan = plan
		if m.submitImplement() != nil {
			t.Fatal("submitted an empty plan")
		}
	}
	p.SetOn(true)
	if err := p.SetMarkdown("Only this draft."); err != nil {
		t.Fatal(err)
	}
	m.busy = true
	if m.submitImplement() != nil || !p.On() {
		t.Fatal("busy changed planning")
	}
	if !p.approve() {
		t.Fatal("could not submit")
	}
	if err := p.SetMarkdown("Later draft."); err != nil {
		t.Fatal(err)
	}
	if p.takeApproval() != "Only this draft." || p.takeApproval() != "" {
		t.Fatal("implementation snapshot changed or was reusable")
	}
	p.SetOn(true)
	if !p.approve() {
		t.Fatal("could not resubmit")
	}
	p.SetOn(false)
	if p.takeApproval() != "" {
		t.Fatal("leaving granted approval")
	}
	if ts, pre := p.WorkerSurface(); len(ts) != 0 || pre != "" {
		t.Fatal("invented a workspace")
	}
	if (*PlanState)(nil).Instruction() != "" {
		t.Fatal("unexpected instruction")
	}
}

// A command followed by qualifications cannot silently discard those
// qualifications. Leaving planning also revokes the current plan action.
func TestTerminalRequiresUnqualifiedApprovalForAnOpenDraft(t *testing.T) {
	for _, tc := range []struct {
		input string
		open  bool
	}{{"/implement later", true}, {"/implement --dry-run", true}, {"/implement.more", true}, {"/implement", false}} {
		t.Run(tc.input, func(t *testing.T) {
			m := newModel(nil)
			m.plan = NewPlanState(nil, nil, "", nil)
			m.prompts = make(chan string, 1)
			m.plan.SetOn(true)
			if err := m.plan.SetMarkdown("A proposed change."); err != nil {
				t.Fatal(err)
			}
			if !tc.open {
				m.plan.SetOn(false)
			}
			m.input = tc.input
			if m.submit() != nil || m.busy || m.plan.On() != tc.open || m.plan.takeApproval() != "" {
				t.Fatal("converted an ambiguous or stale command into implementation")
			}
		})
	}
}
