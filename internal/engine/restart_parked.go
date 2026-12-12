package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/LubyRuffy/eino-swarm/internal/tools"
	"github.com/cloudwego/eino/components/tool"
)

// ActiveWork keeps a process alive while a manager, an independent parked
// worker, or a restart handoff owns work. A future wake alone owns no execution.
func (e *Engine) ActiveWork() int {
	n := 0
	if state, _ := e.StartupStatus(); state == "restoring" {
		n++
	}
	for _, rt := range e.snapshotRuntimes() {
		if st := rt.status(); st.Running || st.Workers > 0 {
			n++
		}
	}
	if e.GetRestartStatus().Stage != "" {
		n++
	}
	return n
}

// ResumeParkedWorkers restarts workers whose manager had already yielded to
// a future wake. It retains that completed turn and its trace, without firing
// the wake or granting another manager turn across a human stop/pause.
func (e *Engine) ResumeParkedWorkers() (int, error) {
	done, err := e.beginLifecycleAdmission()
	if err != nil {
		return 0, err
	}
	defer done()
	threads, err := e.store.ListThreads(true, "")
	if err != nil {
		return 0, err
	}
	n := 0
	var failures []error
	for _, th := range threads {
		count, err := e.resumeParkedThread(&th)
		n += count
		if count == 0 {
			if st := e.Status(th.ID); !st.Running && st.Workers == 0 {
				if turns, readErr := e.store.ListTurns(th.ID); readErr == nil && len(turns) > 0 {
					latest := turns[len(turns)-1]
					if latest.Status != store.TurnRunning {
						e.stopOrphanedGenerations(th.ID, e.turnHasKind(latest.ID, KindUserStopRequested))
					}
				}
			}
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("restore parked workers for %s: %w", th.ID, err))
		}
	}
	return n, errors.Join(failures...)
}

func (e *Engine) resumeParkedThread(th *store.Thread) (int, error) {
	return e.resumeParkedThreadContext(context.Background(), th, nil)
}

func (e *Engine) resumeParkedThreadContext(ctx context.Context, th *store.Thread, snapshot *restoreSnapshot) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	turns, err := e.store.ListTurns(th.ID)
	if err != nil || len(turns) == 0 {
		return 0, err
	}
	return e.resumeParkedTurn(ctx, th, &turns[len(turns)-1], snapshot)
}

func (e *Engine) resumeParkedTurn(ctx context.Context, th *store.Thread, turn *store.Turn, snapshot *restoreSnapshot) (int, error) {
	retained := e.retainedWorkerIDs(turn, snapshot)
	if turn.Status != store.TurnDone && len(retained) == 0 {
		return 0, nil
	}
	if err := e.restoredMCPFailure(turn.ID, snapshot); err != nil {
		return 0, err
	}
	checkpoint := e.checkpointForTurn(turn.ID, snapshot)
	if checkpoint == nil || checkpoint.HumanStopped || checkpoint.Pause != "" || e.turnHasKind(turn.ID, KindUserStopRequested, snapshot) {
		return 0, nil
	}
	rt := e.runtimeFor(th.ID)
	if _, owner := rt.workerOwner(); owner == "" {
		return 0, nil
	}
	running, finished, err := e.readWorkersFromThread(th.ID, snapshot)
	if err != nil || len(running) == 0 {
		return 0, err
	}
	if turn.Status == store.TurnError {
		owned := make([]swarm.RestoredWorker, 0, len(running))
		for _, worker := range running {
			if retained[worker.ID] {
				owned = append(owned, worker)
			}
		}
		running = owned
		if len(running) == 0 {
			return 0, nil
		}
	}
	finished, err = e.restorableWorkerArchive(ctx, th.ID, running, finished)
	if err != nil {
		return 0, err
	}
	reg, err := e.parkedRegistry(th, turn)
	if err != nil {
		return 0, err
	}
	rt.mu.Lock()
	if rt.running || rt.parked != nil || rt.userStopped {
		rt.mu.Unlock()
		reg.Close()
		return 0, nil
	}
	rt.parked, rt.turnID, rt.abandoned = reg, turn.ID, false
	rt.bindWorkerAccountingLocked(reg, turn.ID)
	rt.mu.Unlock()
	reg.SetHistory(checkpoint.ManagerHistory)
	for _, msg := range checkpoint.ManagerInbox {
		reg.SteerManagerMessage(msg)
	}
	e.interruptOrphanedGenerations(th.ID, true, snapshot)
	attachHostNotify(reg, newAccumulator(e, th.ID, turn.ID, e.cfg.SwarmSnapshot().DeltaCoalesce()))
	config := reg.WorkerConfiguration()
	workerTools := append(append([]tool.BaseTool(nil), config.SubAgentTools...), reg.SendTool())
	for _, w := range finished {
		if err := reg.PlantFinished(w); err != nil {
			rt.reapParked()
			return 0, err
		}
	}
	for _, w := range running {
		ownerContext := withHistoryReadOwner(rt.withMCPExecution(ctx, reg), th.ID, turn.ID)
		restoredTools := workerTools
		if w.ConfigTag != "" {
			restoredTools = nil
		}
		if _, err := reg.Restore(ownerContext, w, nil, restoredTools...); err != nil {
			rt.reapParked()
			return 0, err
		}
	}
	rt.reapUnownedParked()
	return len(running), nil
}

// A negative proof must hold independently of a goal or wake that could be
// armed later. Bind it to the receipt revision, not to the live runtime.
func (e *Engine) hasParkedRestoreWorkers(turn *store.Turn, snapshot *restoreSnapshot) bool {
	checkpoint := e.checkpointForTurn(turn.ID, snapshot)
	if checkpoint == nil || checkpoint.HumanStopped || checkpoint.Pause != "" || e.turnHasKind(turn.ID, KindUserStopRequested, snapshot) {
		return false
	}
	if turn.Status == store.TurnDone {
		return len(snapshot.running) > 0
	}
	retained := e.retainedWorkerIDs(turn, snapshot)
	for _, w := range snapshot.running {
		if retained[w.ID] {
			return true
		}
	}
	return false
}

func (e *Engine) parkedRegistry(th *store.Thread, turn *store.Turn) (*swarm.Registry, error) {
	pc, err := e.projectContextForQuery(th, turn.UserText)
	if err != nil {
		return nil, err
	}
	set, err := e.conversationToolsForExecution(context.Background(), th, e.turnWebExecution(th, turn))
	if err != nil {
		return nil, err
	}
	if err := rejectRemovedNuwa(turn); err != nil {
		return nil, err
	}
	if th.PlanMode {
		set = tools.ExploreOnly(set)
	}
	providerID := strings.TrimSpace(turn.ProviderID)
	if providerID == "" {
		providerID = th.ProviderID
	}
	selection := recoveredWorkerBinding(turn, swarm.ModelBinding{ProviderID: providerID, Model: turn.Model, ReasoningEffort: turn.ReasoningEffort})
	effort := selection.ReasoningEffort
	if _, recovered := turn.WorkerModelRecovery[providerID]; effort == "" && !recovered {
		effort = th.ReasoningEffort
	}
	var builder swarm.ModelBuilder
	if _, recovered := turn.WorkerModelRecovery[providerID]; recovered {
		builder, err = e.pool.RestoreWorkerModel(context.Background(), selection, e.callRecorder(th.ID, turn.ID))
	} else {
		builder, err = e.pool.ResumeModelBuilder(context.Background(), selection.ProviderID, selection.Model, effort, e.callRecorder(th.ID, turn.ID))
	}
	if err != nil {
		return nil, err
	}
	return e.newTurnRegistry(builder, set, pc, turn), nil
}
