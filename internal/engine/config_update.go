package engine

import (
	"reflect"

	"github.com/LubyRuffy/eino-swarm/internal/config"
)

// UpdateConfig orders desktop and phone patches through persistence and live
// application. No pool/runtime lock is taken while Config holds its write lock.
func (e *Engine) UpdateConfig(edit func(*config.Config) error) error {
	return e.UpdateConfigForMode(nil, edit)
}

// UpdateConfigForMode persists a debug source switch while turns and workers
// keep the model they already opened. Chat admission is exclusive with the
// save, while bound chat requests can finish on their original source.
// Backup, restore and restart still refuse the switch.
func (e *Engine) UpdateConfigForMode(mode *config.ProductConfig, edit func(*config.Config) error) error {
	e.configUpdateMu.Lock()
	retentionChanged := false
	defer func() {
		e.configUpdateMu.Unlock()
		if retentionChanged {
			e.wakeNoteRetention()
		}
	}()
	if mode != nil && mode.Resolved() != e.cfg.Snapshot().Product.Resolved() {
		release, err := e.holdSourceSwitch()
		if err != nil {
			return err
		}
		defer release()
		unfreeze, ok := e.pool.TryHoldModelPolicy()
		if !ok {
			return ErrBackupBusy
		}
		defer unfreeze()
	}
	previous := e.cfg.Snapshot()
	if err := e.cfg.Update(edit); err != nil {
		return err
	}
	current := e.cfg.Snapshot()
	retentionChanged = previous.Memory.NoteRetention() != current.Memory.NoteRetention()
	if e.mcp != nil && !reflect.DeepEqual(previous.MCP, current.MCP) {
		e.mcp.Reload(current.MCP.Servers)
	}
	e.pool.Invalidate()
	e.ApplyLiveSwarmLimits()
	if !previous.Swarm.Graph && current.Swarm.Graph {
		e.scheduleGraphLocalProjection()
	}
	return nil
}
