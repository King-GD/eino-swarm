package engine

import (
	"context"
	"sort"
	"unicode/utf8"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

type sessionMemoryRefresh struct {
	thread   *store.Thread
	snapshot store.SessionMemorySnapshot
	turnID   string
	input    string
	facts    string
	answers  hostedAnswers
	tokens   int
}

func (e *Engine) readSessionMemoryRefresh(ctx context.Context, threadID, turnID string, force bool) (sessionMemoryRefresh, error) {
	var refresh sessionMemoryRefresh
	err := e.store.ReadSessionMemorySnapshot(ctx, threadID, func(reader *store.Store, th *store.Thread, snapshot store.SessionMemorySnapshot) error {
		if ctx.Value(postTurnMemoryKey{}) == true && e.pool.RouteUnavailable(th.ProviderID) {
			return nil
		}
		attemptSeq, lastTokens := th.SessionMemoryAttemptSeq, th.SessionMemoryTokens
		if attemptSeq == 0 {
			// Old stores can locate the last successful refresh, but cannot
			// locate a failed attempt by its old cumulative token estimate.
			attemptSeq = th.SessionMemoryThroughSeq
			if attemptSeq == 0 {
				lastTokens = 0
			} else if lastTokens == 0 {
				// Rewind can remove a failed newer attempt while retaining an
				// accepted briefing. The next run still uses the update floor.
				lastTokens = sessionMemoryInitTokens
			}
		}
		if snapshot.ThroughSeq <= attemptSeq {
			return nil
		}
		var lines sessionMemoryLines
		firstSeq := make(map[string]int64)
		tokens, tools := lastTokens, 0
		var lastActivity string
		var sawBuiltin bool
		visit := func(event store.Event) {
			role, body, relevant := projectedEventLine(event, false)
			if event.Kind == KindBuiltinTool {
				// Count citable result text, never envelopes, private fields
				// or per-frame overhead. Completed agents are counted below.
				sawBuiltin = true
				event.Text = body
			}
			if event.Seq > attemptSeq && event.Kind != KindGoalContinued {
				tokens += estimateTextTokens(event.Text)
			}
			if lastActivity == "" {
				switch event.Kind {
				case KindUser, swarm.NotifyToolCall.String(), KindBuiltinTool, swarm.NotifyAgentMessage.String(), swarm.NotifyDone.String():
					lastActivity = event.Kind
				}
			}
			if event.Seq <= th.SessionMemoryThroughSeq {
				return
			}
			if event.Kind == swarm.NotifyToolCall.String() || (event.Kind == KindBuiltinTool && relevant) {
				tools++
			}
			if relevant || event.Kind == KindCleanup {
				firstSeq[event.TurnID] = event.Seq
			}
			if relevant && event.Kind != KindGoalContinued && !lines.full {
				lines.add(event.Seq, role, body)
			}
		}
		err := reader.ScanSessionMemoryEvents(threadID, attemptSeq, snapshot.ThroughSeq, visit)
		if err != nil || (!force && !sawBuiltin && !shouldRefreshSessionMemory(tokens, lastTokens, sessionMemoryMinToolCalls, true)) {
			return err
		}
		rows, err := reader.ListSessionGatewayEvents(ctx, threadID, snapshot.ThroughSeq)
		if err != nil {
			return err
		}
		answers := sessionHostedAnswers(rows)
		for _, answer := range answers {
			if answer.completed > attemptSeq {
				tokens += estimateTextTokens(answer.text)
			}
			if answer.completed > th.SessionMemoryThroughSeq {
				tools++
			}
		}
		// A new completed answer must reach an imminent fold even below the
		// update floor. A failed attempt still consumes this one opportunity.
		freshAnswer := force && answers.through() > attemptSeq
		if !freshAnswer && skipSessionMemoryRefresh(force, tokens, lastTokens, sessionMemoryMinToolCalls, true) {
			return nil
		}
		endedWithTool := lastActivity == swarm.NotifyToolCall.String() || lastActivity == KindBuiltinTool
		// A new user request also ends any tool-only tail in the prior turn.
		if lastActivity == "" || lastActivity == KindUser {
			endedWithTool, err = reader.SessionMemoryEndsWithTool(threadID, snapshot.ThroughSeq)
			if err != nil {
				return err
			}
		}
		if endedWithTool && tools < sessionMemoryMinToolCalls && th.SessionMemoryThroughSeq < attemptSeq {
			priorTools, err := reader.SessionMemoryToolCalls(threadID, th.SessionMemoryThroughSeq, attemptSeq)
			if err != nil {
				return err
			}
			tools += int(priorTools)
		}
		if !freshAnswer && skipSessionMemoryRefresh(force, tokens, lastTokens, tools, !endedWithTool) {
			return nil
		}
		// A failed attempt did not summarize its events. Re-read those bodies
		// only after later work has qualified for a new model call.
		if err := reader.ScanSessionMemoryEvents(threadID, th.SessionMemoryThroughSeq, attemptSeq, visit); err != nil {
			return err
		}
		for _, answer := range answers {
			if prev, ok := firstSeq[answer.turn]; answer.completed > th.SessionMemoryThroughSeq && (!ok || answer.completed < prev) {
				firstSeq[answer.turn] = answer.completed
			}
		}
		if len(firstSeq) == 0 {
			return nil
		}
		facts, err := e.workerLifecycleFactsAt(ctx, reader, threadID, snapshot.ThroughSeq, sessionMemoryFactTurns(firstSeq))
		if err != nil {
			return err
		}
		if turnID == "" {
			turnID, err = reader.LatestTurnID(threadID)
			if err != nil {
				return err
			}
		}
		input, _ := lines.input(th.SessionMemory, facts, answers)
		refresh = sessionMemoryRefresh{thread: th, snapshot: snapshot, turnID: turnID, input: input, facts: facts, answers: answers, tokens: tokens}
		return nil
	})
	return refresh, err
}

// The previous selection ordered turns by their first relevant event, even
// when a parked worker contributed a later event to an earlier turn.
func sessionMemoryFactTurns(firstSeq map[string]int64) []string {
	turns := make([]string, 0, len(firstSeq))
	for turn := range firstSeq {
		turns = append(turns, turn)
	}
	sort.Slice(turns, func(i, j int) bool { return firstSeq[turns[i]] < firstSeq[turns[j]] })
	return turns[max(0, len(turns)-workerFactTurnLimit):]
}

func sessionMemoryWithFacts(summary, facts string) string {
	summary = withoutWorkerEvidence(summary)
	if facts != "" {
		summary = facts + workerBriefingLabel + summary
	}
	if utf8.RuneCountInString(summary) > compactSummaryMaxRunes {
		return clip(summary, compactSummaryMaxRunes-2)
	}
	return summary
}
