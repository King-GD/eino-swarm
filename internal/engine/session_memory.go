package engine

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/schema"
)

// KindSessionMemory is recorded when the rolling session briefing is
// refreshed. The transcript ignores it the way it ignores a generated title:
// the briefing is for later compact and for the reviewer, not a chat row.
const KindSessionMemory = "session_memory"

// SessionMemoryAgentID is who the briefing's model calls are attributed to.
const SessionMemoryAgentID = "session-memory"

const (
	sessionMemoryInitTokens    = 10_000
	sessionMemoryUpdateTokens  = 5_000
	sessionMemoryMinToolCalls  = 3
	sessionMemoryInputMaxRunes = compactSummaryMaxRunes * 4
	sessionMemoryToolClip      = 400
	sessionMemoryMessageClip   = 1200
)

// sessionMemoryPool serializes refreshes of one conversation. Two overlapping
// summarizer calls would each read the same through-seq and the later write
// would drop the earlier briefing's new events.
type sessionMemoryPool struct {
	mu       sync.Mutex
	stopped  bool
	inflight map[string]chan struct{}
	wg       sync.WaitGroup
}

func newSessionMemoryPool() sessionMemoryPool {
	return sessionMemoryPool{inflight: map[string]chan struct{}{}}
}

func (p *sessionMemoryPool) begin(threadID string) chan struct{} {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopped {
		return nil
	}
	if ch, ok := p.inflight[threadID]; ok {
		p.wg.Add(1)
		return ch
	}
	ch := make(chan struct{}, 1)
	p.inflight[threadID] = ch
	p.wg.Add(1)
	return ch
}

// spawn accounts for a post-turn wrapper before skip checks or begin().
// Shutdown would otherwise see wg==0 and return while briefing/review are
// already in flight, then refuse the review that was supposed to follow.
func (p *sessionMemoryPool) spawn() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopped {
		return false
	}
	p.wg.Add(1)
	return true
}

func (p *sessionMemoryPool) done() { p.wg.Done() }

func (p *sessionMemoryPool) stop() {
	p.mu.Lock()
	p.stopped = true
	p.mu.Unlock()
}

func (p *sessionMemoryPool) wait(d time.Duration) bool {
	finished := make(chan struct{})
	go func() {
		p.wg.Wait()
		close(finished)
	}()
	select {
	case <-finished:
		return true
	case <-time.After(d):
		return false
	}
}

// shouldRefreshSessionMemory is Claude Code's session-memory gate: first
// briefing after the init token floor, later ones after the window has grown
// and either enough tool calls landed or the last assistant turn was a
// natural break (no tools).
func shouldRefreshSessionMemory(tokens, lastTokens, toolsSince int, naturalBreak bool) bool {
	if tokens < sessionMemoryInitTokens {
		return false
	}
	if lastTokens <= 0 {
		return true
	}
	if tokens-lastTokens < sessionMemoryUpdateTokens {
		return false
	}
	return toolsSince >= sessionMemoryMinToolCalls || naturalBreak
}

func sessionMemoryPrompt() string {
	return `Write a dense briefing of the conversation so a later turn can continue the work, and so a later memory review can see what was learned.

Reply with only the briefing. No heading that announces this is a briefing.

The briefing must:
- use the same language the human used
- keep standing constraints, decisions already made, and names a later turn would otherwise have to rediscover
- record errors and how they were resolved
- record a procedure that worked or failed, in enough detail to follow again
- say what is still unfinished
- use the supplied worker lifecycle evidence for the listed turns; a previous briefing or assistant claim cannot establish creation, resume or execution
- ` + workerLifecycleGuidance + `
- stay shorter than the text it replaces
- not be a Tool/Human/Assistant transcript and not paste tool JSON`
}

func sessionMemoryInput(previous string, events []store.Event) string {
	body, _ := boundSessionMemoryInput(previous, events)
	return body
}

// boundSessionMemoryInput keeps previous briefing plus the newest events
// that fit the rune cap. Tool results are clipped harder than assistant
// text so one exec payload cannot crowd out the work.
func boundSessionMemoryInput(previous string, events []store.Event) (string, int64) {
	return sessionMemorySource(previous, events, events)
}

func sessionMemorySource(previous string, events, history []store.Event) (string, int64) {
	lines := sessionMemoryLinesFromEvents(events)
	return lines.input(previous, workerLifecycleFacts(history, workerFactTurns(events)))
}

