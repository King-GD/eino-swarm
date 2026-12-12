package engine

import (
	"context"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// claimRegistry admits a successor before detaching its parked Registry. The
// same lock keeps Stop, idle accounting and a concurrent start from observing
// an unowned Registry or changing the source turn during the durable write.
// A fresh Registry's fallible restore preparation also precedes occupation.
func (rt *runtime) claimRegistry(ctx context.Context, turn *store.Turn, cancel context.CancelFunc, idle chan struct{}, fresh func() (*swarm.Registry, error), reconfigure func(*swarm.Registry), commit ...func(sourceTurnID string) error) (*swarm.Registry, bool, error) {
	return rt.claimRegistryForThread(ctx, turn, nil, cancel, idle, fresh, reconfigure, commit...)
}

func (rt *runtime) claimRegistryForThread(ctx context.Context, turn *store.Turn, prepared *store.Thread, cancel context.CancelFunc, idle chan struct{}, fresh func() (*swarm.Registry, error), reconfigure func(*swarm.Registry), commit ...func(sourceTurnID string) error) (*swarm.Registry, bool, error) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.running {
		return nil, false, ErrBusy
	}
	if err := context.Cause(ctx); err != nil {
		return nil, false, err
	}
	// Move uses the same runtime lock. Even a fresh or untagged Registry
	// cannot start from a thread snapshot captured before a completed move.
	thread := prepared
	if thread == nil {
		var err error
		thread, err = rt.engine.store.GetThreadContext(ctx, rt.threadID)
		if err != nil {
			return nil, false, err
		}
	}
	if err := validateTurnProjectOwner(turn, thread); err != nil {
		return nil, false, err
	}
	reg := rt.parked
	reused := reg != nil
	var sourceTurnID string
	if reused {
		if err := rt.validateParkedWorkerProjectOwners(ctx, turn); err != nil {
			return nil, false, err
		}
		sourceTurnID = rt.turnID
		if sourceTurnID == "" {
			return nil, false, store.ErrHistoryRegistryInheritanceInvalid
		}
	} else {
		var err error
		reg, err = fresh()
		if err != nil {
			return nil, false, err
		}
	}
	if len(commit) != 0 && commit[0] != nil {
		if err := commit[0](sourceTurnID); err != nil {
			if !reused {
				reg.Close()
			}
			return nil, false, err
		}
	} else if reused {
		if err := rt.engine.recordHistoryRegistryInheritance(ctx, rt.threadID, turn.ID, sourceTurnID); err != nil {
			return nil, false, err
		}
	}
	// Occupation installs dynamic worker accounting around this builder.
	// Refresh it first so newly spawned workers retain that wrapper too.
	if reused && reconfigure != nil {
		reconfigure(reg)
	}
	rt.parked = nil
	if turn.GraphReplayMode != "" {
		// A replay does not start or configure workers. Already running
		// workers keep their previous model-accounting owner.
		rt.occupyRuntimeLocked(reg, cancel, turn.ID, idle, turn.GraphReplayMode)
	} else {
		rt.occupyLocked(reg, cancel, turn.ID, idle)
	}
	return reg, reused, nil
}
