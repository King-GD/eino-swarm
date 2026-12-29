package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/slash"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/LubyRuffy/eino-swarm/internal/tools"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"
)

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
	rt := e.runtimeFor(threadID)
	var imagePrompt string
	var imageCommand, ocrCommand bool
	if in.peerDelegation == nil && !in.ContinueGoal && !in.ContinueSchedule && !in.ImplementPlan && !in.queuedFollowup {
		ocrCommand = IsOCRCommand(in.Text)
		imagePrompt, imageCommand = slash.Lookup(in.Text, "image")
	}
	if in.FromEventSeq > 0 {
		if _, command := slash.Lookup(in.Text, "goal", "plan", "image", "ocr"); command {
			return nil, fmt.Errorf("engine: edit and resend requires a chat message")
		}
	}
	// Keep project ownership stable across an edit and its successor claim.
	// Image admission and explicit goal resume take these locks in this order.
	if in.FromEventSeq > 0 || imageCommand || ocrCommand {
		rt.projectMoveMu.Lock()
		defer rt.projectMoveMu.Unlock()
	}
	if in.FromEventSeq > 0 {
		rt.editAdmission.Lock()
		defer rt.editAdmission.Unlock()
	} else {
		rt.editAdmission.RLock()
		defer rt.editAdmission.RUnlock()
	}
	if ocrCommand {
		return rt.startOCRCommand(in)
	}
	if imageCommand {
		return rt.startImageCommand(in, imagePrompt)
	}
	th := in.newScheduleThread
	var err error
	if th == nil {
		th, err = e.store.GetThread(threadID)
		if err != nil {
			return nil, err
		}
	}
	if in.RequirePlanning && !th.PlanMode {
		return nil, store.ErrPlanChanged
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
		if len(in.RemoveImageIDs) > 0 {
			removed := make(map[string]bool, len(in.RemoveImageIDs))
			for _, id := range in.RemoveImageIDs {
				removed[id] = true
			}
			keep = slices.DeleteFunc(keep, func(ref store.ImageRef) bool { return removed[ref.ID] })
		}
		requested, readErr := e.historyReportRequestAt(threadID, in.FromEventSeq)
		if readErr != nil {
			return nil, readErr
		}
		in.HistoryReport = in.HistoryReport || requested
	}

	admitAtClaim := in.FromEventSeq == 0 && in.peerDelegation == nil && !in.ExtractGraph
	// Decide from the original input: a command's argument is never another
	// command, and a leading /plan owns any trailing /goal in its argument.
	if in.peerDelegation == nil && !in.queuedFollowup && in.newScheduleThread == nil {
		// A normal send reads the thread again after command dispatch.
		// Retain the first observation across that read and idle fallback.
		if !in.ContinueGoal && !in.ImplementPlan && !in.ContinueSchedule {
			in.RequirePlanning = in.RequirePlanning || th.PlanMode
		}
		_, goalCommand := slash.Lookup(in.Text, "goal")
		_, planCommand := slash.Lookup(in.Text, "plan")
		admitAtClaim = admitAtClaim && (!goalCommand || planCommand)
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
			if planCommand && !in.ContinueGoal && !in.ImplementPlan && !in.ContinueSchedule {
				in.RequirePlanning = true
			}
		}
		th, err = e.store.GetThread(threadID)
		if err != nil {
			return nil, err
		}
	}
	admitAtClaim = admitAtClaim || in.planImplementation != nil
	planMode := th.PlanMode
	if in.planningOnly && !planMode {
		return nil, store.ErrFollowupPlanning
	}
	if in.ContinueSchedule && planMode {
		return nil, ErrBusy
	}
	if in.RequirePlanning && !planMode {
		return nil, store.ErrPlanChanged
	}
	if implement := in.planImplementation; implement != nil {
		if !planMode || th.PlanMarkdown != implement.ExpectedMarkdown {
			return nil, store.ErrPlanChanged
		}
		// Build the accepted plan's execute surface privately. Its mode and
		// turn become durable in one claim transaction.
		th.PlanMode, th.PlanMarkdown = false, implement.Markdown
	}
	var admissionBaseline string
	if in.FromEventSeq == 0 {
		if in.peerDelegation == nil && !in.HistoryReport && !in.ContinueGoal && !in.ImplementPlan && !in.ContinueSchedule && !in.ExtractGraph && !in.queuedFollowup && rt.awaitingAnswer() {
			if err := e.AnswerTurnInput(threadID, AskInput{Text: in.Text, RequirePlanning: in.RequirePlanning}); err != nil {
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
		admissionBaseline = rt.turnID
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
	if in.FromEventSeq == 0 && !admitAtClaim && !in.ContinueGoal && !in.ImplementPlan && !in.ContinueSchedule && !in.ExtractGraph && hasOpenGoal(th) {
		resetGoalBudget(e, th)
	}
	if in.newScheduleThread == nil {
		if err := e.rememberShownModel(th, in.ComposerModel); err != nil {
			return nil, err
		}
	}

	providerID, model, effort := th.ProviderID, th.Model, th.ReasoningEffort
	if row := in.standaloneSchedule; row != nil {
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
		if err := provider.ValidateReasoningEffort(prov, effort); err != nil {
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
		if in.FromEventSeq == 0 && in.newScheduleThread == nil {
			history, err = e.replayHistory(threadID)
			if err != nil {
				return nil, err
			}
		}
		query := text
		if accepted := in.planImplementation; accepted != nil {
			// The public input is a generic execution cue. Match the same
			// body that admission checks, without relabeling it as human.
			query = accepted.Markdown
		}
		pc, err = e.projectContextForQuery(th, query)
		if err != nil {
			return nil, err
		}
		webExecution = e.turnWebExecution(th, nil)
		toolset, err = e.conversationToolsForExecution(context.Background(), th, webExecution)
		if err != nil {
			return nil, err
		}
	}
	modelImages := in.Images
	if len(modelImages) == 0 && len(keep) > 0 {
		modelImages = e.loadImageInputs(threadID, keep)
		if len(modelImages) != len(keep) {
			return nil, fmt.Errorf("engine: original images are unavailable; attach them again before resending")
		}
	}
	refs := in.storedImages
	var newlySaved []store.ImageRef
	var admitted bool
	if len(refs) == 0 {
		refs, err = e.saveInputImages(threadID, in.Images)
		if err != nil {
			return nil, err
		}
		newlySaved = refs
	}
	if (admitAtClaim || in.FromEventSeq > 0) && len(newlySaved) > 0 {
		defer func() {
			if !admitted {
				e.discardInputImageRefs(threadID, newlySaved)
			}
		}()
	}
	if len(refs) == 0 {
		refs = keep
	}

	turn := &store.Turn{
		ProjectID:        th.ProjectID,
		ThreadID:         threadID,
		UserText:         text,
		Uploads:          uploadPaths(files),
		ProviderID:       prov.ID,
		Model:            prov.Model,
		ReasoningEffort:  effort,
		WebExecution:     webExecution,
		PlanModeAtStart:  &th.PlanMode,
		GoalContinue:     in.ContinueGoal,
		ScheduleContinue: in.ContinueSchedule,
		ScheduleRunID:    in.ScheduleRunID,
		GraphReplay:      in.ExtractGraph,
		GraphClear:       in.ExtractClear,
		GraphReplayMode:  in.graphReplayMode,
	}
	e.freezeGraph(turn, th.PlanMode)
	turn.GraphLocalPending = turn.GraphTools && !turn.GraphReadOnly && !turn.GraphReplay
	msg := store.Message{Role: string(schema.User), Content: text, Images: refs, Source: inputMessageSource(in)}
	var builder swarm.ModelBuilder
	if in.FromEventSeq > 0 {
		turn.ID = store.NewID("tn_")
		builder, err = e.pool.ConversationModelBuilder(context.Background(), prov.ID, prov.Model, effort, e.callRecorder(threadID, turn.ID))
		if err != nil {
			return nil, err
		}
		edit := store.RewindReplacement{Turn: turn, Message: msg, Attachments: files}
		if in.HistoryReport {
			edit.BeforeUser = &store.Event{Kind: KindHistoryReportRequested}
		}
		if err := e.commitRewind(threadID, in.FromEventSeq, &edit); err != nil {
			return nil, err
		}
		admitted = true
		if hasOpenGoal(th) {
			resetGoalBudget(e, th)
		}
		history, err = e.replayHistorySkipping(threadID, turn.ID)
		if err != nil {
			return e.finishCommittedEdit(turn, err)
		}
	} else if admitAtClaim {
		// Commit the input only after the Registry claim owns the slot.
		turn.ID = store.NewID("tn_")
	} else if in.peerDelegation != nil {
		err = e.store.CreatePeerTurn(*in.peerDelegation, turn, msg, files)
	} else {
		err = e.store.CreateTurn(turn)
	}
	if err != nil {
		return nil, err
	}
	if !admitAtClaim {
		e.recordAccountProfile(threadID, turn)
	}
	if in.peerDelegation == nil && in.FromEventSeq == 0 && !admitAtClaim {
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
	} else if in.peerDelegation != nil {
		if err := e.store.IndexThread(threadID); err != nil {
			e.logPersistFailure("could not index peer task input", err, "thread", threadID)
		}
	}
	if in.HistoryReport && in.FromEventSeq == 0 && !admitAtClaim {
		if err := e.recordHistoryReportRequest(turn); err != nil {
			_ = e.store.FinishTurn(turn.ID, store.TurnError, "", err.Error())
			e.finishScheduledRun(turn, store.TurnError, "", err.Error())
			return nil, err
		}
	}

	if !graphJob && builder == nil {
		builder, err = e.pool.ConversationModelBuilder(context.Background(), prov.ID, prov.Model, effort, e.callRecorder(threadID, turn.ID))
		if err != nil {
			if !admitAtClaim {
				_ = e.store.FinishTurn(turn.ID, store.TurnError, "", err.Error())
				e.finishScheduledRun(turn, store.TurnError, "", err.Error())
			}
			return nil, err
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	idle := make(chan struct{})
	var workerPlan *leftoverWorkerPlan
	var commit func(string) error
	if admitAtClaim {
		commit = func(owner string) error {
			if workerPlan != nil {
				owner = workerPlan.owner
			}
			return rt.commitClaimedTurn(ctx, store.TurnAdmission{
				Turn: turn, Input: msg, Attachments: files, InheritedFrom: owner,
				Plan: &store.PlanTurnAdmission{ExpectedMode: planMode, Implementation: in.planImplementation},
			}, in, admissionBaseline)
		}
	}
	var preparedPlanMode *bool
	if in.newScheduleThread != nil {
		preparedPlanMode = &th.PlanMode
		e.workspaceMu.Lock()
	}
	if in.planImplementation != nil {
		// The isolated implementation Registry is prepared before the plan
		// transition commits. Its panel tools use the same mode as its workspace.
		preparedPlanMode = &th.PlanMode
		// Serialize with a completed plan file+row save and with Dream
		// commits. Acquire both before the claim takes the runtime lock.
		rt.planStateMu.Lock()
		e.generations.Lock()
	}
	reg, reused, err := rt.claimRegistryForThread(ctx, turn, in.newScheduleThread, cancel, idle, func() (*swarm.Registry, error) {
		if graphJob {
			return swarm.NewRegistry(), nil
		}
		var prepareErr error
		if in.newScheduleThread == nil {
			if admitAtClaim {
				workerPlan, prepareErr = rt.readLeftoverWorkerPlan(ctx, turn)
			} else {
				workerPlan, prepareErr = rt.prepareLeftoverWorkers(ctx, turn)
			}
		}
		if prepareErr != nil {
			return nil, prepareErr
		}
		return e.buildTurnRegistry(builder, toolset, pc, turn, preparedPlanMode), nil
	}, func(reg *swarm.Registry) {
		if graphJob {
			return
		}
		e.bindSwarmLimits(reg)
		// Build an unshared surface, then publish it atomically. Existing
		// workers retain their own immutable configuration and host tag.
		candidate := e.buildTurnRegistry(builder, toolset, pc, turn, preparedPlanMode)
		reg.ConfigureWorkers(candidate.WorkerConfiguration())
	}, commit)
	if in.newScheduleThread != nil {
		e.workspaceMu.Unlock()
	}
	if in.planImplementation != nil {
		e.generations.Unlock()
		rt.planStateMu.Unlock()
	}
	if err != nil {
		cancel()
		if in.FromEventSeq > 0 {
			return e.finishCommittedEdit(turn, err)
		}
		if admitAtClaim {
			return nil, err
		}
		status := store.TurnError
		if errors.Is(err, ErrBusy) {
			status = store.TurnCancelled
		}
		_ = e.store.FinishTurn(turn.ID, status, "", err.Error())
		e.finishScheduledRun(turn, status, "", err.Error())
		return nil, err
	}
	if admitAtClaim {
		admitted = true
		e.recordAccountProfile(threadID, turn)
		if err := e.store.IndexThread(threadID); err != nil {
			e.logPersistFailure("could not index admitted turn input", err, "thread", threadID)
		}
		if in.newScheduleThread != nil {
			e.reindex(threadID)
		}
		if !in.ContinueGoal && !in.ContinueSchedule && !in.ImplementPlan && hasOpenGoal(th) {
			resetGoalBudget(e, th)
		}
	}
	if in.planImplementation != nil {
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