// sessionMemoryLinesFromEvents projects newest-first briefing lines. Gateway
// agent_output.v2 fragments are concatenated in event_index order per call
// before the tool clip, matching chat projection of incremental frames.
func sessionMemoryLinesFromEvents(events []store.Event) sessionMemoryLines {
	assembled := assembleSessionMemoryBuiltinBodies(events)
	var lines sessionMemoryLines
	seenKey := map[string]struct{}{}
	for i := len(events) - 1; i >= 0 && !lines.full; i-- {
		ev := events[i]
		if ev.Kind == KindBuiltinTool {
			part, ok := store.SessionMemoryBuiltinProjection(ev)
			if !ok {
				continue
			}
			body := part.Body
			if part.Key != "" {
				if _, seen := seenKey[part.Key]; seen {
					continue
				}
				seenKey[part.Key] = struct{}{}
				body = assembled[part.Key]
				if body == "" {
					continue
				}
			}
			lines.add(ev.Seq, "tool", sessionMemoryBuiltinText(part.Tool, body))
			continue
		}
		if role, text, ok := reviewEventLine(ev); ok && ev.Kind != KindGoalContinued {
			lines.add(ev.Seq, role, text)
		}
	}
	return lines
}

func sessionMemoryBuiltinText(tool, body string) string {
	if tool != "" {
		return "[" + tool + "] " + body
	}
	return body
}

type sessionMemoryBuiltinFrag struct {
	index int
	seq   int64
	text  string
}

func assembleSessionMemoryBuiltinBodies(events []store.Event) map[string]string {
	grouped := map[string][]sessionMemoryBuiltinFrag{}
	for _, ev := range events {
		part, ok := store.SessionMemoryBuiltinProjection(ev)
		if !ok || part.Key == "" {
			continue
		}
		grouped[part.Key] = append(grouped[part.Key], sessionMemoryBuiltinFrag{
			index: part.Index, seq: ev.Seq, text: part.Body,
		})
	}
	out := make(map[string]string, len(grouped))
	for key, frags := range grouped {
		sort.SliceStable(frags, func(i, j int) bool {
			if frags[i].index != frags[j].index {
				return frags[i].index < frags[j].index
			}
			return frags[i].seq < frags[j].seq
		})
		byIndex := make(map[int]sessionMemoryBuiltinFrag, len(frags))
		order := make([]int, 0, len(frags))
		for _, frag := range frags {
			if _, seen := byIndex[frag.index]; !seen {
				order = append(order, frag.index)
			}
			byIndex[frag.index] = frag // same index: later seq wins
		}
		var b strings.Builder
		for _, index := range order {
			b.WriteString(byIndex[index].text)
		}
		body := b.String()
		if strings.TrimSpace(body) == "" || !store.SubstantiveSessionMemoryText(body) || store.ToolResultCannotSettle(body) {
			continue
		}
		out[key] = body
	}
	return out
}

type sessionMemoryLine struct {
	seq   int64
	text  string
	runes int
}

type sessionMemoryLines struct {
	lines []sessionMemoryLine
	runes int
	full  bool
}

func (p *sessionMemoryLines) add(seq int64, role, text string) {
	clipN := sessionMemoryMessageClip
	if role == "tool" {
		clipN = sessionMemoryToolClip
	}
	line := role + ": " + clip(text, clipN) + "\n\n"
	n := utf8.RuneCountInString(line)
	if p.runes+n > sessionMemoryInputMaxRunes && len(p.lines) != 0 {
		p.full = true
		return
	}
	p.lines = append(p.lines, sessionMemoryLine{seq, line, n})
	p.runes += n
}

func (p *sessionMemoryLines) input(previous, facts string) (string, int64) {
	prefix := facts
	if prev := acceptBriefing(withoutWorkerEvidence(previous), ""); prev != "" {
		prefix += "Previous briefing (model-written claims):\n" + clip(prev, compactSummaryMaxRunes) + "\n\n"
	}
	budget := max(sessionMemoryToolClip, sessionMemoryInputMaxRunes-utf8.RuneCountInString(prefix))
	count, used := 0, 0
	for _, line := range p.lines {
		if used+line.runes > budget && count > 0 {
			break
		}
		count++
		used += line.runes
	}
	var b strings.Builder
	b.WriteString(prefix)
	var through int64
	if count > 0 {
		through = p.lines[0].seq
		b.WriteString("New events:\n")
		for i := count - 1; i >= 0; i-- {
			b.WriteString(p.lines[i].text)
			through = max(through, p.lines[i].seq)
		}
	}
	body := strings.TrimSpace(b.String())
	if utf8.RuneCountInString(body) > sessionMemoryInputMaxRunes {
		body = clip(body, sessionMemoryInputMaxRunes-2)
	}
	return body, through
}

