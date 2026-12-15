package engine

import (
	"context"
	"encoding/json"
	"sort"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// restoreSnapshot is immutable startup input. It is passed to the resumed
// turn's bootstrap, never reused as a cache for later user work.
type restoreSnapshot struct {
	threadID        string
	events          []store.Event
	checkpoint      *restartCheckpoint
	checkpointEvent *store.Event
	running         []swarm.RestoredWorker
	finished        []swarm.FinishedWorker
}

func firstRestore(snapshots []*restoreSnapshot) *restoreSnapshot {
	if len(snapshots) > 0 {
		return snapshots[0]
	}
	return nil
}

func (e *Engine) loadRestoreSnapshot(ctx context.Context, threadID string) (*restoreSnapshot, error) {
	s, err := e.readRestoreSnapshot(ctx, threadID)
	if err != nil {
		return nil, err
	}
	e.generations.Lock()
	if e.generations.threads == nil {
		e.generations.threads = map[string]*generationLog{}
	}
	if e.generations.threads[threadID] == nil {
		log := &generationLog{open: map[string]store.Event{}, pending: map[string]store.Event{}}
		for _, ev := range s.events {
			log.apply(ev)
		}
		e.generations.threads[threadID] = log
	}
	e.generations.Unlock()
	return s, nil
}

// readRestoreSnapshot only reads immutable recovery input. Registry claim may
// hold rt.mu, while generation notifications take generations before rt.mu;
// this path must not initialize the generation cache or acquire its lock.
func (e *Engine) readRestoreSnapshot(ctx context.Context, threadID string) (*restoreSnapshot, error) {
	cp, accepted, err := e.readStartupCheckpoint(ctx, threadID)
	if err != nil {
		return nil, err
	}
	s := &restoreSnapshot{threadID: threadID, checkpointEvent: cp, checkpoint: accepted}
	cutoff := int64(0)
	if accepted != nil && len(accepted.ManagerHistory) > 0 {
		cutoff = cp.Seq
	}
	var pendingIDs []string
	if s.checkpoint != nil {
		open := map[string]bool{}
		for _, msg := range s.checkpoint.ManagerHistory {
			if msg == nil {
				continue
			}
			for _, call := range msg.ToolCalls {
				open[call.ID] = true
			}
			if msg.Role == "tool" && msg.Content != swarm.HandoffUnknownToolResult {
				delete(open, msg.ToolCallID)
			}
		}
		for id := range open {
			pendingIDs = append(pendingIDs, id)
		}
	}
	// A committed report can have a synthetic result in checkpoint history.
	// Include its exact call in this one filtered read, even if that history
	// considered the call closed, so receipt repair never rereads the full turn.
	reportIDs, err := e.startupScheduleReportCalls(threadID)
	if err != nil {
		return nil, err
	}
	pendingIDs = append(pendingIDs, reportIDs...)
	s.events, err = e.store.ListRecoveryEvents(ctx, threadID, cutoff, pendingIDs...)
	if err != nil {
		return nil, err
	}
	index := -1
	if s.checkpoint != nil {
		s.events = append(s.events, *cp)
		sort.Slice(s.events, func(i, j int) bool { return s.events[i].Seq < s.events[j].Seq })
		for i := range s.events {
			if s.events[i].Seq == cp.Seq {
				index = i
				break
			}
		}
	}
	s.running, s.finished = orphanedWorkersFromCheckpoint(s.events, s.checkpoint, index)
	return s, nil
}

func (e *Engine) readStartupCheckpoint(ctx context.Context, threadID string) (*store.Event, *restartCheckpoint, error) {
	var accepted *restartCheckpoint
	cp, err := e.store.LatestEventOfKind(ctx, threadID, KindRestartCheckpoint, func(event *store.Event) bool {
		var checkpoint restartCheckpoint
		if json.Unmarshal([]byte(event.Text), &checkpoint) != nil || checkpoint.Version != 1 {
			return false
		}
		accepted = &checkpoint
		return true
	})
	return cp, accepted, err
}

func (e *Engine) startupScheduleReportCalls(threadID string) ([]string, error) {
	reports, err := e.store.ListScheduleReportsForRecovery(threadID)
	if err != nil {
		return nil, err
	}
	var calls []string
	for i := range reports {
		row := &reports[i]
		payload, failure := decodeRestoredScheduleAnswer(&store.Turn{ID: row.TurnID, ThreadID: threadID}, row)
		if failure != nil {
			return nil, failure
		}
		if payload.ToolCallID == "" {
			return nil, &scheduleAnswerError{Code: "answer_restore_invalid"}
		}
		calls = append(calls, payload.ToolCallID)
	}
	return calls, nil
}

func (e *Engine) restoreTurnEvents(turnID string, snapshots ...*restoreSnapshot) ([]store.Event, error) {
	if s := firstRestore(snapshots); s != nil {
		events := make([]store.Event, 0)
		for _, ev := range s.events {
			if ev.TurnID == turnID {
				events = append(events, ev)
			}
		}
		return events, nil
	}
	return e.store.ListTurnEvents(turnID)
}

func (e *Engine) recordRestoreResult(turn *store.Turn, events, checkpoints int, started time.Time, restoreErr, contextErr error) {
	phase, category := "restored", ""
	if restoreErr != nil {
		phase, category = "failed", "restore_error"
		if contextErr != nil {
			phase, category = "cancelled", "context_cancelled"
		}
	}
	body, _ := json.Marshal(struct {
		Phase           string `json:"phase"`
		ErrorCategory   string `json:"error_category,omitempty"`
		DurationMS      int64  `json:"duration_ms"`
		ScannedEvents   int    `json:"scanned_events"`
		CheckpointReads int    `json:"checkpoint_reads"`
	}{phase, category, time.Since(started).Milliseconds(), events, checkpoints})
	e.record(store.Event{ThreadID: turn.ThreadID, TurnID: turn.ID, Kind: "engine_restore", AgentID: swarm.DefaultManagerID, Text: string(body)})
	e.log.Info("engine conversation restoration", "phase", phase, "error_category", category, "thread", turn.ThreadID, "turn", turn.ID, "duration_ms", time.Since(started).Milliseconds(), "scanned_events", events, "checkpoint_reads", checkpoints)
}

func isManagerRetry(event *store.Event) bool {
	return event.Kind == KindFailureContinued && isManagerAgent(event.AgentID)
}

// currentAttemptEvents takes one turn's ordered trace. A retry retains the
// original input, completed tools and worker history, but only events after
// the latest manager retry can supply a checkpoint or terminal result.
// Explicit Stop is checked independently across the entire turn.
func currentAttemptEvents(events []store.Event) []store.Event {
	for i := len(events) - 1; i >= 0; i-- {
		if isManagerRetry(&events[i]) {
			return events[i+1:]
		}
	}
	return events
}

func checkpointFromRestoreEvents(events []store.Event, snapshots []*restoreSnapshot) (*restartCheckpoint, int) {
	if s := firstRestore(snapshots); s != nil {
		if s.checkpointEvent != nil {
			for i, ev := range events {
				if ev.Seq == s.checkpointEvent.Seq {
					return s.checkpoint, i
				}
			}
		}
		return nil, -1
	}
	return latestRestartCheckpoint(events)
}
