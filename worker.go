package swarm

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
)

// workerInstruction is what a sub-agent gets as its system prompt. The task
// is always there; WorkerPreamble rides in front when the host set one.
func (r *Registry) workerInstruction(task string) string {
	return workerInstructionWithConfig(r.WorkerConfiguration(), task)
}

// Host-owned durable identities sometimes need to reach worker tools. Keep
// that value transport explicit; inheriting the full manager context would
// also carry its model/role/accounting state and shorter execution lifetime.
func (r *Registry) workerContext(parent context.Context) context.Context {
	detached := copyRemoteToolRoutes(parent, context.Background())
	config := r.workerConfigurationForContext(parent)
	if config.WorkerContextValues != nil {
		detached = context.WithoutCancel(config.WorkerContextValues(parent, detached))
	}
	return withWorkerConfig(detached, config)
}

// startWorker runs h's goroutine. Spawn and resume both land here so a
// continued worker does not mint a second id — the roster row is the identity.
func (r *Registry) startWorker(ctx context.Context, h *Handle, task, message, instruction string,
	modelOpt ModelBuilder, seed string, extraTools []tool.BaseTool) {
	role, id := h.Role, h.ID
	config := r.workerConfigurationForContext(ctx)
	ctx = withWorkerConfig(ctx, config)

	timeout := r.agentTimeout()

	// Workers outlive one manager ReAct loop. A /goal or scheduled-wake
	// handoff cancels the manager's context; tying the worker to that context
	// would kill in-flight work the next turn still needs. Handle.Cancel /
	// Cleanup / Close still stop them.
	runCtx, cancel := context.WithCancel(r.workerContext(ctx))
	watchCtx, watchCancel := context.WithTimeout(runCtx, timeout)
	h.mu.Lock()
	h.workerConfig = &config
	h.configTag = config.Tag
	h.cancel = cancel
	h.handoff.task, h.handoff.instruction = task, instruction
	initial := restoredWorkerMessages(message, workerReplayHistory(h.handoff.restoreHistory, instruction))
	h.handoff.restoreHistory = nil
	if h.handoff.cancelled || h.closeRequested {
		cancel()
	}
	done := h.done
	identity := AgentIdentity{AgentID: id, Role: role, Generation: h.gen}
	caller := toolInvocation{identity: identity}
	h.mu.Unlock()
	if seed != "" {
		// Seed before the goroutine runs. Pushing after Spawn returned is how
		// fork_context used to lose the race against the first model call.
		h.pushInbox(seed)
	}
	extraTools = r.bindSendCaller(extraTools, id, role)
	caller.workerTools = extraTools

	receiptScope := rand.Text()
	go func() {
		defer close(done)
		defer r.finishAgent(h)
		defer func() {
			r.mu.Lock()
			fh := r.finishHook
			r.mu.Unlock()
			if fh != nil {
				h.mu.Lock()
				res, e := h.result, h.err
				h.mu.Unlock()
				if !errors.Is(e, ErrHandoff) {
					fh(role, id, res, e, identity)
				}
			}
		}()
		h.mu.Lock()
		h.preemptedByCap = false
		h.preemptedCap = 0
		h.mu.Unlock()
		r.acquireSlot(h)
		defer r.releaseSlot(id)
		defer cancel()
		defer watchCancel()

		acc := &streamAcc{reg: r, agentID: id, role: role, handle: h, rawEvents: true,
			workerGeneration: identity.Generation, toolReceiptScope: receiptScope}
		inj := &Injector{handle: h, histCap: r.historyCap(), reg: r, caller: caller,
			config: config, configured: true, toolReceiptScope: receiptScope}
		modelInput := &workerModelInput{}
		handlers := []adk.ChatModelAgentMiddleware{inj, modelInput}
		if config.WorkerMiddlewares != nil {
			handlers = append(handlers, config.WorkerMiddlewares(identity)...)
		}
		model := &generationModel{BaseChatModel: modelOpt(role, id), acc: acc}
		agentConfig := adk.ChatModelAgentConfig{
			Name:        id,
			Description: "spawned sub-agent " + role,
			Instruction: instruction,
			Model:       model,
			ToolsConfig: adk.ToolsConfig{
				ToolsNodeConfig: RegisteredToolsNode(extraTools, false),
			},
			MaxIterations: r.turnsLimit(),
			Handlers:      handlers,
		}
		owner := workerNotificationOwner{identity: identity, receiptScope: receiptScope}
		final, err := r.runWorkerModel(watchCtx, initial, &agentConfig, acc, owner)
		var retryInput []*schema.Message
		var reset *workerModelReset
		if errors.As(err, &reset) {
			retryInput, reset.input = reset.input, nil
		}
		remaining := agentConfig.MaxIterations - int(modelInput.rounds.Load())
		if remaining > 0 && len(retryInput) > 0 && watchCtx.Err() == nil {
			retryModel := &generationModel{BaseChatModel: model.BaseChatModel, acc: acc}
			retryModel.deferRecoveryReceipt.Store(true)
			agentConfig.Model = retryModel
			agentConfig.MaxIterations = remaining
			// Retain the same injector and host handlers; remove only the
			// snapshot handler so a second reset cannot grant another retry.
			agentConfig.Handlers = append([]adk.ChatModelAgentMiddleware{inj}, handlers[2:]...)
			input := workerReplayHistory(retryInput, instruction)
			final, err = r.runWorkerModel(watchCtx, input, &agentConfig, acc, owner)
		}
		h.completeWorker(final, err, timeout, watchCtx.Err(), runCtx.Err())
	}()
}

func (r *Registry) runWorkerModel(ctx context.Context, input []*schema.Message, config *adk.ChatModelAgentConfig, acc *streamAcc, owner workerNotificationOwner) (final string, runErr error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	agent, err := adk.NewChatModelAgent(ctx, config)
	if err != nil {
		return "", fmt.Errorf("swarm: spawn %s: %w", config.Name, err)
	}
	runner := adk.NewRunner(ctx, adk.RunnerConfig{Agent: agent, EnableStreaming: true})
	iter := runner.Run(ctx, input)
	defer func() {
		var reset *workerModelReset
		if errors.As(runErr, &reset) {
			cancel()
			joinWorkerModelRun(iter)
		}
	}()
	for ev, ok := iter.Next(); ok; ev, ok = iter.Next() {
		if ev == nil {
			continue
		}
		if ev.Err != nil {
			acc.interruptPending(ev.Err)
			return "", ev.Err
		}
		output := ev.Output
		if output != nil && output.MessageOutput != nil && output.MessageOutput.IsStreaming && output.MessageOutput.MessageStream != nil {
			answer, calls, err := acc.drain(output.MessageOutput.MessageStream)
			if err != nil {
				return "", err
			}
			if len(calls) == 0 && strings.TrimSpace(answer) != "" {
				final = answer
			}
			continue
		}
		if r.OnEvent != nil {
			r.OnEvent(owner.identity.Role, owner.identity.AgentID, ev)
		}
		r.emitComplete(owner.identity.Role, owner.identity.AgentID, ev, owner)
		if output != nil && output.MessageOutput != nil && !output.MessageOutput.IsStreaming {
			msg := output.MessageOutput.Message
			if msg != nil && msg.Role == schema.Assistant && len(msg.ToolCalls) == 0 {
				final = msg.Content
			}
		}
	}
	if ctx.Err() != nil {
		acc.interruptPending(ctx.Err())
	}
	return final, nil
}
