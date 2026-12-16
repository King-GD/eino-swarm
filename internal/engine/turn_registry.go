package engine

import (
	"context"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/LubyRuffy/eino-swarm/internal/tools"
	"github.com/cloudwego/eino/adk"
)

// newTurnRegistry is the one place a conversation's swarm is wired, so a
// resumed turn cannot forget WorkerPreamble the way a copy-pasted block would.
func (e *Engine) newTurnRegistry(builder swarm.ModelBuilder, toolset *tools.Set, pc *projectContext, turns ...*store.Turn) *swarm.Registry {
	var turn *store.Turn
	if len(turns) > 0 {
		turn = turns[0]
	}
	return e.buildTurnRegistry(builder, toolset, pc, turn, nil)
}

func (e *Engine) buildTurnRegistry(builder swarm.ModelBuilder, toolset *tools.Set, pc *projectContext, turn *store.Turn, preparedPlanMode *bool) *swarm.Registry {
	reg := swarm.NewRegistry()
	reg.ModelBuilder = builder
	e.bindSwarmLimits(reg)
	e.wireWorkerSurface(reg, toolset, pc, turn)
	if turn != nil {
		e.wireWorkerModelRecovery(reg, turn)
		e.wireGraphRegistry(reg, turn)
		e.wireTaskPanelRegistry(reg, toolset, turn, preparedPlanMode)
		config := reg.WorkerConfiguration()
		config.Tag = turn.ID
		config.RecoveredModels = turn.WorkerModelRecovery
		ownerTurn := turn
		if handlers := e.graphContextHandlers(ownerTurn); len(handlers) > 0 {
			config.WorkerMiddlewares = func(swarm.AgentIdentity) []adk.ChatModelAgentMiddleware {
				return append([]adk.ChatModelAgentMiddleware(nil), handlers...)
			}
		}
		config.WorkerContextValues = func(parent, detached context.Context) context.Context {
			detached = historyWorkerContextValues(parent, detached)
			owner, _ := detached.Value(historyReadOwnerKey{}).(historyReadOwner)
			owner.ThreadID, owner.TurnID = ownerTurn.ThreadID, ownerTurn.ID
			return context.WithValue(detached, historyReadOwnerKey{}, owner)
		}
		reg.ConfigureWorkers(config)
		reg.ResolveWorkerConfig = func(ctx context.Context, tag string) (swarm.WorkerConfig, error) {
			return e.workerConfigurationForTag(ctx, ownerTurn.ThreadID, tag)
		}
	}
	e.installLiveToolOffer(reg, turn, pc)
	return reg
}

// installLiveToolOffer gives every worker its own filter. Graph handlers stay
// outside it; each spawn reads the switches again on its next model request.
func (e *Engine) installLiveToolOffer(reg *swarm.Registry, turn *store.Turn, pc *projectContext) {
	config := reg.WorkerConfiguration()
	previous := config.WorkerMiddlewares
	hasTopic := pc != nil && pc.hasTopic
	var values []uint64
	if hasTopic {
		values = numberReferences(pc.notes)
	}
	var scope *memoryScope
	if turn != nil && pc.memoryLive() {
		scope = e.turnMemoryScope(turn.ThreadID, turn.ID, pc, false)
	}
	config.WorkerMiddlewares = func(id swarm.AgentIdentity) []adk.ChatModelAgentMiddleware {
		var out []adk.ChatModelAgentMiddleware
		if previous != nil {
			out = append(out, previous(id)...)
		}
		if hasTopic {
			// Different workers can be processing different tool batches.
			out = append(out, &referenceOrder{target: scope, values: values})
		}
		offer := e.liveToolOffer()
		offer.omitFromModel = isWorkerDenialTool
		offer.taskMemory = scope
		if turn != nil && turn.ThreadID != "" {
			id := turn.ThreadID
			offer.workerReadOnly = func(ctx context.Context) bool {
				planning, err := e.store.ThreadPlanMode(ctx, id)
				return err != nil || planning
			}
		}
		return append(out, offer)
	}
	reg.ConfigureWorkers(config)
}

func isWorkerDenialTool(name string) bool {
	switch name {
	case ToolAskUser, ToolScheduleWake, ToolScheduleTask, ToolCancelSchedule, ToolReportSchedule:
		return true
	default:
		return false
	}
}
