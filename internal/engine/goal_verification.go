package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/LubyRuffy/eino-swarm/internal/tools"
	"github.com/cloudwego/eino/compose"
)

const goalVerificationOption = "--verify"

func normalizeGoal(goal string) (string, bool, error) {
	goal = strings.TrimSpace(goal)
	command, err := goalVerificationCommand(goal)
	if err != nil {
		return "", false, err
	}
	if command == "" {
		return clip(goal, goalMaxRunes), false, nil
	}
	if utf8.RuneCountInString(goal) > goalMaxRunes {
		return "", false, fmt.Errorf("engine: a verified goal may use at most %d characters", goalMaxRunes)
	}
	return goal, true, nil
}

func goalVerificationCommand(goal string) (string, error) {
	optionEnd := strings.IndexFunc(goal, unicode.IsSpace)
	if optionEnd < 0 {
		optionEnd = len(goal)
	}
	if goal[:optionEnd] != goalVerificationOption {
		return "", nil
	}
	value := strings.TrimSpace(goal[optionEnd:])
	reader := json.NewDecoder(strings.NewReader(value))
	var command string
	if err := reader.Decode(&command); err == nil {
		objective := value[reader.InputOffset():]
		command = strings.TrimSpace(command)
		first, _ := utf8.DecodeRuneInString(objective)
		if command != "" && !strings.ContainsRune(command, 0) && unicode.IsSpace(first) && strings.TrimSpace(objective) != "" {
			return command, nil
		}
	}
	return "", fmt.Errorf("engine: --verify requires a JSON-quoted command followed by the goal text")
}

func (e *Engine) goalVerificationExecContext(ctx context.Context, threadID string) context.Context {
	return tools.WithExactExecCommand(ctx, func(ctx context.Context, command string) (bool, error) {
		caller, known := swarm.ToolCaller(ctx)
		if !known || caller.AgentID != swarm.DefaultManagerID {
			return false, nil
		}
		goal, err := e.store.ActiveVerifiedGoal(ctx, threadID)
		if err != nil || goal == "" {
			return false, err
		}
		declared, err := goalVerificationCommand(goal)
		return declared == strings.TrimSpace(command), err
	})
}

// The manager middleware observes the entire assistant batch before dispatch.
// Trace may arrive later, so checking Trace alone races a sibling spawn/resume.
func goalManagerCall(ctx context.Context, reg *swarm.Registry, name string) (string, error) {
	caller, known := swarm.ToolCaller(ctx)
	id := compose.GetToolCallID(ctx)
	if !known || caller.AgentID != swarm.DefaultManagerID || reg == nil || id == "" {
		return "", fmt.Errorf("%w: %s needs its current manager call", store.ErrGoalVerification, name)
	}
	batch := reg.ManagerToolBatch(id)
	if len(batch) != 1 || batch[0].Function.Name != name {
		return "", fmt.Errorf("%w: call %s on its own after reading earlier results", store.ErrGoalVerification, name)
	}
	return id, nil
}

func (e *Engine) bindGoalVerification(ctx context.Context, thread *store.Thread, scope *store.GoalTurnScope, callID string, reg *swarm.Registry) error {
	var completeCall string
	if reg != nil || thread.GoalVerificationSeq != 0 {
		id, err := goalManagerCall(ctx, reg, ToolCompleteGoal)
		if err != nil {
			return err
		}
		if len(reg.PendingAgents()) != 0 {
			return fmt.Errorf("%w: collect outstanding results with wait_agents or explicitly close unwanted work before completing the goal", store.ErrGoalVerification)
		}
		completeCall = id
		scope.CompletionCallID = id
	}
	if thread.GoalVerificationSeq == 0 {
		if callID != "" {
			return fmt.Errorf("%w: use verification_call_id with a --verify goal", store.ErrGoalVerification)
		}
		return nil
	}
	command, err := goalVerificationCommand(scope.Goal)
	if err != nil || command == "" {
		return fmt.Errorf("%w: the stored goal has no valid verification command", store.ErrGoalVerification)
	}
	if scope.TurnID == "" || callID == "" ||
		callID != strings.TrimSpace(callID) || len(callID) > 128 || callID == completeCall {
		return fmt.Errorf("%w: cite the exact prior exec call ID from this turn", store.ErrGoalVerification)
	}
	workdir, err := e.executionWorkspace(thread)
	if err != nil {
		return err
	}
	scope.Verification = &store.GoalVerification{
		ExecCallID: callID, CompletionCallID: completeCall, Command: command, Workdir: workdir,
		GoalSeq: thread.GoalVerificationSeq, WorkspaceBinding: thread.TaskWorkspace, ProjectID: thread.ProjectID,
	}
	return nil
}

func (e *Engine) changeThreadGoal(threadID, goal string, verify, edit bool) error {
	ev := store.Event{ThreadID: threadID, AgentID: swarm.DefaultManagerID, Text: goal}
	e.recordMu.Lock()
	ev.TurnID = e.lastTurnID(threadID)
	change, err := e.store.UpdateGoalWithEvent(&ev, verify, edit)
	if err == nil && change.Changed {
		e.broadcast(ev)
	}
	e.recordMu.Unlock()
	if err != nil || !change.Changed {
		return err
	}
	if err := e.store.IndexThread(threadID); err != nil {
		e.log.Warn("could not index the updated standing objective", "thread", threadID, "err", err)
	}
	if change.Cleared {
		_ = e.Interrupt(threadID)
	} else if goal != "" && e.Status(threadID).Running {
		e.steerGoalEdit(threadID, goal)
	}
	return nil
}
