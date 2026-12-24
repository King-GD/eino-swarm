package engine

import (
	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// CancelScheduleCondition guards a deletion against concurrent retargeting or
// completion before revoking a conversation's wait permission.
type CancelScheduleCondition struct {
	Kind         string
	ThreadID     string
	CheckProject bool
	ProjectID    string
	RequireLive  bool
}

// CancelSchedule applies an explicit human cancellation. For a thread wake,
// cancellation also revokes the manager's permission to park that conversation
// until the human explicitly permits another wait.
func (e *Engine) CancelSchedule(id string) error {
	return e.CancelScheduleIf(id, CancelScheduleCondition{})
}

// CancelScheduleIf applies an explicit human cancellation only when the stored
// schedule still matches cond inside the store mutation.
func (e *Engine) CancelScheduleIf(id string, cond CancelScheduleCondition) error {
	row, err := e.store.GetSchedule(id)
	if err != nil {
		return err
	}
	if cond.Kind != "" {
		if row.Kind != cond.Kind || row.ThreadID != cond.ThreadID || (cond.CheckProject && row.ProjectID != cond.ProjectID) {
			return store.ErrScheduleChanged
		}
		if cond.RequireLive && row.Status != store.ScheduleActive && row.Status != store.SchedulePaused {
			if row.Status == store.ScheduleCancelled {
				return nil
			}
			return store.ErrScheduleChanged
		}
	}
	if row.Kind != store.ScheduleThread || row.ThreadID == "" {
		// An inbox edit can move an independent job onto a conversation after
		// the read above. Refuse that changed destination rather than cancelling
		// a thread wake without recording the human's authority.
		if cond.CheckProject || cond.RequireLive {
			row, err = e.store.CancelIndependentScheduleGuarded(id, row.Kind, row.ThreadID, cond.CheckProject, cond.ProjectID, cond.RequireLive)
		} else {
			row, err = e.store.CancelIndependentScheduleAtDestination(id, row.Kind, row.ThreadID)
		}
		if err != nil || row == nil {
			return err
		}
		e.recordScheduleCancelled(row)
		return nil
	}
	wasWaiting := row.Status == store.ScheduleActive || row.Status == store.SchedulePaused
	// Use the existing event ordering lock through commit and broadcast. The
	// cancellation receipt and the cancelled row must be durable together before
	// a concurrently finishing turn or a new human Continue can observe them.
	e.recordMu.Lock()
	ev := store.Event{
		ThreadID: row.ThreadID, TurnID: e.lastTurnID(row.ThreadID),
		Kind: KindScheduleCancelled, AgentID: swarm.DefaultManagerID,
		Role: "human", Text: id,
	}
	if cond.RequireLive {
		row, err = e.store.CancelScheduleByHumanIfLive(id, &ev)
	} else {
		row, err = e.store.CancelScheduleByHuman(id, &ev)
	}
	if err == nil && row != nil {
		e.broadcast(ev)
	}
	e.recordMu.Unlock()
	if err != nil || row == nil {
		return err
	}
	if row.OriginThreadID != "" && row.OriginThreadID != row.ThreadID {
		// The origin still gets its ordinary chip. Authority belongs only to the
		// actual target, including waits moved from another conversation.
		e.recordScheduleCancelled(row)
	}
	if wasWaiting {
		e.continueGoalAfterWakeStop(row)
	}
	return nil
}
