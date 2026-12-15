package engine

import (
	"context"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// A live delivery already owns rt.mu or a specific pending question.
// For short edits without a turn claim the caller holds planStateMu.
func (rt *runtime) requirePlanning() error {
	planning, err := rt.engine.store.ThreadPlanMode(context.Background(), rt.threadID)
	if err != nil {
		return err
	}
	if !planning {
		return store.ErrPlanChanged
	}
	return nil
}

// Compatibility with unfinished legacy turns relies on the same approval
// event as manager recovery. A bound turn also needs the matching body.
func activePlanQuery(thread *store.Thread, turn *store.Turn, implementing bool) (string, error) {
	if turn.ImplementationDigest != "" && (!implementing || !turn.MatchesImplementation(thread.PlanMarkdown)) {
		return "", store.ErrPlanChanged
	}
	if implementing {
		return thread.PlanMarkdown, nil
	}
	return turn.UserText, nil
}

// A worker can outlive its initiating turn. Do not use the conversation's
// next draft or confer execution authority when reconstructing its tools.
func workerProjectQuery(thread *store.Thread, turn *store.Turn) string {
	if turn.ImplementationDigest == "" {
		return turn.UserText
	}
	if !thread.PlanMode && turn.MatchesImplementation(thread.PlanMarkdown) {
		return thread.PlanMarkdown
	}
	return ""
}

// The conversation can have left planning by the time a failed turn or
// a worker from an earlier check is loaded. Preserve its original authority.
// Earlier builds could restrict the graph independently of the workspace.
// The first subsequent mode transition was attached to the last turn.
// Use the current mode only when there is no historical signal.
func (e *Engine) admittedPlanning(turn *store.Turn, current bool) (bool, error) {
	if turn.PlanModeAtStart != nil {
		return *turn.PlanModeAtStart, nil
	}
	kind, err := e.store.FirstTurnEventKind(turn.ThreadID, turn.ID, KindPlan, KindPlanCancelled, KindPlanUpdated, KindPlanImplemented)
	if err != nil {
		return false, err
	}
	switch kind {
	case KindPlanCancelled, KindPlanUpdated:
		return true, nil
	case KindPlan, KindPlanImplemented:
		return false, nil
	}
	return current, nil
}

func (e *Engine) checkTurnPlanMode(turn *store.Turn, current bool) error {
	original, err := e.admittedPlanning(turn, current)
	if err != nil {
		return err
	}
	if original != current {
		return store.ErrPlanChanged
	}
	return nil
}

// The worker's original mode and the current thread can each restrict it.
// Resolving a tag must never grant a planning worker execution privileges.
func (e *Engine) workerScope(thread *store.Thread, turn *store.Turn) (*store.Thread, error) {
	if thread.PlanMode {
		return thread, nil
	}
	planning, err := e.admittedPlanning(turn, false)
	if err != nil {
		return nil, err
	}
	if !planning {
		return thread, nil
	}
	scoped := *thread
	scoped.PlanMode = true
	return &scoped, nil
}
