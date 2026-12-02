package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/mcpclient"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/slash"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/LubyRuffy/eino-swarm/internal/tools"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
)

// runtime is one conversation's live state. At most one turn runs at a time:
// a second request either steers the running turn or is rejected, which is
// what keeps the transcript linear and the sub-agent set attributable.
type runtime struct {
	engine    *Engine
	threadID  string
	responses provider.ResponsesContinuation

	// Move and explicit goal resume must agree on ownership across the
	// preflight, durable resume receipt and successor admission.
	projectMoveMu   sync.Mutex
	mu              sync.Mutex
	reg             *swarm.Registry
	cancel          context.CancelFunc
	turnID          string
	graphReplayMode string
	startedAt       time.Time
	running         bool
	idle            chan struct{} // closed when the current turn finishes

	wakePolicyCheck wakePolicyCheck
	// Nonempty only during read-only admission, so a new steer can supersede
	// its old candidate without interrupting any already executed manager tool.
	answerCancel context.CancelFunc
	// continueCh is set only while the manager is paused at its tool-round
	// cap. true extends the run; false (or interrupt) ends it. Buffered so
	// Interrupt cannot block on a receiver that has not reached the select.
	continueCh      chan bool
	collectionPause *workerCollectionPause
	// ask is set only while ask_user is blocked waiting for the human.
	ask                *pendingAsk
	askStash           *askReply
	askStashCallID     string
	askCompletedCallID string
	// planImplement is this turn executing an accepted plan. The transcript
	// records plan_implemented, not a human user_message.
	planImplement bool
	// failureRetry continues one failed turn from its stored context. The
	// run records failure_continued instead of another user message.
	failureRetry bool
	// abandoned is set when the process is dying. The in-memory run stops,
	// but the turn stays running in the database so the next start continues
	// it. Distinct from interrupt(), which is a user stop.
	abandoned        bool
	restartAskCallID string
	restartCap       *restartCheckpoint
	acceptedAsk      *restartAskAnswer
	acceptedContinue *bool
	userStopped      bool
	finishGate       chan struct{}
	// leftover workers from a crashed process, consumed by the first RunWith.
	restore []swarm.RestoredWorker
	planted []swarm.FinishedWorker
	// parked is a swarm left running across /goal sessions or scheduled
	// wakes so in-flight sub-agents survive the manager's turn boundary.
	parked *swarm.Registry
	// MCP admission is tied to the same Registry across live and parked work.
	mcpRegistry      *swarm.Registry
	mcpExecution     *mcpclient.Execution
	workerAccounting *workerAccounting
	imageCallID      string // owned by the current turn; guarded by mu
	imageOnly        bool
}

// release marks the runtime idle. It runs before the turn's terminal event is
// published, because a client that reacts to that event by sending the next
// message must not be told the conversation is still busy. Calling it twice
// for the same turn is harmless. A follow-up or leftover steer that already
// occupied this runtime is left alone: wiping it would cancel the next turn
// from the previous run's defer.
func (rt *runtime) release(cancel context.CancelFunc, idle chan struct{}, turnID string) {
	if cancel != nil {
		cancel()
	}
	rt.mu.Lock()
	if rt.turnID != turnID {
		rt.mu.Unlock()
		return
	}
	wasRunning := rt.running
	rt.running = false
	rt.cancel = nil
	rt.reg = nil
	rt.imageCallID = ""
	rt.imageOnly = false
	if rt.parked == nil {
		rt.workerAccounting = nil
		rt.mcpRegistry, rt.mcpExecution = nil, nil
	}
	rt.mu.Unlock()
	if wasRunning {
		close(idle)
	}
}

func newRuntime(e *Engine, threadID string) *runtime {
	idle := make(chan struct{})
	close(idle)
	return &runtime{engine: e, threadID: threadID, idle: idle}
}

func (rt *runtime) status() Status {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	st := Status{ThreadID: rt.threadID, Running: rt.running, TurnID: rt.turnID}
	if !rt.startedAt.IsZero() {
		started := rt.startedAt
		st.StartedAt = &started
	}
	reg := rt.reg
	if reg == nil {
		reg = rt.parked
	}
	if reg != nil {
		// Progress, not Stats: Stats prunes the finished sub-agents it
		// counts, so answering "how is it going" would throw away a result
		// the manager has not collected yet.
		st.Workers = liveWorkers(reg.Progress())
	}
	if rt.running {
		st.GraphReplayMode = rt.graphReplayMode
		st.ElapsedMS = time.Since(rt.startedAt).Milliseconds()
		st.AwaitingContinue = rt.continueCh != nil
		st.AwaitingAnswer = rt.ask != nil
	}
	return st
}

