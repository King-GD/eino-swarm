package engine

import (
	"context"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// GoalVerificationUpdate is a view of persisted evidence. A null value clears
// the active indicator when the goal completes or no longer uses verification.
type GoalVerificationUpdate struct {
	GoalVerification *store.GoalVerificationProgress `json:"goal_verification"`
}

func (e *Engine) GoalVerificationProgress(ctx context.Context, th *store.Thread) *store.GoalVerificationProgress {
	return e.goalVerificationProgress(ctx, th, 0)
}

func (e *Engine) goalVerificationProgress(ctx context.Context, th *store.Thread, through int64) *store.GoalVerificationProgress {
	if th.GoalComplete || th.GoalVerificationSeq <= 0 || through > 0 && th.GoalVerificationSeq > through {
		return nil
	}
	command, err := goalVerificationCommand(th.Goal)
	if err != nil {
		return &store.GoalVerificationProgress{State: "pending"}
	}
	workdir, err := e.executionWorkspace(th)
	if err != nil {
		return &store.GoalVerificationProgress{State: "pending"}
	}
	progress, err := e.store.ReadGoalVerificationProgress(ctx, th, command, workdir, through)
	if err != nil {
		return &store.GoalVerificationProgress{State: "pending"}
	}
	return progress
}

// GoalVerificationWatch tracks one stream's projection. Ordinary tool traffic
// does not query the store for conversations without an active verified goal.
type GoalVerificationWatch struct {
	last GoalVerificationUpdate
}

func (w *GoalVerificationWatch) Refresh(ctx context.Context, e *Engine, threadID string, through int64) GoalVerificationUpdate {
	th, err := e.store.GetThread(threadID)
	if err != nil {
		if w.last.GoalVerification != nil {
			w.last.GoalVerification = &store.GoalVerificationProgress{State: "pending"}
		}
		return w.last
	}
	w.last.GoalVerification = e.goalVerificationProgress(ctx, th, through)
	return w.last
}

func (w *GoalVerificationWatch) After(ctx context.Context, e *Engine, event store.Event) (GoalVerificationUpdate, bool) {
	if w == nil || event.Seq <= 0 {
		return GoalVerificationUpdate{}, false
	}
	force := false
	switch event.Kind {
	case KindGoal, KindGoalEdited, KindGoalComplete, KindGoalResumed, KindRewound:
		force = true
	case KindUser, KindGoalContinued, "turn", "tool_call", "tool_result", "builtin_tool", "done", "error",
		KindUserStopRequested, KindRestartResumed, "resumed":
		if w.last.GoalVerification == nil {
			return GoalVerificationUpdate{}, false
		}
	default:
		return GoalVerificationUpdate{}, false
	}
	previous := w.last.GoalVerification
	next := w.Refresh(ctx, e, event.ThreadID, event.Seq)
	return next, force || !sameGoalVerificationProgress(previous, next.GoalVerification)
}

func sameGoalVerificationProgress(a, b *store.GoalVerificationProgress) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}