func skipSessionMemoryRefresh(force bool, tokens, lastTokens, toolsSince int, natural bool) bool {
	if shouldRefreshSessionMemory(tokens, lastTokens, toolsSince, natural) {
		return false
	}
	// A failed refresh stamps lastTokens so auto-compact cannot
	// resend the same payload on every Generate.
	return !force || lastTokens > 0
}

func estimateEventTokens(events []store.Event) int {
	n := 0
	for _, ev := range events {
		n += estimateTextTokens(ev.Text)
	}
	return n
}

func lastAssistantHadTools(events []store.Event) bool {
	for i := len(events) - 1; i >= 0; i-- {
		switch events[i].Kind {
		case "tool_call":
			return true
		case "agent_message", "done":
			return false
		}
	}
	return false
}

func eventsAfter(events []store.Event, through int64) []store.Event {
	if through <= 0 {
		return events
	}
	out := events[:0:0]
	for _, ev := range events {
		if ev.Seq > through {
			out = append(out, ev)
		}
	}
	return out
}

// postTurnMemoryKey marks optional work that must not follow a known routing
// outage with another model request. Explicit compact requests keep their own
// normal admission and error semantics.
type postTurnMemoryKey struct{}

func (e *Engine) syncSessionMemory(ctx context.Context, threadID, turnID string, force bool) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, e.sessionMemoryRefreshTimeout())
		defer cancel()
	}
	release, err := e.acquireSessionMemory(ctx, threadID)
	if err != nil || release == nil {
		return err
	}
	defer release()

	refresh, err := e.readSessionMemoryRefresh(ctx, threadID, turnID, force)
	if err != nil || refresh.input == "" {
		return err
	}
	return e.refreshSessionMemory(ctx, refresh)
}

func (e *Engine) acquireSessionMemory(ctx context.Context, threadID string) (func(), error) {
	gate := e.sessions.begin(threadID)
	if gate == nil {
		return nil, nil
	}
	select {
	case <-ctx.Done():
		e.sessions.done()
		return nil, ctx.Err()
	case gate <- struct{}{}:
		return func() {
			<-gate
			e.sessions.done()
		}, nil
	}
}

func (e *Engine) refreshSessionMemory(ctx context.Context, refresh sessionMemoryRefresh) error {
	th := refresh.thread
	resolved, err := e.pool.StoredConversationModel(th.ProviderID, th.Model)
	if err != nil {
		return e.finishSessionMemoryRefresh(refresh, "", err.Error(), err)
	}
	builder, err := e.pool.ModelBuilder(provider.WithChatDiscoveryRecovery(ctx), resolved.ID, resolved.Model, "",
		e.callRecorder(th.ID, refresh.turnID))
	if err != nil {
		return e.finishSessionMemoryRefresh(refresh, "", err.Error(), err)
	}
	out, err := compactGenerate(ctx, builder(SessionMemoryAgentID, SessionMemoryAgentID), []*schema.Message{
		schema.SystemMessage(sessionMemoryPrompt()),
		schema.UserMessage(refresh.input),
	})
	if err != nil {
		return e.finishSessionMemoryRefresh(refresh, "", err.Error(), err)
	}
	raw := ""
	if out != nil {
		raw = out.Content
	}
	// A briefing can be shorter than the original evidence and still repeat
	// a constraint that must carry into the next turn.
	summary := acceptBriefing(raw, "")
	if summary == "" {
		return e.finishSessionMemoryRefresh(refresh, "", briefingRejectReason(raw, refresh.input), nil)
	}
	return e.finishSessionMemoryRefresh(refresh, sessionMemoryWithFacts(summary, refresh.facts), "", nil)
}

func (e *Engine) finishSessionMemoryRefresh(refresh sessionMemoryRefresh, summary, errText string, cause error) error {
	fields := map[string]any{
		"session_memory_attempt_seq": refresh.snapshot.ThroughSeq,
		"session_memory_tokens":      max(1, refresh.tokens),
	}
	var through int64
	if summary != "" {
		through = refresh.snapshot.ThroughSeq
		fields["session_memory"] = summary
		fields["session_memory_through_seq"] = through
	}
	event := sessionMemoryEvent(refresh.thread.ID, refresh.turnID, summary, through, errText)
	return errors.Join(cause, e.persistSessionMemory(refresh.thread, refresh.snapshot, fields, event))
}

