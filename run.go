// run.go — the manager run loops. Run is the one-shot convenience surface
// (single task string, SIGINT handling); RunWith is the surface a long-lived
// host uses: it takes a conversation, extra manager tools, and returns the
// resulting transcript so the next turn can continue where this one stopped.
package swarm

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
)

// RunConfig describes one manager run.
//
// Instruction is the manager's system prompt and Messages is the conversation
// to run it on — typically the whole prior transcript plus the new user
// message. That split is what makes multi-turn possible: Run (one-shot) puts
// the task in both, a chat host puts a stable prompt in Instruction and grows
// Messages turn by turn.
type RunConfig struct {
	// Instruction is the manager's system prompt. Required in practice; an
	// empty instruction means the model gets no system message.
	Instruction string

	// Messages is the conversation to run. When empty, Task is used to
	// synthesize a single user message.
	Messages []adk.Message

	// Task is a convenience alternative to Messages for one-shot runs.
	Task string

	// Model overrides the manager's chat model. When nil the registry's
	// ModelBuilder builds it as DefaultManagerID.
	Model model.BaseChatModel

	// ManagerTools are registered on the manager in addition to the five
	// lifecycle tools (spawn/send/wait/close/resume).
	ManagerTools []tool.BaseTool

	// FinalAnswerOnly runs one manager model round without executing tools.
	// The host can use settled receipts in Messages to request a visible answer.
	// An empty visible answer returns ErrEmptyFinalAnswer instead of success.
	FinalAnswerOnly bool

	// ManagerMiddlewares are appended after the swarm's own manager
	// middleware (history recorder + steering injector).
	ManagerMiddlewares []adk.ChatModelAgentMiddleware

	// ManagerForkContextFilter projects the conversation inherited by a
	// manager's fork_context tool call in this run. Treat the input messages
	// as immutable. The Registry retains its original transcript.
	ManagerForkContextFilter func([]adk.Message) []adk.Message

	// OrderManagerCommentary lets the event consumer finish admitting
	// prose before showing the same round's tool previews.
	OrderManagerCommentary bool

	// MaxIterations caps the manager's ReAct loop (<=0 keeps the default).
	MaxIterations int

	// CaptureReasoningRecoveryInput retains an independent, in-memory input
	// snapshot for a capped manager generation and joins its old runner before
	// returning. False skips recovery input copies and extra iterator waiting.
	CaptureReasoningRecoveryInput bool

	// RestoreWorkers are leftover sub-agents from a previous process, started
	// under their existing ids after the spawn hook is installed so the roster
	// comes back. Empty for a fresh turn.
	RestoreWorkers []RestoredWorker

	// FinishedWorkers are sub-agents that already completed in that previous
	// process. wait_agents / resume_agent still need to find them.
	FinishedWorkers []FinishedWorker
}

type managerForkContextFilterKey struct{}
type orderManagerCommentaryKey struct{}

// RunResult is what one manager run produced.
type RunResult struct {
	// Final is the manager's last answer (empty when the run failed before
	// producing one).
	Final string

	// Transcript is the manager's conversation as the model saw it, including
	// the leading system message, every tool call and tool result, and the
	// final assistant message. Feed it back as RunConfig.Messages (minus the
	// system message, which Instruction regenerates) to continue the session.
	Transcript []adk.Message
}

// Run is the one-shot surface: it wires the manager agent (five lifecycle
// tools + fork_context/steering middleware), runs every agent in streaming
// mode, converts Ctrl+C into context cancellation that cascades to every
// spawned agent, and drives ui with lifecycle + stream events. It blocks until
// the run ends and returns the manager's final answer.
//
// ui may be:
//   - nil                              (headless run)
//   - a Callback / func(Notification)  (CLI printing, tests)
//   - any UI implementation            (bubbletea TUI, web UI, logger…)
func (r *Registry) Run(ctx context.Context, task string, ui any) (string, error) {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	res, err := r.RunWith(ctx, RunConfig{Instruction: task, Task: task}, ui)
	return res.Final, err
}

