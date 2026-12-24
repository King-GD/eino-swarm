package engine

import "github.com/LubyRuffy/eino-swarm/internal/store"

// ListSchedulesWithState returns the schedule inbox's current destinations and
// activity, in addition to the persisted schedule fields.
func (e *Engine) ListSchedulesWithState() ([]store.Schedule, error) {
	return e.schedulesWithState()
}

// GetScheduleWithState returns the same schedule projection for a single ID.
func (e *Engine) GetScheduleWithState(id string) (*store.Schedule, error) {
	rows, err := e.schedulesWithState(id)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, store.ErrNotFound
	}
	return &rows[0], nil
}

func (e *Engine) schedulesWithState(ids ...string) ([]store.Schedule, error) {
	// A one-shot can promote its reservation to a stored run before it
	// releases the claim. Read the durable state and claims in that order
	// under the same lock so the projection cannot miss both.
	e.fireMu.Lock()
	rows, err := e.store.SchedulesWithState(ids...)
	for i := range rows {
		rows[i].Running = rows[i].Running || e.oneShotClaims[rows[i].ID] != ""
	}
	e.fireMu.Unlock()
	if err != nil {
		return nil, err
	}
	runningThreads := make(map[string]bool)
	for _, id := range e.Running() {
		runningThreads[id] = true
	}
	for i := range rows {
		if rows[i].TargetThreadID != "" && runningThreads[rows[i].TargetThreadID] {
			rows[i].Running = true
		}
	}
	return rows, nil
}