func (e *Engine) persistSessionMemory(thread *store.Thread, snapshot store.SessionMemorySnapshot, fields map[string]any, event store.Event) error {
	e.recordMu.Lock()
	defer e.recordMu.Unlock()
	if _, dropped := e.droppedTurns[event.TurnID]; dropped {
		return nil
	}
	applied, err := e.store.SaveSessionMemory(thread, snapshot, fields)
	if err != nil {
		e.recordLocked(sessionMemoryEvent(event.ThreadID, event.TurnID, "", 0, err.Error()))
		return err
	}
	if applied {
		e.recordLocked(event)
	}
	return nil
}

func sessionMemoryEvent(threadID, turnID, summary string, through int64, errText string) store.Event {
	body := ""
	if errText == "" {
		raw, _ := json.Marshal(compactPayload{Summary: summary, ThroughSeq: through})
		body = string(raw)
	}
	return store.Event{
		ThreadID: threadID, TurnID: turnID,
		Kind: KindSessionMemory, AgentID: SessionMemoryAgentID,
		Text: body, Err: errText,
	}
}

// scheduleSessionAndReview refreshes the rolling briefing, then starts the
// post-turn memory review. Both are extras: a queued follow-up must not wait
// for either, or the composer looks idle with a message that never starts.
func (e *Engine) scheduleSessionAndReview(threadID string, turn *store.Turn, status string,
	pc *projectContext, final string,
) {
	if !e.sessions.spawn() {
		return
	}
	turnID := ""
	if turn != nil {
		turnID = turn.ID
	}
	go func() {
		defer e.sessions.done()
		defer func() {
			if r := recover(); r != nil {
				e.log.Error("session briefing panicked", "turn", turnID, "panic", r)
			}
		}()
		ctx := context.WithValue(provider.WithoutRouteRecovery(context.Background()), postTurnMemoryKey{}, true)
		if err := e.syncSessionMemory(ctx, threadID, turnID, false); err != nil {
			e.log.Warn("could not refresh the session briefing", "turn", turnID, "err", err)
		}
		e.scheduleReview(threadID, turn, status, pc, final)
	}()
}

func (e *Engine) sessionMemoryOf(threadID string) string {
	th, err := e.store.GetThread(threadID)
	if err != nil {
		return ""
	}
	return acceptBriefing(th.SessionMemory, "")
}

func (e *Engine) sessionMemoryRefreshTimeout() time.Duration {
	if e == nil || e.cfg == nil {
		return config.DefaultRequestTimeout
	}
	models := e.cfg.ModelsSnapshot()
	if len(models.Providers) == 0 {
		return config.DefaultRequestTimeout
	}
	def := strings.TrimSpace(models.Default)
	for _, p := range models.Providers {
		if def == "" || p.ID == def {
			return p.Timeout()
		}
	}
	return models.Providers[0].Timeout()
}

func mergeSessionProgress(previous, progress string) string {
	progress = acceptBriefing(progress, "")
	prev := acceptBriefing(previous, "")
	if progress == "" {
		return prev
	}
	if prev == "" {
		return clip(progress, compactSummaryMaxRunes)
	}
	return clip(progress+"\n\n"+prev, compactSummaryMaxRunes)
}

func (e *Engine) mergeSessionMemory(threadID, turnID, progress string) {
	progress = acceptBriefing(progress, "")
	if progress == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), e.sessionMemoryRefreshTimeout())
	defer cancel()
	release, err := e.acquireSessionMemory(ctx, threadID)
	if err != nil || release == nil {
		return
	}
	defer release()

	var summary string
	var thread *store.Thread
	var source store.SessionMemorySnapshot
	err = e.store.ReadSessionMemorySnapshot(ctx, threadID, func(reader *store.Store, th *store.Thread, snapshot store.SessionMemorySnapshot) error {
		thread, source = th, snapshot
		summary = mergeSessionProgress(withoutWorkerEvidence(th.SessionMemory), progress)
		if summary == "" || summary == strings.TrimSpace(th.SessionMemory) {
			summary = ""
			return nil
		}
		if turnID != "" {
			facts, err := e.workerLifecycleFactsAt(ctx, reader, threadID, snapshot.ThroughSeq, []string{turnID})
			if err != nil {
				return err
			}
			summary = sessionMemoryWithFacts(summary, facts)
		}
		return nil
	})
	if err != nil {
		if thread != nil {
			e.record(sessionMemoryEvent(threadID, turnID, "", 0, err.Error()))
		}
		return
	}
	if summary != "" {
		event := sessionMemoryEvent(threadID, turnID, summary, thread.SessionMemoryThroughSeq, "")
		if err := e.persistSessionMemory(thread, source, map[string]any{"session_memory": summary}, event); err != nil {
			e.log.Warn("could not merge session briefing", "thread", threadID, "err", err)
		}
	}
}