// RunWithCallback is Run for plain function UIs.
func (r *Registry) RunWithCallback(ctx context.Context, task string, cb Callback) (string, error) {
	return r.Run(ctx, task, cb)
}

// RunWith runs the manager over cfg and returns its final answer together with
// the full transcript. Unlike Run it installs no signal handler — the caller
// owns ctx, which is what a server wants (one context per conversation turn,
// canceled on interrupt or client disconnect).
func (r *Registry) RunWith(ctx context.Context, cfg RunConfig, ui any) (RunResult, error) {
	u := asUI(ui)
	var cb Callback
	if u != nil {
		cb = u.OnNotify
	}
	res, err := r.exec(ctx, cfg, cb)
	if u != nil {
		u.OnDone(res.Final, err)
	}
	return res, err
}

func (r *Registry) exec(ctx context.Context, cfg RunConfig, cb Callback) (RunResult, error) {
	msgs := cfg.Messages
	if len(msgs) == 0 {
		if strings.TrimSpace(cfg.Task) == "" {
			return RunResult{}, fmt.Errorf("swarm: RunConfig needs Messages or Task")
		}
		msgs = []adk.Message{schema.UserMessage(cfg.Task)}
	}

	managerModel := cfg.Model
	if managerModel == nil {
		builder := r.WorkerConfiguration().ModelBuilder
		if builder == nil {
			return RunResult{}, fmt.Errorf("swarm: ModelBuilder is required")
		}
		managerModel = builder(DefaultManagerID, DefaultManagerID)
	}

	// The sink is how worker goroutines reach the UI; install it before the
	// manager can spawn anything and restore it on the way out.
	prevSink := r.setSink(cb)
	defer r.setSink(prevSink)

	r.resetHistory()
	ctx = context.WithValue(ctx, managerForkContextFilterKey{}, cfg.ManagerForkContextFilter)
	ctx = context.WithValue(ctx, orderManagerCommentaryKey{}, cfg.OrderManagerCommentary)

	opts := []ManagerOption{WithInstruction(cfg.Instruction)}
	if len(cfg.ManagerTools) > 0 {
		opts = append(opts, WithManagerTool(cfg.ManagerTools...))
	}
	if len(cfg.ManagerMiddlewares) > 0 {
		opts = append(opts, WithManagerHandler(cfg.ManagerMiddlewares...))
	}
	n := cfg.MaxIterations
	if n <= 0 {
		n = r.ManagerMaxIterations
	}
	if n > 0 {
		opts = append(opts, WithMaxIterations(n))
	}

	acc := &streamAcc{reg: r, agentID: DefaultManagerID, role: DefaultManagerID}
	if cfg.FinalAnswerOnly {
		managerModel = finalAnswerModel{managerModel}
		opts = append(opts, WithMaxIterations(1))
	}
	managerModel = &generationModel{BaseChatModel: managerModel, acc: acc, captureRecoveryInput: cfg.CaptureReasoningRecoveryInput}
	manager := r.ManagerConfig(DefaultManagerID, "swarm manager", managerModel, opts...)
	if cfg.FinalAnswerOnly {
		manager.ToolsConfig = adk.ToolsConfig{}
	}
	mgr, err := adk.NewChatModelAgent(ctx, manager)
	if err != nil {
		return RunResult{}, err
	}

	// spawn/finish notifications ride the Spawn/SpawnForked hook points, so a
	// worker appears in the UI the moment the manager asks for it.
	baseSpawn, baseFinish := r.setHooks(
		func(role, agentID, instruction string) {
			r.emitSpawned(role, agentID, instruction)
		},
		func(role, agentID, result string, err error, identity AgentIdentity) {
			r.emitFinished(role, agentID, result, err, identity)
		},
	)
	defer r.setHooks(baseSpawn, baseFinish)

	if err := r.applyRunWorkers(ctx, cfg); err != nil {
		return RunResult{}, err
	}

	// The manager runs in STREAMING mode too: no blocking generation that can
	// hit a gateway idle timeout on a long answer. In streaming mode eino
	// delivers each assistant message ONLY as a MessageStream, so the final
	// answer is the last stream that ended without tool calls.
	final := ""
	var recoveryCap *ReasoningOutputLimit
	iter := adk.NewRunner(ctx, adk.RunnerConfig{Agent: mgr, EnableStreaming: true}).Run(ctx, msgs)
	for {
		ev, ok := iter.Next()
		if !ok {
			break
		}
		if ev == nil {
			continue
		}
		if ev.Err != nil {
			acc.interruptPending(ev.Err)
			if recoveryCap != nil {
				continue
			}
			return RunResult{Final: final, Transcript: r.historySnapshot()}, ev.Err
		}
		o := ev.Output
		if o == nil || o.MessageOutput == nil {
			continue
		}
		if o.MessageOutput.IsStreaming && o.MessageOutput.MessageStream != nil {
			answer, calls, drainErr := acc.drain(o.MessageOutput.MessageStream)
			if drainErr != nil {
				var capped *ReasoningOutputLimit
				if cfg.CaptureReasoningRecoveryInput && errors.As(drainErr, &capped) {
					// UI EOF precedes the asynchronous AfterModel history write.
					// The reasoning-only generation has no tool batch to execute;
					// drain this iterator before another run can reset its history.
					if recoveryCap == nil {
						recoveryCap = capped
					}
					continue
				}
				return RunResult{Final: final, Transcript: r.historySnapshot()}, drainErr
			}
			if len(calls) == 0 && strings.TrimSpace(answer) != "" {
				final = answer
			}
			continue
		}
		r.emitComplete(DefaultManagerID, DefaultManagerID, ev)
		if msg := o.MessageOutput.Message; msg != nil &&
			msg.Role == schema.Assistant && len(msg.ToolCalls) == 0 &&
			strings.TrimSpace(msg.Content) != "" {
			final = msg.Content
		}
	}
	if ctx.Err() != nil {
		acc.interruptPending(ctx.Err())
	}
	if recoveryCap != nil {
		return RunResult{Final: final, Transcript: r.historySnapshot()}, recoveryCap
	}
	if cfg.FinalAnswerOnly && strings.TrimSpace(final) == "" {
		return RunResult{Final: final, Transcript: r.historySnapshot()}, ErrEmptyFinalAnswer
	}
	return RunResult{Final: final, Transcript: r.historySnapshot()}, nil
}

