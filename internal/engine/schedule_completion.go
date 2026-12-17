package engine

import (
	"context"
	"fmt"
	"strings"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

const scheduleCompletionCue = "This turn is a scheduled check. The last response was empty and no tool result or report was recorded. Continue the current check in this same turn and return the result as text, or call report_schedule. Use tools when the task needs them. Empty findings in report_schedule mean nothing to surface."
const scheduledNoActivityReason = "scheduled_no_activity"

func (rt *runtime) recordScheduledCorrection(ctx context.Context, turn *store.Turn, reason string) error {
	return rt.writeScheduledCompletionEvent(ctx, store.Event{
		ThreadID: turn.ThreadID, TurnID: turn.ID, Kind: KindModelRetry, AgentID: swarm.DefaultManagerID,
		Text: fmt.Sprintf(`{"attempt":1,"cap":1,"reason":%q}`, reason),
	})
}

func (rt *runtime) writeScheduledCompletionEvent(ctx context.Context, ev store.Event) error {
	e := rt.engine
	e.recordMu.Lock()
	defer e.recordMu.Unlock()
	if _, dropped := e.droppedTurns[ev.TurnID]; dropped {
		return store.ErrNotFound
	}
	if err := e.store.AppendEventContext(ctx, &ev); err != nil {
		return fmt.Errorf("persist scheduled check %s: %w", ev.Kind, err)
	}
	if ev.Kind == scheduledToolProseRejected {
		// Full output is loaded by Trace only, never a live Chat payload.
		ev.Text = ""
	}
	e.broadcast(ev)
	return nil
}

// The protocol check has already rejected unexecuted tool markup. With
// automatic selection, a text answer alone satisfies this activity check.
func scheduledOutputRecorded(events []store.Event, final string) bool {
	if strings.TrimSpace(final) != "" {
		return true
	}
	for _, ev := range events {
		if ev.Kind == KindScheduleReport {
			return true
		}
		if ev.Kind == swarm.NotifyToolResult.String() && (ev.Text != modelRetryToolResult || ev.Err != modelRetryToolResult) {
			return true
		}
	}
	return false
}
