package engine

import (
	"context"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/LubyRuffy/eino-swarm/internal/tools"
	"github.com/cloudwego/eino/components/tool"
)

type managerRunSetup struct {
	memoryWrites            *memoryWriteScope
	thread                  *store.Thread
	audience                historyAudience
	instruction             string
	tools                   []tool.BaseTool
	execSessions            *tools.ManagedExecSessions
	adaptiveExecObservation bool
}

// prepareManagerRun builds the initial prompt and ordered manager tools. The
// caller owns the exec sessions for the entire manager run, including retries.
func (rt *runtime) prepareManagerRun(ctx context.Context, turn *store.Turn, reg *swarm.Registry, toolset *tools.Set, pc *projectContext,
	resumed bool, setup *managerRunSetup,
) error {
	e := rt.engine
	// An unknown mode must never default to a writable manager surface.
	th, err := e.store.GetThreadContext(ctx, rt.threadID)
	if err != nil {
		return err
	}
	if turn.PlanModeAtStart != nil && *turn.PlanModeAtStart != th.PlanMode {
		return store.ErrPlanChanged
	}
	humanReply, err := e.pausedGoalAnswerSection(th, turn)
	if err != nil {
		return err
	}
	audience := historyForManager
	if report, _, failure := e.historyAnswerMode(turn); failure != nil {
		return failure
	} else if report {
		audience = historyForManagerReport
	}
	executionGuidance := ""
	if e.cfg.SwarmSnapshot().IncrementalExecution && !th.PlanMode {
		executionGuidance = incrementalExecutionInstruction
	}
	managedExecIndex := rt.managedExecToolIndex(turn, th, toolset, resumed)
	planning := th.PlanMode
	coordination := taskCoordinationPrompt
	if planning {
		coordination = planCoordinationPrompt
	}
	extra := managerExtra(e.cfg, th, pc, e.scheduleLines(rt.threadID, planning))
	implementing := !planning && rt.recordingPlanImplement()
	approved, err := activePlanQuery(th, turn, implementing)
	if err != nil {
		return err
	}
	if implementing {
		extra = JoinPromptSections(extra, planSection(false, approved))
	}
	tail := applyAccountInstruction(extra, e.pool.AccountInstruction(turn.ProviderID))
	instruction := managerPrompt(toolset, JoinPromptSections(historyPrompt(toolset, audience), coordination, executionGuidance,
		tail, humanReply, rt.finalGoalWorkerSection(th), e.taskPanelInstruction(planning), toolset.TaskFileInstruction),
		managerPromptOptions{scheduledWait: !planning, managedExec: managedExecIndex >= 0})
	// Fresh slice: pc.managerTools may return the workspace toolset's
	// backing array, and appending complete_goal / block_goal in place
	// would hand them to every sub-agent.
	managerTools := append([]tool.BaseTool(nil), pc.managerTools(toolset)...)
	if !planning && pc.memoryLive() && !pc.library && toolset != nil {
		setup.memoryWrites = e.turnMemoryScope(th.ID, turn.ID, pc, false)
		if err := setup.memoryWrites.bindTaskWrites(ctx, managerTools[len(toolset.Tools):]); err != nil {
			return err
		}
	}
	if managedExecIndex >= 0 {
		settings := e.cfg.Snapshot().Tools
		setup.adaptiveExecObservation = settings.IsEnabled(adaptiveExecObservationOption) && !settings.IsDisabled(adaptiveExecObservationOption)
		execSessions := tools.NewManagedExecSessions(ctx)
		setup.execSessions = execSessions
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
		managerTools = append(managerTools, ProposePlanTool(rt.planProposer(th.PlanMarkdown)))
	} else if pc != nil && pc.project != nil &&
		th.ProjectID == pc.project.ID && turn.ProjectID == pc.project.ID &&
		!turn.GoalContinue && !turn.ScheduleContinue && turn.ScheduleRunID == "" &&
		!turn.GraphReplay && !turn.ImageCommand {
		managerTools = append(managerTools, e.projectDescriptionTool(pc.project, turn))
	}
	if imageTool := rt.imageTool(ctx, th, turn, audience); imageTool != nil {
		managerTools = append(managerTools, imageTool)
	}
	// Answering or implementing a plan while a goal is paused cannot
	// complete it or replace that pause with a model-declared block.
	if pursuingGoal(th) && !pausedStandingGoal(th) && !planning {
		tid := rt.threadID
		if th.GoalVerificationSeq == 0 {
			progress, err := e.store.LatestGoalProgress(ctx, tid)
			if err != nil {
				return err
			}
			instruction = JoinPromptSections(instruction, goalProgressSection(progress))
			scope := goalTurnScopeForThread(th, turn.ID)
			scope.ClaimedPrompt = claimedWakePrompt(turn)
			managerTools = append(managerTools, &goalProgressTool{e: e, reg: reg, scope: *scope, revision: progress.GoalSeq})
		}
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
	if !planning {
		managerTools = append(managerTools, rt.managerScheduleTools(turn)...)
	}
	managerTools = append(managerTools, rt.managerTaskTools(turn, planning)...)
	if delegate := e.desktopPeerDelegate(turn, planning, reg, toolset); delegate != nil {
		managerTools = append(managerTools, delegate)
	}
	managerTools = append(managerTools, e.taskPanelTools(turn, toolset, planning)...)
	setup.thread, setup.audience, setup.instruction, setup.tools = th, audience, instruction, managerTools
	return nil
}
