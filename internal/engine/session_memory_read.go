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
		firstSeq := make(map[string]int64)
		countedBuiltin := map[string]struct{}{}
		var pending []store.Event
		tokens, tools := lastTokens, 0
		var lastActivity string
		visit := func(event store.Event) {
			if event.Seq > attemptSeq && event.Kind != KindGoalContinued {
				tokens += estimateTextTokens(event.Text)
			}
			if lastActivity == "" {
				switch event.Kind {
				case swarm.NotifyToolCall.String(), KindBuiltinTool, swarm.NotifyAgentMessage.String(), swarm.NotifyDone.String():
					lastActivity = event.Kind
				}
			}
			if event.Seq <= th.SessionMemoryThroughSeq {
				return
			}
			role, _, relevant := reviewEventLine(event)
			if event.Kind == swarm.NotifyToolCall.String() {
				tools++
			} else if event.Kind == KindBuiltinTool {
				if part, ok := store.SessionMemoryBuiltinProjection(event); ok {
					if part.Key == "" {
						tools++
					} else if _, seen := countedBuiltin[part.Key]; !seen {
						countedBuiltin[part.Key] = struct{}{}
						tools++
					}
				}
			}
			if relevant || event.Kind == KindCleanup {
				firstSeq[event.TurnID] = event.Seq
			}
			if relevant && event.Kind != KindGoalContinued {
				pending = append(pending, event)
				_ = role
			}
		}
		err := reader.ScanSessionMemoryEvents(threadID, attemptSeq, snapshot.ThroughSeq, visit)
		if err != nil || skipSessionMemoryRefresh(force, tokens, lastTokens, sessionMemoryMinToolCalls, true) {
			return err
		}
		endedWithTool := lastActivity == swarm.NotifyToolCall.String() || lastActivity == KindBuiltinTool
		if lastActivity == "" {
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
		if skipSessionMemoryRefresh(force, tokens, lastTokens, tools, !endedWithTool) {
			return nil
		}
		// A failed attempt did not summarize its events. Re-read those bodies
		// only after later work has qualified for a new model call.
		if err := reader.ScanSessionMemoryEvents(threadID, th.SessionMemoryThroughSeq, attemptSeq, visit); err != nil || len(firstSeq) == 0 {
			return err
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
		// Pending was collected newest-first; restore chronological order so
		// assembly and newest-first projection match an in-memory event log.
		sort.SliceStable(pending, func(i, j int) bool { return pending[i].Seq < pending[j].Seq })
		lines := sessionMemoryLinesFromEvents(pending)
		input, _ := lines.input(th.SessionMemory, facts)
		refresh = sessionMemoryRefresh{thread: th, snapshot: snapshot, turnID: turnID, input: input, facts: facts, tokens: tokens}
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
