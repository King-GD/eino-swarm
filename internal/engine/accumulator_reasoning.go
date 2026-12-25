package engine

import (
	"strings"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func (e *Engine) bindAccumulator(a *accumulator) {
	if e == nil || a == nil {
		return
	}
	e.mu.Lock()
	var prev *accumulator
	if e.accumulators != nil {
		prev = e.accumulators[a.threadID]
	}
	e.mu.Unlock()
	// A later manager check replaces the live accumulator while a retained
	// worker can still be emitting the same output. Copy only cursors that
	// already split at a hosted-tool boundary; unsegmented cumulative
	// paragraphs must keep replaying their full text. Adopt before publishing
	// so a hosted-tool receipt that arrives in this window cannot flush the
	// continuing paragraph from segment 0.
	if prev != nil && prev != a {
		a.adoptSplitReasoningCursors(prev)
	}
	e.mu.Lock()
	if e.accumulators == nil {
		e.accumulators = map[string]*accumulator{}
	}
	e.accumulators[a.threadID] = a
	e.mu.Unlock()
}

func (e *Engine) unbindAccumulator(threadID string, acc *accumulator) {
	if e == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if acc != nil && e.accumulators[threadID] != acc {
		return
	}
	delete(e.accumulators, threadID)
}

func (e *Engine) liveAccumulator(threadID string) *accumulator {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.accumulators[threadID]
}

func (a *accumulator) adoptSplitReasoningCursors(prev *accumulator) {
	prev.mu.Lock()
	adopted := make(map[string]reasoningCursor, len(prev.cursors))
	for agentID, cursor := range prev.cursors {
		if cursor.flushed != "" || cursor.segment > 0 {
			adopted[agentID] = cursor
		}
	}
	prev.mu.Unlock()
	if len(adopted) == 0 {
		return
	}
	a.mu.Lock()
	for agentID, cursor := range adopted {
		a.cursors[agentID] = cursor
	}
	a.mu.Unlock()
}

func (a *accumulator) reasoningSegment(n swarm.Notification) int {
	if n.Kind != swarm.NotifyReasoningDelta {
		return 0
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cursors[n.AgentID].segment
}

// segmentReasoning keeps the swarm's cumulative buffer for prefix stripping
// and rewrites the live delta to the current hosted-tool segment only.
func (a *accumulator) segmentReasoning(n swarm.Notification) swarm.Notification {
	a.mu.Lock()
	defer a.mu.Unlock()
	cursor := a.cursors[n.AgentID]
	if n.MessageID != "" && cursor.messageID != "" && n.MessageID != cursor.messageID {
		cursor = reasoningCursor{}
	}
	if n.MessageID != "" {
		cursor.messageID = n.MessageID
	}
	cursor.full = n.Text
	n.Text = reasoningIncrement(n.Text, cursor.flushed)
	a.cursors[n.AgentID] = cursor
	return n
}

func reasoningIncrement(full, flushed string) string {
	if flushed != "" && strings.HasPrefix(full, flushed) {
		return full[len(flushed):]
	}
	return full
}

func (a *accumulator) noteGeneration(n swarm.Notification) {
	if n.MessageID == "" {
		return
	}
	a.mu.Lock()
	cursor := a.cursors[n.AgentID]
	if cursor.messageID != "" && cursor.messageID != n.MessageID {
		cursor = reasoningCursor{}
	}
	cursor.messageID = n.MessageID
	a.cursors[n.AgentID] = cursor
	a.mu.Unlock()
}

// splitForHostedToolLocked persists the thinking that belongs before this
// hosted-tool batch. Parallel tools in the same batch find an empty increment
// and leave the next segment unchanged. Caller holds gate.
func (a *accumulator) splitForHostedToolLocked(agentID, providerReasoning string) {
	a.flushKeyLocked(liveKey(agentID, swarm.NotifyReasoningDelta.String(), ""))
	a.mu.Lock()
	snapshot := a.reasoning[agentID]
	cursor := a.cursors[agentID]
	role := a.roles[agentID]
	a.mu.Unlock()
	text := snapshot.text
	messageID := snapshot.messageID
	if messageID == "" {
		messageID = cursor.messageID
	}
	providerInc := ""
	if providerReasoning != "" {
		providerInc = reasoningIncrement(providerReasoning, cursor.flushed)
	}
	if strings.TrimSpace(text) == "" {
		text = providerInc
	} else if len(providerInc) > len(text) && strings.HasPrefix(providerInc, text) {
		// The stream reader can be ahead of the notification consumer. Persist
		// the provider's complete increment before marking that prefix flushed,
		// or the missing suffix is stripped from every later cumulative delta.
		text = providerInc
		a.mu.Lock()
		a.reasoning[agentID] = outputSnapshot{text: text, messageID: messageID, segment: snapshot.segment}
		a.mu.Unlock()
	}
	if strings.TrimSpace(text) == "" {
		return
	}
	if strings.TrimSpace(snapshot.text) != "" {
		a.flushReasoning(agentID)
	} else {
		a.engine.record(store.Event{
			ThreadID: a.threadID, TurnID: a.turnID,
			Kind: KindReasoning, AgentID: agentID, Role: role, Text: text, MessageID: messageID,
			ReasoningSegment: cursor.segment,
		})
	}
	a.mu.Lock()
	cursor = a.cursors[agentID]
	if providerReasoning != "" {
		cursor.full = providerReasoning
	} else if cursor.full == "" {
		cursor.full = text
	}
	cursor.flushed = cursor.full
	cursor.segment++
	a.cursors[agentID] = cursor
	a.mu.Unlock()
}

func (e *Engine) recordHostedTool(threadID, turnID, agentID string, event store.Event, providerReasoning string, split bool) {
	acc := e.liveAccumulator(threadID)
	// A later turn on the same conversation replaces the live accumulator.
	// Splitting against that successor would persist this paragraph on the
	// wrong turn; still record the hosted-tool receipt on the original turn.
	if acc == nil || acc.turnID != turnID {
		e.record(event)
		return
	}
	acc.gate.Lock()
	if split {
		acc.splitForHostedToolLocked(agentID, providerReasoning)
	}
	e.record(event)
	acc.gate.Unlock()
}
