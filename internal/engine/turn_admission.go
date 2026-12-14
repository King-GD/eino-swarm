package engine

import (
	"context"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// commitClaimedTurn runs while claimRegistry holds the runtime slot. Storage
// refusal leaves its previous Registry and the prepared input unoccupied.
func (rt *runtime) commitClaimedTurn(ctx context.Context, admission store.TurnAdmission, in UserInput, baseline string) error {
	if rt.turnID != baseline || rt.abandoned {
		return ErrBusy
	}
	admission.Goal = in.goalAdmission
	if fire := in.oneShotFire; fire != nil {
		admission.OneShotFire = &store.OneShotFireAdmission{
			Schedule: fire.row, Run: *fire.run, Clock: rt.engine.clock, NewThread: in.newScheduleThread,
		}
	}
	switch {
	case in.planImplementation != nil:
		admission.InitialEvent = &store.Event{Kind: KindPlanImplemented, AgentID: swarm.DefaultManagerID, Text: planImplementedNotice}
	case in.HistoryReport:
		admission.InitialEvent = &store.Event{Kind: KindHistoryReportRequested}
	}
	if queued := in.queuedTurn; queued != nil {
		if queued.predecessor != "" && (rt.turnID != queued.predecessor || rt.userStopped) {
			return ErrBusy
		}
		admission.Followup, admission.FirstFollowup = queued.item, queued.oldest
	}
	if admission.Turn.ScheduleContinue {
		return rt.engine.withScheduleTurnVisibility(admission.Turn, in.scheduleRunNow, func() error {
			return rt.engine.commitTurnAdmission(ctx, admission)
		})
	}
	return rt.engine.commitTurnAdmission(ctx, admission)
}

func (e *Engine) commitTurnAdmission(ctx context.Context, admission store.TurnAdmission) error {
	e.recordMu.Lock()
	defer e.recordMu.Unlock()
	if owner := admission.InheritedFrom; owner != "" {
		if _, dropped := e.droppedTurns[owner]; dropped {
			return store.ErrNotFound
		}
	}
	events, err := e.store.CreateAdmittedTurn(ctx, admission)
	for _, event := range events {
		e.broadcast(event)
	}
	return err
}