func (rt *runtime) interruptTurn(turnID string) bool {
	rt.mu.Lock()
	if turnID != "" && rt.turnID != turnID {
		rt.mu.Unlock()
		return false
	}
	if turnID != "" {
		rt.userStopped = true
	}
	cancel := rt.cancel
	running := rt.running
	ch := rt.continueCh
	ask := rt.ask
	rt.mu.Unlock()
	if ch != nil {
		select {
		case ch <- false:
		default:
		}
	}
	if ask != nil && ask.ch != nil {
		select {
		case ask.ch <- askReply{err: context.Canceled}:
		default:
		}
	}
	if running && cancel != nil {
		cancel()
	}
	return true
}

// abandon cancels the in-memory run without treating it as a user stop.
// Sending false on continueCh would end a paused turn as "declined the cap".
func (rt *runtime) abandon() {
	rt.mu.Lock()
	rt.abandoned = true
	cancel := rt.cancel
	running := rt.running
	rt.mu.Unlock()
	if running && cancel != nil {
		cancel()
	}
}

// occupy claims the runtime for a turn. false means another turn is already
// live; the caller must not start a second goroutine.
func (rt *runtime) occupy(reg *swarm.Registry, cancel context.CancelFunc, turnID string, idle chan struct{}) bool {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.running {
		return false
	}
	rt.occupyLocked(reg, cancel, turnID, idle)
	return true
}

// occupyLocked publishes one already-admitted Registry while rt.mu is held.
func (rt *runtime) occupyLocked(reg *swarm.Registry, cancel context.CancelFunc, turnID string, idle chan struct{}) {
	rt.bindWorkerAccountingLocked(reg, turnID)
	rt.occupyRuntimeLocked(reg, cancel, turnID, idle, "")
}

func (rt *runtime) occupyRuntimeLocked(reg *swarm.Registry, cancel context.CancelFunc, turnID string, idle chan struct{}, graphReplayMode string) {
	rt.reg, rt.cancel, rt.turnID, rt.startedAt, rt.running, rt.idle = reg, cancel, turnID, time.Now(), true, idle
	rt.graphReplayMode = graphReplayMode
	rt.abandoned = false
	rt.restore, rt.planted = nil, nil
	rt.ask, rt.askStash, rt.askStashCallID, rt.askCompletedCallID = nil, nil, "", ""
	rt.acceptedAsk, rt.acceptedContinue = nil, nil
	rt.userStopped = false
	rt.imageCallID = ""
	rt.imageOnly = false
	rt.planImplement = false
	rt.failureRetry = false
	rt.engine.noteTurnOccupied(rt.threadID)
}

func (rt *runtime) waitIdle(d time.Duration) {
	rt.mu.Lock()
	idle := rt.idle
	rt.mu.Unlock()
	select {
	case <-idle:
	case <-time.After(d):
	}
}

func (rt *runtime) close() {
	rt.mu.Lock()
	reg := rt.reg
	parked := rt.parked
	rt.reg = nil
	rt.parked = nil
	rt.workerAccounting = nil
	rt.mu.Unlock()
	if reg != nil {
		reg.Close()
	}
	if parked != nil {
		parked.Close()
	}
}

// wireWorkerSurface is the worker half of a turn: workspace tools, skill_view
// when the project has memory, and the host snapshot plus that memory index.
// Memory writes stay off this surface. A parked registry is re-wired at the next
// start so a later turn cannot keep yesterday's toolset.
func (e *Engine) wireWorkerSurface(reg *swarm.Registry, toolset *tools.Set, pc *projectContext, turn *store.Turn) {
	if reg == nil || toolset == nil {
		return
	}
	// Fresh slice: appending ask_user in place would hand the deny stub to
	// the manager if workerTools returned the catalog's backing array.
	workers := append([]tool.BaseTool(nil), pc.workerTools(toolset)...)
	workers = append(workers, AskUserTool(func(context.Context, []AskQuestion) (AskAnswers, error) {
		return nil, fmt.Errorf("workers cannot ask")
	}))
	workers = append(workers, denyScheduleTools()...)
	reg.SubAgentTools = workers
	reg.WorkerPreamble = JoinPromptSections(WorkerEnvironmentPrompt(toolset.WorkspaceDir), toolset.TaskFileInstruction,
		ExecFileSearchPrompt(toolset.Names), historyPrompt(toolset, historyForWorker),
		"Report questions and any need for a scheduled follow-up to the manager.", pc.workerPreambleTail())
	reg.ToolOutputBinder = tools.BindToolOutput
	if reg.WorkerContextValues == nil {
		reg.WorkerContextValues = historyWorkerContextValues
	}
}

// attachHostNotify keeps worker events flowing after RunWith restores a nil
// sink. /goal parks the registry; compact then the next manager turn are a
// gap that used to drop tool rows and finished, so Agents froze on starting.
func attachHostNotify(reg *swarm.Registry, acc *accumulator) {
	if reg == nil || acc == nil {
		return
	}
	reg.SetHostNotify(acc.onNotify)
}

