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
	editAdmission   sync.RWMutex // edits exclude fresh starts until the replacement is occupied
	planStateMu     sync.Mutex   // plan file edits, mode switches and implementation claims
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
	continueCh       chan bool
	iterationPauseID string
	collectionPause  *workerCollectionPause
	// ask is set only while ask_user is blocked waiting for the human.
	ask                *pendingAsk
	askStash           *askReply
	askStashCallID     string
	askCompletedCallID string
	// planImplement is this turn executing an accepted plan. The transcript
	// records plan_implemented, not a human user_message.
	planImplement bool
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
		st.ContinuePauseID = rt.continuePauseIDLocked()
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
	if turn != nil && pc.memoryLive() {
		scope := e.turnMemoryScope(turn.ThreadID, turn.ID, pc, false)
		if err := scope.bindTaskTools(context.Background(), workers[len(toolset.Tools):]); err != nil {
			// The catalog suffix failed inspection. Leave workspace tools available.
			e.log.Warn("could not bind worker catalog tools", "err", err)
			workers = workers[:len(toolset.Tools)]
		}
	}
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
	th, err := e.store.GetThread(threadID)
	if err != nil {
		return err
	}
	in.RequirePlanning = in.RequirePlanning || th.PlanMode
	e.mu.Lock()
	rt := e.runtimes[threadID]
	e.mu.Unlock()
	if rt == nil {
		return ErrIdle
	}
	rt.mu.Lock()
	reg, running, turnID, generating := rt.reg, rt.running, rt.turnID, rt.imageOnly
	if running && in.RequirePlanning {
		err = rt.requirePlanning()
	}
	rt.mu.Unlock()
	if err != nil {
		return err
	}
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

	var resumeErr error
	if resumed {
		if !rt.recordingPlanImplement() && !e.turnHasKind(turn.ID, KindUser, snapshots...) && !e.turnHasKind(turn.ID, KindGoalContinued, snapshots...) &&
			!e.turnHasKind(turn.ID, KindScheduleFired, snapshots...) {
			if turn.GoalContinue {
				e.record(store.Event{ThreadID: rt.threadID, TurnID: turn.ID,
					Kind: KindGoalContinued, AgentID: swarm.DefaultManagerID, Text: goalContinuedNotice})
			} else if turn.ScheduleContinue {
				e.record(store.Event{ThreadID: rt.threadID, TurnID: turn.ID,
					Kind: KindScheduleFired, AgentID: swarm.DefaultManagerID, Text: scheduleFiredNotice,
					SchedulePrompt: ScheduleContinuePrompt(turn.UserText)})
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
			Kind: KindScheduleFired, AgentID: swarm.DefaultManagerID, Text: scheduleFiredNotice,
			SchedulePrompt: ScheduleContinuePrompt(turn.UserText)})
	} else if !rt.recordingPlanImplement() && !turn.UserEventStored {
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
	var planningOrigin string
	if !rt.isAbandoned() {
		leftover = reg.TakePendingSteerMessages()
		if len(leftover) != 0 && rt.steerNeedsPlanning(turn) {
			planningOrigin = turn.ID
		}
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

	if status == store.TurnError && turn.ScheduleContinue {
		errText = e.noteScheduledPreamble(turn, runErr, errText)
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
	if status == store.TurnDone {
		final.Kind = swarm.NotifyDone.String()
	} else {
		final.Kind = swarm.NotifyError.String()
		final.Err = errText
	}
	e.recordTurnTerminal(turn, &final)

	finishErr := e.store.FinishTurn(turn.ID, status, res.Final, errText)
	if finishErr != nil {
		if errors.Is(finishErr, store.ErrNotFound) {
			// The conversation was deleted while its last turn was winding
			// down. Nothing to close, and nothing worth warning about.
			e.log.Debug("turn vanished before it could be closed", "turn", turn.ID)
		} else {
			e.log.Warn("could not close turn", "turn", turn.ID, "err", finishErr)
		}
	}
	// Close the claimed fire even when FinishTurn missed (deleted thread):
	// leaving status=running sticks HasRunningRun and a CountRunningRuns slot.
	scheduleHandledActivity := e.settleScheduledRun(turn, status, res.Final, errText, final.ScheduleQuiet)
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
	if turn.GraphLocalPending && status == store.TurnDone && finishErr == nil {
		e.scheduleGraphLocalProjection()
	}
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
		started = rt.runLateSteerMessages(store.TurnDone, leftover, planningOrigin)
	}
	// A failed check must stay failed, but it does not revoke the user's
	// separate request to run a queued message next. Automatic goal retries
	// and unread late steers retain their existing eligibility above.
	if !started && (pursue || status == store.TurnError) {
		started = rt.flushFollowup(status, turn.ID)
	}
	if !started && pursue && (status != store.TurnError || !isRetryableModelError(runErr) || e.allowGoalModelRetry(turn, runErr)) {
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
	rt.runLateSteerMessages(status, msgs, "")
}

func (rt *runtime) runLateSteerMessages(status string, leftover []*schema.Message, planningOrigin string) bool {
	if status != store.TurnDone || len(leftover) == 0 {
		return false
	}
	texts, images := keepHumanSteers(leftover)
	if len(texts) == 0 && len(images) == 0 {
		return false
	}
	if planningOrigin != "" {
		if err := rt.queuePlanningSteer(planningOrigin, strings.Join(texts, "\n"), images); err != nil {
			rt.engine.log.Warn("could not deliver unread planning input", "thread", rt.threadID, "err", err)
		}
		return true
	}
	if _, err := rt.engine.StartTurnInput(rt.threadID, UserInput{
		Text: strings.Join(texts, "\n"), Images: images,
	}); err != nil {
		rt.engine.log.Warn("could not run a late steer as its own turn",
			"thread", rt.threadID, "err", err)
	}
	return true
}
