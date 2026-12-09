package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/mcpclient"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/LubyRuffy/eino-swarm/internal/tools"
	"github.com/LubyRuffy/eino-swarm/internal/workerstate"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
)

// limitStopError is the turn ending because the human declined to extend
// past the manager's tool-round cap. Distinct from eino's NodeRunError so
// the transcript can say what happened without looking like a crash.
type limitStopError struct {
	Used   int
	Reason string
}

func (e limitStopError) Error() string {
	if e.Reason == "workers_uncollected" {
		return "stopped before collecting worker results"
	}
	return fmt.Sprintf("stopped after %d tool rounds", e.Used)
}

func isLimitStop(err error) bool {
	var stop limitStopError
	return errors.As(err, &stop)
}

// isMaxIterations reports whether err is eino's ReAct cap, including the
// NodeRunError wrapper the graph puts around the preprocessor failure.
func isMaxIterations(err error) bool {
	if err == nil || isHostedStreamFailure(err) {
		return false
	}
	if errors.Is(err, adk.ErrExceedMaxIterations) {
		return true
	}
	return strings.Contains(err.Error(), adk.ErrExceedMaxIterations.Error())
}

func (rt *runtime) runManager(ctx context.Context, turn *store.Turn, reg *swarm.Registry,
	acc *accumulator, toolset *tools.Set, pc *projectContext, messages []adk.Message, resumed bool,
	snapshots ...*restoreSnapshot,
) (_ swarm.RunResult, failureErr error) {
	e := rt.engine
	// Bind the actual owner before restoring or spawning workers. A worker may
	// outlive this manager check and must keep this original turn identity.
	ctx = withHistoryReadOwner(ctx, turn.ThreadID, turn.ID)
	ctx = e.goalVerificationExecContext(ctx, turn.ThreadID)
	ctx = rt.withMCPExecution(ctx, reg)
	ownerCtx := ctx
	ctx, release := mcpclient.WatchExecution(ctx)
	defer func() {
		release()
		if failure := mcpclient.AwaitExecutionFailure(ownerCtx); failure != nil {
			failureErr = failure
		}
	}()
	if failure := mcpclient.ExecutionFailure(ctx); failure != nil {
		return swarm.RunResult{}, failure
	}
	ctx = e.bindRemoteToolRoutes(ctx, turn.ID)
	rt.mu.Lock()
	paused := rt.restartCap
	rt.restartCap = nil
	rt.mu.Unlock()
	pending, restoredAnswer, restoreFailure := e.restorePendingScheduleAnswer(turn)
	if restoreFailure != nil {
		return swarm.RunResult{}, restoreFailure
	}
	delivery, deferredAtCap := invalidScheduleAnswerDelivery(pending)
	if delivery != scheduleDeliveryNormal {
		if _, owner := rt.workerOwner(); owner != "" {
			delivery = scheduleDeliveryNormal
		} else if paused != nil && paused.CapReason == "classification_deferred" && (paused.CapDecision == nil || *paused.CapDecision) {
			paused = nil
		}
	}
	proceed := true
	collectionPause, _, stateErr := e.workerCollectionWaitState(turn, snapshots...)
	if stateErr != nil {
		return swarm.RunResult{}, stateErr
	}
	// Durable tail decisions supersede an older handoff checkpoint.
	if paused != nil && paused.Pause == "worker_collection" && collectionPause == nil {
		paused = nil
	}
	if collectionPause != nil && collectionPause.Decision != nil {
		proceed = *collectionPause.Decision
	} else if collectionPause != nil && (paused == nil || paused.CapDecision == nil) {
		if err := rt.restorePendingScheduleWorkers(ctx, reg); err != nil {
			return swarm.RunResult{}, err
		}
		// A stored human card for this same running generation does not watch
		// completion. Clear that card only, then wait; the ordinary wake stays spent.
		var settled bool
		var err error
		messages, settled, err = rt.settleOpenFinalGoalPause(ctx, turn, reg, collectionPause, messages)
		if err != nil {
			return swarm.RunResult{}, err
		}
		if !settled {
			proceed, _, err = rt.waitForWorkerCollection(ctx, turn, reg, collectionPause)
			if err != nil {
				return swarm.RunResult{}, err
			}
		}
		snapshots = nil
	} else if paused != nil {
		if paused.CapDecision != nil {
			proceed = *paused.CapDecision
		} else {
			proceed = rt.waitToExtendReason(ctx, turn, paused.CapUsed, paused.CapExtend, pauseReason(paused.CapReason))
			// A new human continuation is later work, outside the startup
			// snapshot. Read its durable allowance receipt from the live log.
			snapshots = nil
		}
	}
	if !proceed {
		if ctx.Err() != nil {
			return swarm.RunResult{}, ctx.Err()
		}
		used := 0
		if paused != nil {
			used = paused.CapUsed
		} else if collectionPause != nil {
			used = collectionPause.Limit
		}
		reason := ""
		if collectionPause != nil {
			reason = "workers_uncollected"
		}
		return swarm.RunResult{}, limitStopError{Used: used, Reason: reason}
	}
	var th *store.Thread
	if got, err := e.store.GetThread(rt.threadID); err == nil {
		th = got
	}
	humanReply, err := e.pausedGoalAnswerSection(th, turn)
	if err != nil {
		return swarm.RunResult{}, err
	}
	audience := historyForManager
	if report, _, failure := e.historyAnswerMode(turn); failure != nil {
		return swarm.RunResult{}, failure
	} else if report {
		audience = historyForManagerReport
	}
	executionGuidance := ""
	if e.cfg.SwarmSnapshot().IncrementalExecution && (th == nil || !th.PlanMode) {
		executionGuidance = incrementalExecutionInstruction
	}
	managedExecIndex := rt.managedExecToolIndex(turn, th, toolset, resumed)
	planning := th != nil && th.PlanMode
	tail := applyAccountInstruction(managerExtra(e.cfg, th, pc, e.scheduleLines(rt.threadID)), e.pool.AccountInstruction(turn.ProviderID))
	instruction := managerPrompt(toolset, JoinPromptSections(historyPrompt(toolset, audience), taskCoordinationPrompt, executionGuidance,
		tail, humanReply, rt.finalGoalWorkerSection(th), e.taskPanelInstruction(planning), toolset.TaskFileInstruction),
		managerPromptOptions{scheduledWait: true, managedExec: managedExecIndex >= 0})
	// Fresh slice: pc.managerTools may return the workspace toolset's
	// backing array, and appending complete_goal / block_goal in place
	// would hand them to every sub-agent.
	managerTools := append([]tool.BaseTool(nil), pc.managerTools(toolset)...)
	var execSessions *tools.ManagedExecSessions
	var adaptiveExecObservation bool
	if managedExecIndex >= 0 {
		settings := e.cfg.Snapshot().Tools
		adaptiveExecObservation = settings.IsEnabled(adaptiveExecObservationOption) && !settings.IsDisabled(adaptiveExecObservationOption)
		execSessions = tools.NewManagedExecSessions(ctx)
		defer func() {
			if err := execSessions.Close(); err != nil {
				e.log.Warn("could not close background exec", "turn", turn.ID, "err", err)
			}
		}()
		managerTools[managedExecIndex] = tools.ManagedExec(managerTools[managedExecIndex], execSessions)
		managerTools = append(managerTools, execSessions.ObservationTools()...)
	}
	if e.graphEnabled(turn) {
		readOnly := planning || turn.GraphReadOnly
		managerTools = append(managerTools, e.graphTools(turn, readOnly)...)
		guidance := graphReadOnlyGuidance
		if !readOnly {
			guidance = graphWriteGuidance
		}
		instruction = JoinPromptSections(instruction, guidance)
	}
	if planning {
		managerTools = dropPlanMutatingManagerTools(managerTools)
		tid := rt.threadID
		managerTools = append(managerTools, ProposePlanTool(func(markdown string) (string, error) {
			return e.proposePlanJSON(tid, markdown)
		}))
	} else if th != nil && pc != nil && pc.project != nil &&
		th.ProjectID == pc.project.ID && turn.ProjectID == pc.project.ID &&
		!turn.GoalContinue && !turn.ScheduleContinue {
		managerTools = append(managerTools, e.projectDescriptionTool(pc.project, turn))
	}
	if imageTool := rt.imageTool(ctx, th, turn, audience); imageTool != nil {
		managerTools = append(managerTools, imageTool)
	}
	if pursuingGoal(th) && !planning {
		tid := rt.threadID
		managerTools = append(managerTools,
			e.storedGoalCompletionTool(tid, turn.ID, reg),
			BlockGoalTool(func(reason string) (string, error) {
				return e.blockGoalJSON(tid, reason)
			}),
			ReopenGoalTool(func(reason string) (string, error) {
				return e.reopenGoalJSON(tid, reason)
			}),
		)
	}
	managerTools = append(managerTools, AskUserTool(rt.waitAsk))
	managerTools = append(managerTools, rt.managerScheduleTools(turn)...)
	managerTools = append(managerTools, rt.managerTaskTools(turn)...)
	if delegate := e.desktopPeerDelegate(turn, planning, reg, toolset); delegate != nil {
		managerTools = append(managerTools, delegate)
	}
	managerTools = append(managerTools, e.taskPanelTools(turn, toolset, planning)...)
	budget := e.cfg.SwarmSnapshot().ManagerIterations()
	if pursuingGoal(th) && !pausedStandingGoal(th) {
		budget = e.cfg.SwarmSnapshot().GoalSessionIterations()
	}
	used := 0
	if collectionPause != nil {
		used = collectionPause.Limit
	}
	modelRetries := 0
	overflowRetries := 0
	forceCompact := false
	answerContinued, answerStateErr := e.scheduleAnswerContinued(turn, snapshots...)
	if answerStateErr != nil {
		return swarm.RunResult{}, answerStateErr
	}
	completionReceipts, completionStateErr := e.managerCompletionReceipts(turn, snapshots...)
	if completionStateErr != nil {
		return swarm.RunResult{}, completionStateErr
	}
	collectionContinued := completionReceipts.workerCollection
	scheduleContinued := completionReceipts.scheduledEmpty
	var res swarm.RunResult
	var runErr error
	var recoveryModel model.BaseChatModel
	completeRecoveryInput := false
	repairFinal := false
	restoredFinalRepair := resumed && completionReceipts.visibleFinal
	// A recorded repair may already have reached the provider. Admit a
	// saved visible candidate without making another model request.
	if restoredFinalRepair && delivery == scheduleDeliveryNormal && (restoredAnswer == nil || strings.TrimSpace(restoredAnswer.Final) == "") {
		return res, errEmptyVisibleFinal
	}
	if pending != nil && pending.State == "deferred" {
		if delivery == scheduleDeliveryNormal {
			messages, budget, err = rt.continueAfterDeferredAnswer(ctx, turn, reg, swarm.RunResult{}, messages, used, budget, paused != nil && proceed)
			if err != nil {
				return res, err
			}
		} else if deferredAtCap {
			if paused != nil {
				used, budget = paused.CapUsed, paused.CapExtend
			} else if !rt.waitToExtend(ctx, turn, budget, budget, reg) {
				if ctx.Err() != nil {
					return res, ctx.Err()
				}
				return res, limitStopError{Used: budget}
			} else {
				used = budget
			}
			if err := rt.rejectPendingScheduleAnswer(turn, pending); err != nil {
				return res, err
			}
			delivery = scheduleDeliveryNormal
		} else {
			if err := rt.restorePendingScheduleWorkers(ctx, reg); err != nil {
				return res, err
			}
			messages = rt.rewriteScheduleInput(turn, res, messages)
		}
		pending = nil
	}
	graphRetry := e.newGraphWriteRetry(turn)
	noteUsage := e.managerNoteActivation(pc)
	for {
		if delivery != scheduleDeliveryNormal && reg.HasPendingSteers() {
			messages = append(withoutScheduleAnswerRewriteCue(messages), reg.TakePendingSteerMessages()...)
			delivery = scheduleDeliveryNormal
		}
		if restoredAnswer != nil {
			delivery = restoredAnswer.Delivery
		}
		finalAnswerOnly := repairFinal || restoredAnswer != nil && restoredFinalRepair || delivery == scheduleDeliveryRewrite
		repairFinal = false
		var modelRounds atomic.Int32
		answer := newManagerAnswerBuffer(acc)
		answer.historyScope = historyScopeFromTools(toolset)
		answer.delivery = delivery
		var candidate *pendingScheduleAnswer
		var row *store.PendingScheduleAnswer
		if restoredAnswer != nil {
			row, candidate = pending, restoredAnswer
			pending, restoredAnswer = nil, nil
			answer.id = candidate.AnswerID
			res = swarm.RunResult{Final: candidate.Final, Transcript: candidate.Transcript}
			reg.SetHistory(res.Transcript)
			if err := rt.restorePendingScheduleWorkers(ctx, reg); err != nil {
				return answer.reject(res), err
			}
			runErr = nil
			if candidate.MaxIterations {
				runErr = adk.ErrExceedMaxIterations
			}
		} else if delivery == scheduleDeliveryFallback {
			res, runErr = answer.scheduleFallback(turn, messages, audience == historyForManagerReport), nil
		} else {
			restore, planted := rt.takeWorkerRestore()
			answer.admitCommentary = func(note swarm.Notification, prefix []string) bool {
				policyCtx, endPolicy := rt.scheduleAnswerContext(ctx, reg)
				defer endPolicy()
				return e.admitManagerCommentary(policyCtx, turn, acc.event(note, note.Kind.String()), prefix)
			}
			middlewares := append(e.autoCompactHandlers(rt.threadID, turn.ID, th, forceCompact), answer)
			middlewares = append(middlewares, e.graphContextHandlers(turn)...)
			if noteUsage != nil {
				middlewares = append(middlewares, noteUsage)
			}
			if execSessions != nil {
				middlewares = append(middlewares,
					&managedExecDelivery{sessions: execSessions, adaptive: adaptiveExecObservation, reg: reg, acc: acc},
					&modelRequestCloseout{pool: e.pool, providerID: turn.ProviderID})
			}
			offer := e.liveToolOffer()
			if graphRetry != nil {
				middlewares = append(middlewares, graphRetry)
				offer.omitFromModel = graphRetry.omitFromModel
			}
			// Last, so a switch flipped during this turn still reaches this request.
			middlewares = append(middlewares, offer)
			answerCtx := context.WithValue(ctx, scheduleAnswerBufferContextKey{}, answer)
			runInstruction := instruction
			if completeRecoveryInput {
				// The captured input already contains every system instruction in
				// its actual order. Do not prepend a second constructed system.
				runInstruction = ""
			}
			runConfig := swarm.RunConfig{
				Model: recoveryModel, Instruction: runInstruction, Messages: messages, ManagerTools: managerTools, MaxIterations: budget,
				CaptureReasoningRecoveryInput: e.cfg.SwarmSnapshot().RecoverReasoningOutputLimit,
				RestoreWorkers:                restore, FinishedWorkers: planted, ManagerMiddlewares: middlewares,
				ManagerForkContextFilter: withoutPendingManagerProse, OrderManagerCommentary: true,
				FinalAnswerOnly: finalAnswerOnly,
			}
			if recoveryModel == nil {
				if builder := reg.WorkerConfiguration().ModelBuilder; builder != nil {
					runConfig.Model = builder(swarm.DefaultManagerID, swarm.DefaultManagerID)
				}
			}
			if finalAnswerOnly {
				runConfig.Model = provider.WithoutBuiltinTools(runConfig.Model)
			} else {
				runConfig.Model = provider.WithResponsesContinuation(runConfig.Model, &rt.responses)
			}
			endRewrite := func() {}
			if delivery == scheduleDeliveryRewrite {
				answerCtx, endRewrite = rt.scheduleAnswerContext(answerCtx, reg)
			}
			res, runErr = reg.RunWith(answerCtx, runConfig, swarm.Callback(func(n swarm.Notification) {
				if n.Kind == swarm.NotifyGenerationStarted && isManagerAgent(n.AgentID) {
					modelRounds.Add(1)
				}
				if execSessions != nil && n.Kind == swarm.NotifyToolResult && isManagerAgent(n.AgentID) && execSessions.IsProvisional(n.ToolCallID, n.Text) {
					// The tool response wakes the model, but the UI and durable
					// orphan scan must still see the command as in flight.
					return
				}
				answer.onNotify(n)
			}))
			endRewrite()
		}
		recoveryModel = nil
		completeRecoveryInput = false
		forceCompact = false
		rounds := int(modelRounds.Load())
		used += rounds
		if ctx.Err() != nil {
			return answer.reject(res), ctx.Err()
		}
		if failure := mcpclient.ExecutionFailure(ctx); failure != nil {
			return answer.reject(res), failure
		}
		if execSessions != nil && (runErr == nil || isMaxIterations(runErr)) && execSessions.Pending() {
			// A final answer based on a running receipt cannot settle the
			// original tool call. Let the process notify the engine first.
			res = answer.reject(res)
			reg.SetHistory(res.Transcript)
			receipts, err := waitForManagedExec(ctx, reg, execSessions)
			messages = nextManagerMessages(res, messages, nil)
			if len(receipts) > 0 {
				messages = spliceManagedExecReceipts(messages, receipts)
				res.Transcript = messages
				reg.SetHistory(messages)
				publishManagedExecReceipts(acc, receipts)
				messages = append(messages, runtimeUserMessage(managedExecCompletionCue))
			}
			if err != nil {
				return res, err
			}
			messages = append(messages, reg.TakePendingSteerMessages()...)
			reg.SetHistory(messages)
			if len(receipts) > 0 {
				// Receipt delivery starts a new ReAct slice, but the manager
				// still owes the rounds already spent in this allowance.
				budget -= rounds
			}
			if isMaxIterations(runErr) || budget <= 0 {
				extend := e.cfg.SwarmSnapshot().ManagerIterations()
				if !rt.waitToExtend(ctx, turn, used, extend) {
					if ctx.Err() != nil {
						return res, ctx.Err()
					}
					return res, limitStopError{Used: used}
				}
				budget = extend
			}
			continue
		}
		var failure *scheduleAnswerError
		var evidence []store.Schedule
		admitted := row != nil && row.State == "accepted"
		if !admitted && (runErr == nil || isMaxIterations(runErr)) {
			failure = answer.reportError()
			if failure == nil {
				if row == nil {
					res, failure = answer.prepareHistoryAnswer(ctx, turn, toolset, res, runErr)
					if failure == nil {
						reg.SetHistory(res.Transcript)
						var progress []store.Event
						if runErr == nil {
							var event *store.Event
							event, failure = rt.workerProgressEvent(turn, reg, res.Final)
							if event != nil {
								progress = append(progress, *event)
							}
						}
						if failure == nil {
							row, failure = answer.prepare(turn, res, runErr, progress...)
						}
					}
					if failure == nil {
						candidate, failure = decodeRestoredScheduleAnswer(turn, row)
					}
				}
				if failure == nil {
					policyCtx, endPolicy := rt.scheduleAnswerContext(ctx, reg)
					failure = e.verifyPendingHistoryAnswer(policyCtx, turn, candidate)
					if failure == nil {
						evidence, failure = rt.verifyPendingScheduleFinal(policyCtx, turn, row, candidate)
					}
					endPolicy()
				}
			}
		} else if !admitted {
			res = answer.reject(res)
			reg.SetHistory(res.Transcript)
		}
		// A human Interrupt Injection cancels the epoch, not this ctx. The
		// generate can die with context.Canceled while the turn is still live;
		// stitch unread steering and keep going. Stop still hits ctx above.
		preempted := reg.TakePreempt()
		invalidExhausted := row != nil && row.State == "deferred" && scheduleAnswerDeferralDetail(row) == "invalid"
		superseded := failure != nil && failure.Code == "answer_superseded"
		if (invalidExhausted || delivery != scheduleDeliveryNormal) && reg.HasPendingSteers() {
			superseded = true
		}
		if !admitted && (preempted || superseded) && (runErr == nil || isPreemptRunError(runErr)) {
			if runErr != nil || reg.HasPendingSteers() {
				if err := rt.rejectPendingScheduleAnswer(turn, row); err != nil {
					return answer.reject(res), err
				}
				res = answer.reject(res)
				reg.SetHistory(res.Transcript)
				messages = stitchManagerToolResults(
					nextManagerMessages(res, messages, reg.TakePendingSteerMessages()),
					rt.engine.managerToolResults(turn.ID),
				)
				messages = dropTrailingIncompleteToolCalls(messages)
				if delivery != scheduleDeliveryNormal {
					messages = withoutScheduleAnswerRewriteCue(messages)
				}
				delivery = scheduleDeliveryNormal
				continue
			}
		}
		if delivery == scheduleDeliveryRewrite && runErr != nil {
			messages = rt.rewriteScheduleInput(turn, answer.reject(res), messages)
			delivery = scheduleDeliveryFallback
			continue
		}
		if finalAnswerOnly {
			if strings.TrimSpace(res.Final) == "" {
				if err := rt.rejectPendingScheduleAnswer(turn, row); err != nil {
					return answer.reject(res), err
				}
				if runErr != nil {
					return answer.reject(res), runErr
				}
				return answer.reject(res), errEmptyVisibleFinal
			}
			if runErr != nil {
				return answer.reject(res), runErr
			}
		}
		discardedAtCap := false
		if !admitted && failure != nil && failure.Code == "classification_deferred" && (!finalAnswerOnly || delivery == scheduleDeliveryRewrite || invalidExhausted) {
			res = answer.reject(res)
			reg.SetHistory(res.Transcript)
			// A report can yield before this answer's own verification. That
			// unexamined answer must not regain execution priority on restart.
			if row != nil && row.State == "pending" {
				if err := rt.rejectPendingScheduleAnswer(turn, row); err != nil {
					return res, err
				}
			}
			_, owner := rt.workerOwner()
			switch {
			case delivery == scheduleDeliveryRewrite:
				messages = rt.rewriteScheduleInput(turn, res, messages)
				delivery = scheduleDeliveryFallback
				continue
			case invalidExhausted && owner == "":
				discardedAtCap = isMaxIterations(runErr)
				if !discardedAtCap {
					messages = rt.rewriteScheduleInput(turn, res, messages)
					budget -= rounds
					delivery = scheduleDeliveryRewrite
					if budget <= 0 {
						delivery = scheduleDeliveryFallback
					}
					if workers := rt.uncollectedWorkers(reg); len(workers) != 0 {
						delivery = scheduleDeliveryNormal
						messages = append(messages, runtimeUserMessage(workerCollectionStateCue(reg.PendingAgents())))
						discardedAtCap = budget <= 0
					}
					if !discardedAtCap {
						continue
					}
					runErr = adk.ErrExceedMaxIterations
				}
			default:
				messages, budget, err = rt.continueAfterDeferredAnswer(ctx, turn, reg, res, messages, used, budget, false)
				if err != nil {
					return res, err
				}
				continue
			}
		}
		// Existing completion eligibility precedes answer admission. A failed
		// scheduled check is not an ordinary successful final with worker debt.
		if !admitted && runErr == nil && turn.ScheduleContinue && failure == nil {
			events, err := e.store.ListTurnEvents(turn.ID)
			if err != nil {
				res = answer.reject(res)
				reg.SetHistory(res.Transcript)
				return res, fmt.Errorf("read scheduled check evidence: %w", err)
			}
			if !scheduledOutputRecorded(events, res.Final) {
				if err := rt.rejectPendingScheduleAnswer(turn, row); err != nil {
					return answer.reject(res), err
				}
				res = answer.reject(res)
				reg.SetHistory(res.Transcript)
				if scheduleContinued {
					return res, errors.New("scheduled check ended without returning text, executing a tool or reporting its result")
				}
				if err := rt.recordScheduledEmptyCorrection(ctx, turn); err != nil {
					return res, err
				}
				scheduleContinued = true
				messages = append(nextManagerMessages(res, messages, reg.TakePendingSteerMessages()),
					runtimeUserMessage(scheduleCompletionCue))
				continue
			}
		}
		var progress []swarm.PendingAgent
		if candidate != nil {
			progress = progressWorkers(candidate.Events)
		}
		if !discardedAtCap && (runErr == nil || isMaxIterations(runErr)) {
			if failure == nil && !admitted {
				if ctx.Err() != nil {
					return answer.reject(res), ctx.Err()
				}
				// The policy call can outlive removal of the last goal/wake.
				// Recheck actual ownership and collection after it, before any
				// candidate prose is visible as a successful completion.
				if got, err := e.store.GetThread(rt.threadID); err == nil {
					th = got
				}
				if runErr == nil {
					if workers := rt.uncollectedWorkers(reg); len(workers) > 0 && !sameWorkerProgress(progress, workers) {
						delivery = scheduleDeliveryNormal
						ids := make([]string, 0, len(workers))
						for _, worker := range workers {
							ids = append(ids, worker.AgentID)
						}
						if err := rt.rejectPendingScheduleAnswer(turn, row); err != nil {
							return answer.reject(res), err
						}
						res = answer.reject(res)
						reg.SetHistory(res.Transcript)
						// There is no later automatic turn to park this running
						// generation, and one ordinary wake cannot cover the
						// generation created by the next resume.
						if rt.finalGoalContinuation(th) && allKnownRunning(workers) {
							if err := waitForFinalGoalWorkers(ctx, reg, workers); err != nil {
								return res, err
							}
							messages = append(nextManagerMessages(res, messages, reg.TakePendingSteerMessages()), runtimeUserMessage(workerCollectionStateCue(reg.PendingAgents())))
							continue
						}
						if collectionContinued {
							extend := e.cfg.SwarmSnapshot().ManagerIterations()
							pause, err := rt.newWorkerCollectionPause(turn, workers, used, extend)
							if err != nil {
								return res, err
							}
							proceed, _, err := rt.waitForWorkerCollection(ctx, turn, reg, pause)
							if err != nil {
								return res, err
							}
							if !proceed {
								if ctx.Err() != nil {
									return res, ctx.Err()
								}
								return res, limitStopError{Used: used, Reason: "workers_uncollected"}
							}
							budget = extend
							// Both automatic and human decisions have already consumed
							// their durable allowance before returning from the wait.
							messages = append(nextManagerMessages(res, messages, reg.TakePendingSteerMessages()), runtimeUserMessage(workerCollectionStateCue(reg.PendingAgents())))
							continue
						}
						if err := rt.recordWorkerCollectionRetry(turn, ids); err != nil {
							return res, err
						}
						collectionContinued = true
						messages = append(nextManagerMessages(res, messages, reg.TakePendingSteerMessages()), runtimeUserMessage(workerCollectionStateCue(reg.PendingAgents())))
						continue
					}
					if canRepairVisibleFinal(turn, th, res) {
						if _, owner := rt.workerOwner(); owner == "" && hasCollectedWorkerResult(reg, turn.ID) {
							if err := rt.rejectPendingScheduleAnswer(turn, row); err != nil {
								return answer.reject(res), err
							}
							res = answer.reject(res)
							if budget <= rounds {
								return res, errEmptyVisibleFinal
							}
							if err := rt.claimVisibleFinalRepair(ctx, turn); err != nil {
								return res, err
							}
							res.Transcript = res.Transcript[:len(res.Transcript)-1]
							messages = stitchManagerToolResults(nextManagerMessages(res, messages, nil), e.managerToolResults(turn.ID))
							messages = append(messages, runtimeUserMessage(visibleFinalCue))
							messages = append(messages, reg.TakePendingSteerMessages()...)
							reg.SetHistory(messages)
							repairFinal = true
							continue
						}
					}
				}
				var history *store.HistoryEvidence
				if candidate.HistoryReport != nil {
					history = &candidate.HistoryReport.Evidence
				}
				failure = e.admitScheduleAnswerWithHistory(turn.ThreadID, turn.ID, evidence, candidate.Events, history, row.ID)
			}
			if failure != nil {
				res = answer.reject(res)
				reg.SetHistory(res.Transcript)
				if ctx.Err() != nil {
					return res, ctx.Err()
				}
				if err := rt.rejectPendingScheduleAnswer(turn, row); err != nil {
					return res, err
				}
				// A steer can arrive after the earlier epoch check, immediately
				// before atomic admission. It supersedes this candidate without
				// spending the allowance for a false scheduling assertion.
				if failure.Code == "answer_superseded" {
					messages = stitchManagerToolResults(
						nextManagerMessages(res, messages, reg.TakePendingSteerMessages()),
						e.managerToolResults(turn.ID),
					)
					messages = dropTrailingIncompleteToolCalls(messages)
					if delivery != scheduleDeliveryNormal {
						messages = withoutScheduleAnswerRewriteCue(messages)
					}
					delivery = scheduleDeliveryNormal
					continue
				}
				if finalAnswerOnly && delivery != scheduleDeliveryRewrite {
					return res, failure
				}
				// Infrastructure/storage refusal is not a finding about the
				// manager's claim and cannot authorize repeating its tools.
				if failure.Code != "no_matching_schedule" && failure.Code != "schedule_state_changed" && !isHistoryAnswerCorrection(failure) {
					return res, failure
				}
				if answerContinued {
					if delivery == scheduleDeliveryRewrite {
						messages = rt.rewriteScheduleInput(turn, res, messages)
						delivery = scheduleDeliveryFallback
						continue
					}
					return res, failure
				}
				answerContinued = true
				if err := rt.recordScheduleAnswerRetry(turn, failure); err != nil {
					return res, err
				}
				var cue string
				if isHistoryAnswerCorrection(failure) {
					cue = historyAnswerCorrectionCue
				} else {
					cue = failure.correctionCue()
				}
				messages = append(nextManagerMessages(res, messages, reg.TakePendingSteerMessages()), runtimeUserMessage(cue))
				if delivery == scheduleDeliveryRewrite {
					budget -= rounds
					if budget <= 0 {
						delivery = scheduleDeliveryFallback
					}
				}
				continue
			}
			res = answer.accept(res)
			reg.SetHistory(res.Transcript)
			if len(progress) > 0 {
				if err := rt.waitAfterWorkerProgress(ctx, reg, progress); err != nil {
					return res, err
				}
				budget -= rounds
				if budget <= 0 {
					extend := e.cfg.SwarmSnapshot().ManagerIterations()
					if !rt.waitToExtend(ctx, turn, used, extend, reg) {
						if ctx.Err() != nil {
							return res, ctx.Err()
						}
						return res, limitStopError{Used: used}
					}
					budget = extend
				}
				messages = append(nextManagerMessages(res, messages, nil), runtimeUserMessage(workerProgressCue))
				messages = append(messages, reg.TakePendingSteerMessages()...)
				continue
			}
		}
		if !isMaxIterations(runErr) {
			if budget > rounds && rt.claimReasoningOutputRecovery(ctx, turn, th, runErr) {
				var capped *swarm.ReasoningOutputLimit
				_ = errors.As(runErr, &capped)
				effort := e.cfg.SwarmSnapshot().ReasoningOutputRecoveryEffort
				if !resumed && used == 1 && turn.ReasoningEffort == "" && effort != "" {
					if build := reg.WorkerConfiguration().ModelBuilder; build != nil {
						recoveryModel = provider.WithFirstRequestReasoningEffort(build(swarm.DefaultManagerID, swarm.DefaultManagerID), effort)
					}
				}
				// This generation's independent input includes earlier tool effects
				// but none of its exhausted reasoning. Retain the original call IDs
				// and live session owner; do not synthesize dangling tool failures.
				recovery := answer.reject(swarm.RunResult{Transcript: capped.RecoveryInput})
				messages = append(recovery.Transcript, runtimeUserMessage(reasoningOutputRecoveryCue))
				messages = append(messages, reg.TakePendingSteerMessages()...)
				reg.SetHistory(messages)
				budget -= rounds
				completeRecoveryInput = true
				continue
			}
			if runErr != nil && th != nil && isContextOverflow(runErr) && overflowRetries < 1 {
				// A ceiling that does not move is still a prompt that did not
				// fit: the request asked for max_tokens on top of the input.
				// Fold once and retry. Sending the same messages again is how
				// the 400 repeats on the next scheduled check.
				_ = e.learnContextCeiling(th.ProviderID, th.Model, runErr, promptTokenCount(messages))
				overflowRetries++
				forceCompact = true
				e.record(store.Event{
					ThreadID: turn.ThreadID, TurnID: turn.ID,
					Kind: KindModelRetry, AgentID: swarm.DefaultManagerID,
					Text: `{"attempt":1,"cap":1,"reason":"` + modelRetryReasonContextOverflow + `"}`,
				})
				continue
			}
			if runErr != nil && isRetryableModelError(runErr) && modelRetries < modelErrorRetries {
				modelRetries++
				rt.recordModelRetry(turn, modelRetries, modelFailureClass(runErr))
				messages = rt.retryManagerRun(turn, res, messages, reg)
				continue
			}
			return res, runErr
		}
		if got, err := e.store.GetThread(rt.threadID); err == nil {
			th = got
		}
		if pursuingGoal(th) && !pausedStandingGoal(th) {
			// eino needs a finite ReAct slice. That is not a /goal
			// session boundary: keep this turn, keep the registry, do
			// not spend goal_max_auto_turns.
			messages = stitchManagerToolResults(
				nextManagerMessages(res, messages, reg.TakePendingSteerMessages()),
				rt.engine.managerToolResults(turn.ID),
			)
			budget = e.cfg.SwarmSnapshot().GoalSessionIterations()
			continue
		}
		if closedStandingGoal(th) {
			// complete_goal / block_goal landed mid-slice. Asking to
			// extend would pop the non-goal confirm card on a turn
			// that already stopped pursuing.
			return res, nil
		}
		extend := e.cfg.SwarmSnapshot().ManagerIterations()
		if !rt.waitToExtend(ctx, turn, used, extend, reg) {
			if ctx.Err() != nil {
				return res, runErr
			}
			return res, limitStopError{Used: used}
		}
		if discardedAtCap {
			if err := rt.rejectPendingScheduleAnswer(turn, row); err != nil {
				return res, err
			}
		}
		messages = nextManagerMessages(res, messages, reg.TakePendingSteerMessages())
		budget = extend
	}
}

