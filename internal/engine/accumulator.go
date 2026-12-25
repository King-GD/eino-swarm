package engine

import (
	"strings"
	"sync"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/memory"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// accumulator converts the swarm's notification stream into the event stream.
//
// Streamed text arrives as a growing accumulated string per agent; the UI
// wants that live, but a reload needs one complete record instead of ten
// thousand partial ones. So deltas are broadcast only, and the accumulator
// persists the finished text at each turn boundary.
type accumulator struct {
	engine   *Engine
	threadID string
	turnID   string

	mu        sync.Mutex
	reasoning map[string]outputSnapshot
	answer    map[string]outputSnapshot
	roles     map[string]string
	cursors   map[string]reasoningCursor

	// live holds the latest streamed delta per agent and kind until the
	// coalesce timer fires. Without it a 50-token-per-second model would
	// redraw the UI fifty times a second, once per token.
	coalesce  time.Duration
	live      map[string]store.Event
	liveTimer map[string]*time.Timer

	// gate orders a coalesced broadcast against the boundary that has to
	// follow it. The timer runs on its own goroutine: it can claim the
	// pending delta and then lose to a tool call, so the same paragraph is
	// broadcast again after the tool row and the transcript paints it twice.
	gate sync.Mutex

	// beforeLiveEmit runs after a held delta is claimed and before it is
	// broadcast, still under gate. Tests hold the timer there so the tool
	// call cannot slip in front of the paragraph.
	beforeLiveEmit func()
}

type outputSnapshot struct {
	text      string
	messageID string
	segment   int
}

type reasoningCursor struct {
	full      string
	flushed   string
	segment   int
	messageID string
}

func newAccumulator(e *Engine, threadID, turnID string, coalesce time.Duration) *accumulator {
	a := &accumulator{
		engine: e, threadID: threadID, turnID: turnID,
		reasoning: map[string]outputSnapshot{},
		answer:    map[string]outputSnapshot{},
		roles:     map[string]string{},
		cursors:   map[string]reasoningCursor{},
		coalesce:  coalesce,
		live:      map[string]store.Event{},
		liveTimer: map[string]*time.Timer{},
	}
	e.bindAccumulator(a)
	return a
}

func (a *accumulator) event(n swarm.Notification, kind string) store.Event {
	text := n.Text
	if isWorkRecordTool(n.ToolName) {
		text = graph.RedactToolText(text)
	}
	ev := store.Event{
		ThreadID: a.threadID, TurnID: a.turnID,
		Kind: kind, AgentID: n.AgentID, Role: n.Role,
		Text: text, ToolCallID: n.ToolCallID, MessageID: n.MessageID, ToolReceiptScope: n.ToolReceiptScope,
		WorkRecordPayload: isWorkRecordTool(n.ToolName),
		GraphWrite:        n.Kind == swarm.NotifyToolResult && n.ToolName == ToolUpdateGraph && graphWriteCommitted(n.Text),
		ModelBinding:      n.ModelBinding,
		WorkerGeneration:  n.WorkerGeneration, ConfigTag: n.ConfigTag,
		ReasoningSegment: a.reasoningSegment(n),
	}
	if n.Err != nil {
		ev.Err = n.Err.Error()
	}
	if n.Kind == swarm.NotifyToolResult && n.ToolName == memory.ToolSkillView && n.Err == nil &&
		n.ToolCallID != "" && (n.AgentID == swarm.DefaultManagerID || n.WorkerGeneration > 0) {
		ev.SkillRead = memory.TaskReadFromResult(n.Text)
	}
	return ev
}

func (a *accumulator) onNotify(n swarm.Notification) {
	if n.Kind == swarm.NotifyFinished && a.engine.isAbandoned(a.threadID) {
		// Quit cancelled in-flight workers; recording finished would make
		// the next start treat them as done instead of restoring them.
		return
	}
	if n.Role != "" {
		a.mu.Lock()
		a.roles[n.AgentID] = n.Role
		a.mu.Unlock()
	}
	switch n.Kind {
	case swarm.NotifyGenerationStarted, swarm.NotifyGenerationCompleted, swarm.NotifyGenerationInterrupted:
		a.generation(n)
		if n.Kind == swarm.NotifyGenerationStarted {
			a.noteGeneration(n)
		}
	case swarm.NotifyReasoningDelta:
		// Hosted tools flush on the stream-reader goroutine. Holding gate
		// keeps a late cumulative delta from rewriting a paragraph that
		// the tool boundary already persisted.
		a.gate.Lock()
		n = a.segmentReasoning(n)
		if strings.TrimSpace(n.Text) == "" {
			a.gate.Unlock()
			return
		}
		a.setReasoning(n)
		a.pushLive(n)
		a.gate.Unlock()

	case swarm.NotifyDelta:
		// answer text has started, so the thinking for this turn is complete.
		// The flush and the stored thought share gate so a reasoning timer
		// cannot broadcast the thought again after it has been sealed.
		a.gate.Lock()
		a.flushKeyLocked(liveKey(n.AgentID, swarm.NotifyReasoningDelta.String(), ""))
		a.flushReasoning(n.AgentID)
		a.gate.Unlock()
		a.setAnswer(n)
		a.pushLive(n)

	case swarm.NotifyToolCall:
		// an interim turn: persist its thinking and its commentary, then the call.
		// gate is held until the call is on the wire. Otherwise the coalesce
		// timer, having already claimed the commentary, broadcasts it after
		// the tool row and the transcript shows that paragraph twice.
		a.gate.Lock()
		a.flushAgentLiveLocked(n.AgentID)
		a.flushReasoning(n.AgentID)
		a.flushAnswer(n.AgentID)
		a.engine.record(a.event(n, n.Kind.String()))
		a.gate.Unlock()

	case swarm.NotifyToolCallDelta:
		// Arguments are still streaming; the call has not run. Live only,
		// same as an answer delta — storing each fragment would store the
		// arguments once per token.
		a.pushLive(n)

	case swarm.NotifyToolDelta:
		a.pushLive(n)

	case swarm.NotifyToolResult:
		a.gate.Lock()
		a.dropKeyLocked(liveKey(n.AgentID, swarm.NotifyToolDelta.String(), n.ToolCallID))
		a.engine.record(a.event(n, n.Kind.String()))
		a.gate.Unlock()

	case swarm.NotifyAgentMessage:
		// the swarm already hands over the complete text, so the pending
		// accumulator is dropped rather than persisted twice
		a.gate.Lock()
		a.dropLiveLocked(n.AgentID)
		a.flushReasoning(n.AgentID)
		a.clearAnswer(n.AgentID)
		a.engine.record(a.event(n, n.Kind.String()))
		a.gate.Unlock()

	case swarm.NotifyTurn:
		if n.MessageID != "" {
			a.generation(n)
			a.noteGeneration(n)
		}
		// The next model round is starting. Drop unpersisted deltas from a
		// preempted generate so a later tool_call cannot flush them as a
		// finished answer. gate covers the drop: a timer that already claimed
		// the delta must finish (or find nothing) before the boundary.
		a.gate.Lock()
		a.dropLiveLocked(n.AgentID)
		a.clearAnswer(n.AgentID)
		a.mu.Lock()
		delete(a.reasoning, n.AgentID)
		// Hosted tools can flush thinking after generation_started and before
		// the first swarm Recv. That Recv emits NotifyTurn for the same
		// output; dropping the cursor would lose message_id and the flushed
		// prefix, so later cumulative deltas would persist the paragraph again.
		if cursor := a.cursors[n.AgentID]; n.MessageID == "" || cursor.messageID != n.MessageID {
			delete(a.cursors, n.AgentID)
		}
		a.mu.Unlock()
		a.engine.emit(a.event(n, n.Kind.String()))
		a.gate.Unlock()

	case swarm.NotifyDone, swarm.NotifyError:
		// the run loop writes the final event itself, once the turn's status
		// is known; emitting here too would duplicate it
		a.gate.Lock()
		a.flushAgentLiveLocked(n.AgentID)
		a.flushAgent(n.AgentID)
		a.gate.Unlock()

	case swarm.NotifyFinished:
		a.gate.Lock()
		a.flushAgentLiveLocked(n.AgentID)
		a.flushAgent(n.AgentID)
		a.engine.record(a.event(n, n.Kind.String()))
		a.gate.Unlock()

	default:
		a.engine.record(a.event(n, n.Kind.String()))
	}
}

func (a *accumulator) setReasoning(n swarm.Notification) {
	a.mu.Lock()
	a.reasoning[n.AgentID] = outputSnapshot{text: n.Text, messageID: n.MessageID, segment: a.cursors[n.AgentID].segment}
	a.mu.Unlock()
}

func (a *accumulator) setAnswer(n swarm.Notification) {
	a.mu.Lock()
	a.answer[n.AgentID] = outputSnapshot{text: n.Text, messageID: n.MessageID}
	a.mu.Unlock()
}

func (a *accumulator) clearAnswer(agentID string) {
	a.mu.Lock()
	delete(a.answer, agentID)
	a.mu.Unlock()
}

func (a *accumulator) take(m map[string]outputSnapshot, agentID string) (outputSnapshot, string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	snapshot := m[agentID]
	delete(m, agentID)
	return snapshot, a.roles[agentID]
}

func (a *accumulator) flushReasoning(agentID string) {
	snapshot, role := a.take(a.reasoning, agentID)
	if strings.TrimSpace(snapshot.text) == "" {
		return
	}
	a.engine.record(store.Event{
		ThreadID: a.threadID, TurnID: a.turnID,
		Kind: KindReasoning, AgentID: agentID, Role: role, Text: snapshot.text, MessageID: snapshot.messageID,
		ReasoningSegment: snapshot.segment,
	})
}

func (a *accumulator) flushAnswer(agentID string) {
	snapshot, role := a.take(a.answer, agentID)
	if strings.TrimSpace(snapshot.text) == "" {
		return
	}
	a.engine.record(store.Event{
		ThreadID: a.threadID, TurnID: a.turnID,
		Kind: swarm.NotifyAgentMessage.String(), AgentID: agentID, Role: role, Text: snapshot.text, MessageID: snapshot.messageID,
	})
}

func (a *accumulator) flushAgent(agentID string) {
	a.flushReasoning(agentID)
	a.flushAnswer(agentID)
}

// flushAll persists whatever was still streaming when the turn ended. Without
// it, interrupting a turn mid-answer loses the partial answer on reload — the
// user would see text on screen that vanishes when they come back.
func (a *accumulator) flushAll() {
	a.gate.Lock()
	defer a.gate.Unlock()
	a.flushAllLiveLocked()
	a.mu.Lock()
	ids := make([]string, 0, len(a.reasoning)+len(a.answer))
	for id := range a.reasoning {
		ids = append(ids, id)
	}
	for id := range a.answer {
		ids = append(ids, id)
	}
	a.mu.Unlock()
	for _, id := range ids {
		a.flushAgent(id)
	}
}