func (r *Registry) resetHistory() {
	r.mu.Lock()
	r.hist = nil
	r.mu.Unlock()
}

// setHooks swaps the spawn/finish hooks atomically and returns the previous
// pair, so exec can restore them with a single deferred call.
func (r *Registry) setHooks(spawn func(role, agentID, instruction string),
	finish func(role, agentID, result string, err error, identity AgentIdentity),
) (func(role, agentID, instruction string), func(role, agentID, result string, err error, identity AgentIdentity)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ps, pf := r.spawnHook, r.finishHook
	if spawn == nil {
		spawn = r.emitSpawned
	}
	if finish == nil {
		finish = r.emitFinished
	}
	r.spawnHook, r.finishHook = spawn, finish
	return ps, pf
}

// ErrEmptyFinalAnswer is returned when FinalAnswerOnly finishes without
// visible assistant text. Tool calls are not executed on that path, so an
// empty result must not look like a successful completion to the host.
var ErrEmptyFinalAnswer = errors.New("the model finished without returning a visible answer")

// Final answer recovery must forbid both implicit and explicitly bound tools
// on the model request, even when the provider's defaults offer tools.
type finalAnswerModel struct{ model.BaseChatModel }

func (m finalAnswerModel) Generate(ctx context.Context, messages []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	return m.BaseChatModel.Generate(ctx, messages, append(opts, model.WithTools(nil), model.WithToolChoice(schema.ToolChoiceForbidden))...)
}

func (m finalAnswerModel) Stream(ctx context.Context, messages []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	return m.BaseChatModel.Stream(ctx, messages, append(opts, model.WithTools(nil), model.WithToolChoice(schema.ToolChoiceForbidden))...)
}
