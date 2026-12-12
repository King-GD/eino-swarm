package engine

import "errors"

// ErrEngineStopping means the process committed its idle exit before this
// operation obtained an admission. Its caller must wait for the holder to leave.
var ErrEngineStopping = errors.New("engine: idle shutdown has started")

// ActiveWork keeps a process alive through input preparation, the manager and
// retained workers, durable terminal writes, recovery, and transfers.
func (e *Engine) ActiveWork() int {
	e.mu.Lock()
	active := e.processWorkLocked()
	e.mu.Unlock()
	return active + e.runtimeWork()
}

// CommitIdleShutdown closes new work and handoff admission. The caller holds
// its client-presence lock. Runtime locks are sampled without e.mu because
// runtime publication can itself use e.mu. A new admission invalidates that
// sample even if it completed or handed off its count to a running Registry.
func (e *Engine) CommitIdleShutdown() bool {
	e.mu.Lock()
	epoch, active := e.admissionEpoch, e.processWorkLocked()
	e.mu.Unlock()
	if active > 0 || e.runtimeWork() > 0 {
		return false
	}
	return e.commitIdleSample(epoch)
}

func (e *Engine) commitIdleSample(epoch uint64) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.admissionEpoch != epoch || e.processWorkLocked() > 0 {
		return false
	}
	e.idleStopping = true
	return true
}

func (e *Engine) processWorkLocked() int {
	active := e.restart.admissions
	if e.startupRestoring {
		active++
	}
	if e.restart.status.Stage != "" {
		active++
	}
	if e.backupRunning || e.sourceSwitching {
		active++
	}
	return active
}

func (e *Engine) runtimeWork() int {
	active := 0
	for _, rt := range e.snapshotRuntimes() {
		if rt.ownsActiveWork() {
			active++
		}
	}
	return active
}

func (rt *runtime) ownsActiveWork() bool {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.running || len(rt.finishGate) > 0 {
		return true
	}
	reg := rt.reg
	if reg == nil {
		reg = rt.parked
	}
	return reg != nil && liveWorkers(reg.Progress()) > 0
}