// ---------- public turn API ----------

// StartTurn begins a new turn on a conversation. It returns as soon as the
// turn is recorded and running: the answer arrives through the event stream,
// because a turn routinely outlives any HTTP request.
func (e *Engine) StartTurn(threadID, text string) (*store.Turn, error) {
	return e.StartTurnInput(threadID, UserInput{Text: text})
}

func (e *Engine) StartTurnInput(threadID string, in UserInput) (*store.Turn, error) {
	done, err := e.beginAdmission()
	if err != nil {
		return nil, err
	}
	defer done()
	return e.startTurnInput(threadID, in)
}

func (e *Engine) startTurnInput(threadID string, in UserInput) (*store.Turn, error) {
	if in.peerDelegation == nil && !in.ContinueGoal && !in.ContinueSchedule && !in.ImplementPlan && !in.queuedFollowup {
		if prompt, ok := slash.Lookup(in.Text, "image"); ok {
			return e.startImageCommand(threadID, in, prompt)
		}
	}
	th, err := e.store.GetThread(threadID)
	if err != nil {
		return nil, err
	}

	var keep []store.ImageRef
	if in.FromEventSeq > 0 {
		if in.ContinueGoal {
			return nil, fmt.Errorf("engine: a standing-objective continuation cannot replace a message")
		}
		if in.ContinueSchedule {
			return nil, fmt.Errorf("engine: a scheduled check cannot replace a message")
		}
		keep, err = e.peekRewind(threadID, in.FromEventSeq)
		if err != nil {
			return nil, err
		}
		requested, readErr := e.historyReportRequestAt(threadID, in.FromEventSeq)
		if readErr != nil {
			return nil, readErr
		}
		in.HistoryReport = in.HistoryReport || requested
	}

	rt := e.runtimeFor(threadID)
	// Decide from the original input: a command's argument is never another
	// command, and a leading /plan owns any trailing /goal in its argument.
	if in.peerDelegation == nil {
		_, goalCommand := slash.Lookup(in.Text, "goal")
		_, planCommand := slash.Lookup(in.Text, "plan")
		if in.HistoryReport && (goalCommand || planCommand) {
			return nil, fmt.Errorf("history report requests cannot execute goal or plan commands")
		}
		if !planCommand {
			if turn, done, err := e.applySlashGoal(threadID, &in); err != nil {
				return nil, err
			} else if done {
				return turn, nil
			}
		}
		if planCommand || !goalCommand {
			if turn, done, err := e.applySlashPlan(threadID, &in); err != nil {
				return nil, err
			} else if done {
				return turn, nil
			}
		}
		th, err = e.store.GetThread(threadID)
		if err != nil {
			return nil, err
		}
	}
	if in.FromEventSeq == 0 {
		if in.peerDelegation == nil && !in.HistoryReport && !in.ContinueGoal && !in.ImplementPlan && !in.ContinueSchedule && !in.ExtractGraph && rt.awaitingAnswer() {
			if err := e.AnswerTurnText(threadID, in.Text); err != nil {
				return nil, err
			}
			id := rt.currentTurnID()
			if id == "" {
				return nil, ErrIdle
			}
			return e.store.GetTurn(id)
		}
		rt.mu.Lock()
		busy := rt.running
		rt.mu.Unlock()
		if busy {
			return nil, ErrBusy
		}
	}
	if in.ExtractGraph {
		if th.PlanMode {
			return nil, errGraphReplayReadOnly
		}
		if in.ExtractClear && in.extractOwner != "" && in.extractOwner != th.ID {
			return nil, errGraphReplayOwnerChanged
		}
	}
	graphJob := in.ExtractGraph && in.graphReplayMode != ""
	caption := strings.TrimSpace(in.Text)
	var text string
	files := in.peerAttachments
	if in.peerDelegation != nil {
		text = withAttachedFiles(caption, files)
	} else {
		text, files, err = e.hydrateUserInput(threadID, in, "engine: an empty message has nothing to answer")
		if err != nil {
			return nil, err
		}
	}
	if text == "" && len(in.Images) == 0 && len(keep) == 0 {
		return nil, fmt.Errorf("engine: an empty message has nothing to answer")
	}
	if in.FromEventSeq > 0 {
		if err := e.applyRewind(threadID, in.FromEventSeq); err != nil {
			return nil, err
		}
	}
	if !in.ContinueGoal && !in.ImplementPlan && !in.ContinueSchedule && !in.ExtractGraph && hasOpenGoal(th) {
		resetGoalBudget(e, th)
	}
	if err := e.rememberShownModel(th, in.ComposerModel); err != nil {
		return nil, err
	}

	providerID, model, effort := th.ProviderID, th.Model, th.ReasoningEffort
	if row := in.standaloneSchedule; row != nil {
		if th.PlanMode {
			return nil, ErrBusy
		}
		if th.ProjectID != row.ProjectID {
			return nil, fmt.Errorf("engine: the scheduled result conversation changed project")
		}
		providerID = row.ProviderID
		if providerID == "" {
			providerID = e.scheduleDefaultProvider()
		}
		model, effort = row.Model, row.ReasoningEffort
	}
	prov := config.Provider{}
	if in.graphReplayMode != graphReplayLocal {
		prov, err = e.pool.StoredConversationModel(providerID, model)
		if err != nil {
			return nil, err
		}
	} else {
		effort = ""
	}
	var history []adk.Message
	var pc *projectContext
	var toolset *tools.Set
	var webExecution string
	if !graphJob {
		history, err = e.replayHistory(threadID)
		if err != nil {
			return nil, err
		}
		pc, err = e.projectContextFor(th)
		if err != nil {
			return nil, err
		}
		webExecution = e.turnWebExecution(th, nil)
		toolset, err = e.conversationToolsForExecution(context.Background(), th, webExecution)
		if err != nil {
			return nil, err
		}
		if th.PlanMode {
			toolset = tools.ExploreOnly(toolset)
		}
	}
	modelImages := in.Images
	if len(modelImages) == 0 && len(keep) > 0 {
		modelImages = e.loadImageInputs(threadID, keep)
	}
	refs := in.storedImages
	if len(refs) == 0 {
		refs, err = e.saveInputImages(threadID, in.Images)
		if err != nil {
			return nil, err
		}
	}
	if len(refs) == 0 {
		refs = keep
	}

	turn := &store.Turn{
		ProjectID:        th.ProjectID,
		ThreadID:         threadID,
		UserText:         text,
		ProviderID:       prov.ID,
		Model:            prov.Model,
		ReasoningEffort:  effort,
		WebExecution:     webExecution,
		GoalContinue:     in.ContinueGoal,
		ScheduleContinue: in.ContinueSchedule,
		ScheduleRunID:    in.ScheduleRunID,
		GraphReplay:      in.ExtractGraph,
		GraphClear:       in.ExtractClear,
		GraphReplayMode:  in.graphReplayMode,
	}
	e.freezeGraph(turn, th.PlanMode)
	msg := store.Message{Role: string(schema.User), Content: text, Images: refs, Source: inputMessageSource(in)}
	if in.peerDelegation != nil {
		err = e.store.CreatePeerTurn(*in.peerDelegation, turn, msg, files)
	} else {
		err = e.store.CreateTurn(turn)
	}
	if err != nil {
		return nil, err
	}
	e.recordAccountProfile(threadID, turn)
	if in.ContinueSchedule && in.ScheduleRunID != "" {
		if err := e.bindScheduledTurn(turn); err != nil {
			_ = e.store.FinishTurn(turn.ID, store.TurnError, "", err.Error())
			if !errors.Is(err, store.ErrScheduleRunConflict) {
				e.finishScheduledRun(turn, store.TurnError, "", err.Error())
			}
			return nil, err
		}
	}
	if in.peerDelegation == nil {
		if err := e.bindAttachmentTurns(files, turn.ID); err != nil {
			_ = e.store.FinishTurn(turn.ID, store.TurnError, "", err.Error())
			e.finishScheduledRun(turn, store.TurnError, "", err.Error())
			return nil, err
		}
		if !graphJob {
			if err := e.store.AppendMessages(threadID, turn.ID, []store.Message{msg}); err != nil {
				return nil, err
			}
		}
	} else if err := e.store.IndexThread(threadID); err != nil {
		e.logPersistFailure("could not index peer task input", err, "thread", threadID)
	}
	if in.HistoryReport {
		if err := e.recordHistoryReportRequest(turn); err != nil {
			_ = e.store.FinishTurn(turn.ID, store.TurnError, "", err.Error())
			e.finishScheduledRun(turn, store.TurnError, "", err.Error())
			return nil, err
		}
	}

	var builder swarm.ModelBuilder
	if !graphJob {
		builder, err = e.pool.ModelBuilder(context.Background(), prov.ID, prov.Model, effort, e.callRecorder(threadID, turn.ID))
		if err != nil {
			_ = e.store.FinishTurn(turn.ID, store.TurnError, "", err.Error())
			e.finishScheduledRun(turn, store.TurnError, "", err.Error())
			return nil, err
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	idle := make(chan struct{})
	var workerPlan *leftoverWorkerPlan
	reg, reused, err := rt.claimRegistry(ctx, turn, cancel, idle, func() (*swarm.Registry, error) {
		if graphJob {
			return swarm.NewRegistry(), nil
		}
		var prepareErr error
		workerPlan, prepareErr = rt.prepareLeftoverWorkers(ctx, turn)
		if prepareErr != nil {
			return nil, prepareErr
		}
		return e.newTurnRegistry(builder, toolset, pc, turn), nil
	}, func(reg *swarm.Registry) {
		if graphJob {
			return
		}
		e.bindSwarmLimits(reg)
		// Build an unshared surface, then publish it atomically. Existing
		// workers retain their own immutable configuration and host tag.
		candidate := e.newTurnRegistry(builder, toolset, pc, turn)
		reg.ConfigureWorkers(candidate.WorkerConfiguration())
	})
	if err != nil {
		cancel()
		status := store.TurnError
		if errors.Is(err, ErrBusy) {
			status = store.TurnCancelled
		}
		_ = e.store.FinishTurn(turn.ID, status, "", err.Error())
		e.finishScheduledRun(turn, status, "", err.Error())
		return nil, err
	}
	if in.ImplementPlan {
		rt.mu.Lock()
		rt.planImplement = true
		rt.mu.Unlock()
	}

	if in.standaloneSchedule == nil {
		_ = e.store.TouchThread(threadID)
	}
	if !in.ContinueGoal && !in.ImplementPlan && !in.ContinueSchedule && !in.ExtractGraph {
		seed := titleFromInput(caption, modelImages, files)
		if e.autoTitle(th, seed) {
			e.scheduleTitle(th.ID, turn, seed, "")
		}
	}

	if graphJob {
		go rt.run(ctx, cancel, idle, turn, reg, nil, nil, nil, 0, nil, false)
		return turn, nil
	}
	messages := history
	messages = rt.applyLeftoverWorkers(workerPlan, reused, reused || in.ContinueGoal || in.ContinueSchedule, liveWorkers(reg.Progress()), messages)
	if in.retryWorkers || (!in.ContinueGoal && !in.ContinueSchedule && !in.ImplementPlan) {
		reg.ResetWorkerTimeouts()
		rt.resetRestoredWorkerTimeouts()
	}
	messages = append(messages, withMessageSource(BuildUserMessage(text, modelImages), inputMessageSource(in)))
	// After the request, so a schedule prompt that still says the workers
	// are writing does not outrank the roster of ids the process stopped.
	messages = e.appendInterruptedWorkerCue(threadID, messages)
	go rt.run(ctx, cancel, idle, turn, reg, toolset, pc, messages, len(messages), refs, false)
	return turn, nil
}

// Steer delivers guidance to a running turn. The swarm applies it at the
// manager's next turn boundary rather than interrupting a tool mid-call.
// When nothing is running it is not an error to ask — the caller gets ErrIdle
// and can start a turn instead.
func (e *Engine) Steer(threadID, text string) error {
	return e.SteerInput(threadID, UserInput{Text: text})
}

func (e *Engine) SteerInput(threadID string, in UserInput) error {
	if IsImageCommand(in.Text) {
		return ErrBusy
	}
	if in.HistoryReport {
		return fmt.Errorf("history report requests must start an idle turn")
	}
	return e.steerInput(threadID, in, true)
}

func (e *Engine) steerInput(threadID string, in UserInput, interpretSlash bool) error {
	if _, err := e.store.GetThread(threadID); err != nil {
		return err
	}
	e.mu.Lock()
	rt := e.runtimes[threadID]
	e.mu.Unlock()
	if rt == nil {
		return ErrIdle
	}
	rt.mu.Lock()
	reg, running, turnID, generating := rt.reg, rt.running, rt.turnID, rt.imageOnly
	rt.mu.Unlock()
	if !running || reg == nil {
		return ErrIdle
	}
	if generating {
		return ErrBusy
	}
	if interpretSlash {
		if _, planCommand := slash.Lookup(in.Text, "plan"); !planCommand {
			if _, done, err := e.applySlashGoal(threadID, &in); done || err != nil {
				return err
			}
		}
	}
	text, files, err := e.hydrateUserInput(threadID, in, "engine: nothing to steer with")
	if err != nil {
		return err
	}
	if err := e.bindAttachmentTurns(files, turnID); err != nil {
		return err
	}
	refs := in.storedImages
	if len(refs) == 0 {
		refs, err = e.saveInputImages(threadID, in.Images)
		if err != nil {
			return err
		}
	}
	msg := BuildUserMessage("[steer] "+text, in.Images)
	// Admission and steering share rt.mu -> recordMu. The persisted human
	// instruction and its inbox entry must become visible on the same side
	// of an answer's final publication decision.
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if !rt.running || rt.reg != reg || rt.turnID != turnID {
		return ErrIdle
	}
	if err := e.persistSteer(threadID, turnID, msg, text, refs); err != nil {
		return err
	}
	if !reg.SteerManagerMessage(msg) {
		return ErrIdle
	}
	if rt.answerCancel != nil {
		rt.answerCancel()
	}
	// A steer while the manager is paused at its cap is the human still
	// talking to it: keep the text and treat that as "yes, continue".
	rt.signalContinueLocked(true)
	return nil
}

// Interrupt cancels a running turn. Everything produced so far is kept: an
// interrupted turn is a turn with a short answer, not a lost one. An idle
// conversation with parked /goal workers is also stopped: those would
// otherwise keep burning tokens after the manager has already finished.
func (e *Engine) Interrupt(threadID string) error {
	return e.interruptThread(threadID)
}

// ---------- the run itself ----------

// KindSteer and KindCleanup are engine-level event kinds, alongside the ones
// the swarm library emits.
const (
	// KindMCPCatalog freezes which MCP names this turn mounted. Restore
	// rebuilds those names and does not choose a new tool surface.
	KindMCPCatalog             = "mcp_catalog"
	KindAccountProfile         = "account_profile"
	KindSteer                  = "steer"
	KindSteerRetracted         = "steer_retracted"
	KindSteerRevised           = "steer_revised"
	KindSteerPreempted         = "steer_preempted"
	KindCleanup                = "cleanup"
	KindReasoning              = "reasoning"
	KindUser                   = "user_message"
	KindMaxIterations          = "max_iterations"
	KindMaxIterationsContinued = "max_iterations_continued"
	KindResumed                = "resumed"
)

func (e *Engine) recordAccountProfile(threadID string, turn *store.Turn) {
	if e == nil || e.pool == nil || turn == nil {
		return
	}
	trace, ok := e.pool.AccountProfileTrace(turn.ProviderID)
	if !ok {
		return
	}
	body, err := json.Marshal(trace)
	if err != nil {
		return
	}
	e.record(store.Event{ThreadID: threadID, TurnID: turn.ID, Kind: KindAccountProfile, Text: string(body)})
}

func (rt *runtime) run(ctx context.Context, cancel context.CancelFunc, idle chan struct{},
	turn *store.Turn, reg *swarm.Registry, toolset *tools.Set, pc *projectContext,
	messages []adk.Message, inputCount int, images []store.ImageRef, resumed bool, snapshots ...*restoreSnapshot,
) {
	e := rt.engine
	var finishUnlock func()
	defer func() {
		r := recover()
		rt.release(cancel, idle, turn.ID)
		if r != nil {
			e.log.Error("turn panicked", "turn", turn.ID, "panic", r)
			_ = e.store.FinishTurn(turn.ID, store.TurnError, "", fmt.Sprintf("internal error: %v", r))
			e.finishScheduledRun(turn, store.TurnError, "", fmt.Sprintf("internal error: %v", r))
			e.record(store.Event{ThreadID: rt.threadID, TurnID: turn.ID,
				Kind: swarm.NotifyError.String(), AgentID: swarm.DefaultManagerID,
				Err: fmt.Sprintf("internal error: %v", r)})
			rt.blockOpenGoalOnTurnError()
		}
		if finishUnlock != nil {
			finishUnlock()
		}
	}()

	failureRetry := rt.takeFailureRetry()
	var resumeErr error
	if failureRetry {
		// The failed turn already stored its user message and any tool
		// progress. Another user_message would look like a fresh send.
		e.record(store.Event{ThreadID: rt.threadID, TurnID: turn.ID,
			Kind: KindFailureContinued, AgentID: swarm.DefaultManagerID, Text: failureContinuedNotice})
	} else if resumed {
		if !e.turnHasKind(turn.ID, KindUser, snapshots...) && !e.turnHasKind(turn.ID, KindGoalContinued, snapshots...) &&
			!e.turnHasKind(turn.ID, KindScheduleFired, snapshots...) {
			if turn.GoalContinue {
				e.record(store.Event{ThreadID: rt.threadID, TurnID: turn.ID,
					Kind: KindGoalContinued, AgentID: swarm.DefaultManagerID, Text: goalContinuedNotice})
			} else if turn.ScheduleContinue {
				e.record(store.Event{ThreadID: rt.threadID, TurnID: turn.ID,
					Kind: KindScheduleFired, AgentID: swarm.DefaultManagerID, Text: scheduleFiredNotice})
			} else if strings.TrimSpace(turn.UserText) != "" || len(images) > 0 {
				e.record(store.Event{ThreadID: rt.threadID, TurnID: turn.ID,
					Kind: KindUser, AgentID: swarm.DefaultManagerID, Text: turn.UserText, Images: images})
			}
		}
		if turn.GraphReplayMode == "" {
			messages, resumeErr = rt.recoverTurnTools(ctx, turn, messages, snapshots...)
		}
		if resumeErr == nil {
			kind, notice := KindResumed, resumeNotice
			if e.checkpointForTurn(turn.ID, snapshots...) != nil {
				kind, notice = KindRestartResumed, "Saved task progress restored; continuing."
			}
			e.record(store.Event{ThreadID: rt.threadID, TurnID: turn.ID,
				Kind: kind, AgentID: swarm.DefaultManagerID, Text: notice})
		}
	} else if turn.GoalContinue {
		e.record(store.Event{ThreadID: rt.threadID, TurnID: turn.ID,
			Kind: KindGoalContinued, AgentID: swarm.DefaultManagerID, Text: goalContinuedNotice})
	} else if turn.ScheduleContinue {
		e.record(store.Event{ThreadID: rt.threadID, TurnID: turn.ID,
			Kind: KindScheduleFired, AgentID: swarm.DefaultManagerID, Text: scheduleFiredNotice})
	} else if rt.recordingPlanImplement() {
		e.record(store.Event{ThreadID: rt.threadID, TurnID: turn.ID,
			Kind: KindPlanImplemented, AgentID: swarm.DefaultManagerID, Text: planImplementedNotice})
	} else {
		e.record(store.Event{ThreadID: rt.threadID, TurnID: turn.ID,
			Kind: KindUser, AgentID: swarm.DefaultManagerID, Text: turn.UserText, Images: images})
	}

	acc := newAccumulator(e, rt.threadID, turn.ID, e.cfg.SwarmSnapshot().DeltaCoalesce())
	attachHostNotify(reg, acc)
	// The pulse stops the moment the manager returns: everything after that is
	// teardown, and a pulse arriving after the final event would make a finished
	// turn look like it was still working.
	beat, stopBeat := context.WithCancel(ctx)
	go rt.heartbeat(beat, turn.ID, reg, time.Now(), e.cfg.SwarmSnapshot().ProgressInterval())
	var res swarm.RunResult
	runErr := resumeErr
	if resumed && runErr == nil {
		// Stop can wake the recovered question before it cancels ctx.
		status, _, abandoned := rt.turnOutcome(ctx, nil)
		if abandoned || status == store.TurnCancelled {
			runErr = context.Canceled
		}
	}
	managerAdmitted := runErr == nil
	if managerAdmitted && turn.GraphReplayMode == "" {
		next, err := e.applyMCPSurface(ctx, turn, toolset, resumed)
		if err != nil {
			runErr = err
			managerAdmitted = false
		} else if next != toolset {
			toolset = next
			e.republishWorkerSurface(reg, toolset, pc, turn)
		}
	}
	if turn.GraphReplay && runErr == nil {
		res.Final, runErr = rt.replayGraph(ctx, turn)
		managerAdmitted = false
	} else if managerAdmitted {
		res, runErr = rt.runManager(ctx, turn, reg, acc, toolset, pc, messages, resumed, snapshots...)
	}
	stopBeat()
	acc.flushAll()
	finishUnlock, _ = rt.lockFinish(context.Background())

	var leftover []*schema.Message
	if !rt.isAbandoned() {
		leftover = reg.TakePendingSteerMessages()
	}
	var stoppedAsks []stoppedAskReceipt
	// Recovery already settled any old question from its shared snapshot.
	// Only a live manager could have published another one before Stop.
	if managerAdmitted {
		stoppedAsks = rt.stoppedAskReceipts(turn)
	}
	e.persistTranscript(rt.threadID, turn.ID, res.Transcript, inputCount, stoppedAsks...)

	// Decide before releasing, which cancels the context. Freeze and this
	// decision share rt.mu so a restart cancellation cannot become user Stop.
	status, errText, abandoned := rt.turnOutcome(ctx, runErr)
	if !abandoned {
		if err := rt.settleLiveImage(turn, status == store.TurnCancelled); err != nil {
			e.log.Warn("could not settle image tool receipt", "turn", turn.ID, "err", err)
		}
	}
	if abandoned {
		if !e.restarting() {
			_ = reg.Cleanup()
			reg.Close()
		}
		return
	}

	if status == store.TurnError && isContextOverflow(runErr) {
		errText = e.noteContextOverflow(turn, errText)
	}
	var mcpFailure *mcpclient.ExecutionError
	if status == store.TurnError && errors.As(runErr, &mcpFailure) && e.pauseRepeatingSchedule(turn) {
		errText += " The scheduled check is paused."
	}
	if status == store.TurnError && e.pauseScheduledWorkerTimeout(turn, runErr) {
		errText += "; this recurring check is paused to avoid repeating the worker timeout loop. Inspect the worker trace, model and task before resuming it"
	}
	if !rt.parkAfterTurn(turn, status, runErr, reg) {
		// A turn owns its sub-agents unless a goal or scheduled wake is
		// handing them to the next turn. A quit is not the end of the turn — do not
		// record cleanup, or the next start cannot tell those workers were
		// still live.
		killed := reg.Cleanup()
		if killed > 0 {
			e.record(store.Event{ThreadID: rt.threadID, TurnID: turn.ID,
				Kind: KindCleanup, AgentID: swarm.DefaultManagerID,
				Text: fmt.Sprintf("stopped %d sub-agent(s) still running at the end of the turn", killed)})
		}
		reg.Close()
	}

	// Idle before the terminal event: the UI starts its next turn the moment
	// it sees "done". Record that event before FinishTurn so a client that
	// polls the turn status cannot Replay a finished turn missing its last row.
	rt.release(cancel, idle, turn.ID)
	rt.reapUnownedParked()

	final := store.Event{ThreadID: rt.threadID, TurnID: turn.ID,
		AgentID: swarm.DefaultManagerID, Text: res.Final}
	final.SuppressCompletion = status == store.TurnCancelled
	if status == store.TurnDone && turn.ScheduleContinue {
		final.SuppressCompletion, _ = e.scheduledRunOutcome(turn.ID, res.Final)
	}
	if status == store.TurnDone {
		final.Kind = swarm.NotifyDone.String()
	} else {
		final.Kind = swarm.NotifyError.String()
		final.Err = errText
	}
	e.record(final)

	if err := e.store.FinishTurn(turn.ID, status, res.Final, errText); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			// The conversation was deleted while its last turn was winding
			// down. Nothing to close, and nothing worth warning about.
			e.log.Debug("turn vanished before it could be closed", "turn", turn.ID)
		} else {
			e.log.Warn("could not close turn", "turn", turn.ID, "err", err)
		}
	}
	// Close the claimed fire even when FinishTurn missed (deleted thread):
	// leaving status=running sticks HasRunningRun and a CountRunningRuns slot.
	scheduleHandledActivity := e.finishScheduledRun(turn, status, res.Final, errText)
	allowGoalRetry := true
	if !turn.GraphReplay && status == store.TurnError && !isolatedScheduledFailure(turn, status, runErr) && !isRetryableModelError(runErr) {
		if isScheduleClaimMismatch(runErr) {
			allowGoalRetry = e.allowFailedScheduleClaimGoalRetry(turn)
		} else {
			rt.blockOpenGoalOnTurnError()
		}
	}
	if status == store.TurnCancelled {
		rt.pauseOpenGoalOnInterrupt()
	}
	if !scheduleHandledActivity {
		_ = e.store.TouchThread(rt.threadID)
	}
	finishUnlock()
	finishUnlock = nil
	// Briefing and review run after the terminal event, in the background:
	// the composer already looks idle, and a queued follow-up must start
	// rather than sit there looking stuck. Compact still waits on the
	// same gate if the next Generate actually needs the briefing.
	if !turn.GraphReplay {
		e.scheduleSessionAndReview(rt.threadID, turn, status, pc, res.Final)
	}
	pursue := !turn.GraphReplay && allowGoalRetry && !(turn.ScheduleContinue && status == store.TurnError) && shouldPursueAfterTurn(status, runErr, rt.pursuingOpenGoal())
	started := false
	if pursue {
		started = rt.runLateSteerMessages(store.TurnDone, leftover)
	}
	// A failed check must stay failed, but it does not revoke the user's
	// separate request to run a queued message next. Automatic goal retries
	// and unread late steers retain their existing eligibility above.
	if !started && (pursue || status == store.TurnError) {
		started = rt.flushFollowup(status)
	}
	if !started && pursue {
		rt.continueGoal(store.TurnDone)
	}
	if !turn.GraphReplay {
		e.scheduleComposerPrediction(rt.threadID, turn, status, final.SuppressCompletion, started, res.Final)
	}
}

// runLateSteers turns steering that the manager never read into a turn of its
// own. Cancelled and failed turns skip it: someone who pressed stop does not
// want the thing they typed a moment earlier to start it all again.
func (rt *runtime) runLateSteers(status string, leftover []string) {
	msgs := make([]*schema.Message, 0, len(leftover))
	for _, s := range leftover {
		msgs = append(msgs, schema.UserMessage("[steer] "+s))
	}
	rt.runLateSteerMessages(status, msgs)
}

func (rt *runtime) runLateSteerMessages(status string, leftover []*schema.Message) bool {
	if status != store.TurnDone || len(leftover) == 0 {
		return false
	}
	texts, images := keepHumanSteers(leftover)
	if len(texts) == 0 && len(images) == 0 {
		return false
	}
	if _, err := rt.engine.StartTurnInput(rt.threadID, UserInput{
		Text: strings.Join(texts, "\n"), Images: images,
	}); err != nil {
		rt.engine.log.Warn("could not run a late steer as its own turn",
			"thread", rt.threadID, "err", err)
	}
	return true
}