// nextManagerMessages feeds the previous transcript back into the next
// ReAct slice. Instruction regenerates the system prompt; unread steers
// land at the end so they are the last thing the manager reads.
func nextManagerMessages(res swarm.RunResult, fallback []adk.Message, extra []*schema.Message) []adk.Message {
	next := messagesWithoutSystem(res.Transcript)
	if len(next) == 0 {
		next = fallback
	}
	if len(extra) == 0 {
		return next
	}
	out := make([]adk.Message, len(next), len(next)+len(extra))
	copy(out, next)
	for _, m := range extra {
		out = append(out, m)
	}
	return out
}

// stitchManagerToolResults puts manager tool_result rows back next to the
// assistant call that produced them. eino's iteration cap is a ChatModel
// preprocessor failure: AfterModel can snapshot the call, then SetHistory
// on the capped next step wipes the wrap-appended results. Without this a
// /goal slice re-reads a stale wait_agents report forever.
func stitchManagerToolResults(msgs []adk.Message, results []store.Event) []adk.Message {
	if len(results) == 0 {
		return msgs
	}
	byID := make(map[string]store.Event, len(results))
	order := make([]string, 0, len(results))
	for _, ev := range results {
		id := strings.TrimSpace(ev.ToolCallID)
		if id == "" {
			continue
		}
		if _, ok := byID[id]; !ok {
			order = append(order, id)
		}
		byID[id] = ev
	}
	if len(byID) == 0 {
		return msgs
	}
	placed := make(map[string]bool, len(byID))
	out := make([]adk.Message, 0, len(msgs)+len(byID))
	for _, m := range msgs {
		if m != nil && m.Role == schema.Tool {
			id := strings.TrimSpace(m.ToolCallID)
			if ev, ok := byID[id]; ok {
				if placed[id] {
					continue
				}
				out = append(out, restoredToolReceipt(ev.Text, id, ev.WorkRecordPayload))
				placed[id] = true
				continue
			}
		}
		out = append(out, m)
		if m == nil || m.Role != schema.Assistant || len(m.ToolCalls) == 0 {
			continue
		}
		for _, tc := range m.ToolCalls {
			id := strings.TrimSpace(tc.ID)
			if id == "" || placed[id] {
				continue
			}
			ev, ok := byID[id]
			if !ok {
				continue
			}
			out = append(out, restoredToolReceipt(ev.Text, id, ev.WorkRecordPayload))
			placed[id] = true
		}
	}
	for _, id := range order {
		if placed[id] {
			continue
		}
		out = append(out, schema.ToolMessage(byID[id].Text, id))
		placed[id] = true
	}
	return out
}

func (e *Engine) managerToolResults(turnID string) []store.Event {
	if e == nil || turnID == "" {
		return nil
	}
	events, err := e.store.ListTurnEvents(turnID)
	if err != nil {
		return nil
	}
	var out []store.Event
	for _, ev := range events {
		if ev.Kind != swarm.NotifyToolResult.String() {
			continue
		}
		if ev.AgentID != "" && ev.AgentID != swarm.DefaultManagerID {
			continue
		}
		out = append(out, ev)
	}
	return out
}

// messagesWithoutSystem drops regenerated prompt instructions while retaining
// the latest runtime roster. Losing that system state after a ReAct slice
// discards the only remaining worker identities after compaction.
func messagesWithoutSystem(msgs []adk.Message) []adk.Message {
	out := make([]adk.Message, 0, len(msgs))
	var roster *schema.Message
	for _, m := range msgs {
		if _, ok := workerstate.Parse(m); ok {
			roster = m
			continue
		}
		if m == nil || m.Role == schema.System {
			continue
		}
		out = append(out, m)
	}
	if roster != nil {
		return append([]adk.Message{roster}, out...)
	}
	return out
}
