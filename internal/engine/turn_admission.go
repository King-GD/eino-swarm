package engine

import (
	"context"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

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
