package engine

import (
	"context"
	"errors"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// Sample before releasing the active runtime. A terminal event can let a
// different client leave planning before the next turn starts.
func (rt *runtime) steerNeedsPlanning(origin *store.Turn) bool {
	if origin.PlanModeAtStart != nil {
		return *origin.PlanModeAtStart
	}
	// Legacy resumed turns lack the admission field. Their tools still use
	// the thread mode, which cannot change while this turn owns the runtime.
	planning, err := rt.engine.store.ThreadPlanMode(context.Background(), rt.threadID)
	return err != nil || planning
}

// Unread guidance goes before other queued messages. Give it a durable
// planning-only row so a mode switch, busy turn or refusal leaves it available.
func (rt *runtime) queuePlanningSteer(origin, text string, images []ImageInput) error {
	e := rt.engine
	done, err := e.beginAdmission()
	if err != nil {
		return err
	}
	defer done()
	// The original steer still owns its private image files. Deleting a
	// waiting row must never remove pixels from that earlier message.
	refs, err := e.saveInputImages(rt.threadID, images)
	if err != nil {
		return err
	}
	row := &store.Followup{ThreadID: rt.threadID, Text: text, Images: refs, ExecutionAllowed: false}
	if err := e.store.UnshiftFollowup(row); err != nil {
		e.discardInputImageRefs(rt.threadID, refs)
		return err
	}
	_, err = e.startQueuedTurn(queuedTurnInput{item: row, oldest: true, predecessor: origin}, false)
	if errors.Is(err, store.ErrFollowupPlanning) || errors.Is(err, store.ErrPlanChanged) || errors.Is(err, store.ErrFollowupChanged) || errors.Is(err, ErrBusy) {
		return nil
	}
	return err
}
