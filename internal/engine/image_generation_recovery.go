package engine

import (
	"context"
	"errors"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// An interrupted ADK tool can return to the manager before its HTTP goroutine
// unwinds. Finalization closes its durable card and revokes that goroutine's
// right to publish a result. An abandoned turn is settled by its successor.
func (rt *runtime) settleLiveImage(turn *store.Turn, stopped bool) error {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.turnID != turn.ID || rt.abandoned {
		return nil
	}
	var failures []error
	for id, attempt := range rt.imageAttempts {
		if !attempt.pending {
			continue
		}
		attempt.pending = false
		if err := rt.engine.recordImageEvent(context.Background(), interruptedImageStage(turn, id, stopped)); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func interruptedImageStage(turn *store.Turn, callID string, stopped bool) store.Event {
	if stopped {
		return imageStage(turn, callID, "cancelled", "image_generation_cancelled")
	}
	return imageStage(turn, callID, "unknown", errImageUnknown.Error())
}

func latestImageStage(events []store.Event, turnID, callID string) *store.Event {
	for i := len(events) - 1; i >= 0; i-- {
		ev := &events[i]
		if ev.TurnID == turnID && ev.Kind == KindImageGeneration && (callID == "" || ev.ToolCallID == callID) {
			return ev
		}
	}
	return nil
}

// Restore uses the shared checkpoint read. The running receipt was written
// before the image POST, and is authority to recover the card, never to POST.
func (e *Engine) restoreImageGeneration(ctx context.Context, turn *store.Turn, stopped bool, snapshot *restoreSnapshot) (bool, error) {
	if !turn.ImageCommand {
		if snapshot == nil {
			var err error
			snapshot, err = e.readRestoreSnapshot(ctx, turn.ThreadID)
			if err != nil {
				return false, err
			}
		}
		seen := make(map[string]bool)
		for i := len(snapshot.events) - 1; i >= 0; i-- {
			ev := &snapshot.events[i]
			if ev.TurnID != turn.ID || ev.Kind != KindImageGeneration || seen[ev.ToolCallID] {
				continue
			}
			seen[ev.ToolCallID] = true
			if ev.Text == "running" {
				if err := e.recordImageEvent(ctx, interruptedImageStage(turn, ev.ToolCallID, stopped)); err != nil {
					return false, err
				}
			}
		}
		return false, nil
	}
	var stage *store.Event
	if snapshot != nil {
		stage = latestImageStage(snapshot.events, turn.ID, "")
	} else {
		var err error
		stage, err = e.store.LatestImageGeneration(ctx, turn.ThreadID, turn.ID)
		if err != nil {
			return turn.ImageCommand, err
		}
	}
	if stage != nil && stage.Text == "running" {
		settled := interruptedImageStage(turn, stage.ToolCallID, stopped)
		if err := e.recordImageEvent(ctx, settled); err != nil {
			return turn.ImageCommand, err
		}
		stage = &settled
	}
	status, code := store.TurnError, "image_generation_failed"
	if e.confirmedImage(turn, turn.ID, stage) {
		status, code = store.TurnDone, ""
	} else if stopped || stage != nil && stage.Text == "cancelled" {
		status, code = store.TurnCancelled, "interrupted"
	} else if stage != nil && stage.Text == "completed" {
		code = errImageUnknown.Error()
	} else if stage != nil && stage.Err != "" {
		code = stage.Err
	}
	return true, e.finishImageCommand(turn, status, code)
}

func (e *Engine) confirmedImage(turn *store.Turn, callID string, stage *store.Event) bool {
	if stage == nil || stage.Text != "completed" || stage.Err != "" || !isManagerAgent(stage.AgentID) ||
		stage.ThreadID != turn.ThreadID || stage.TurnID != turn.ID || callID == "" || stage.ToolCallID != callID ||
		len(stage.Images) != 1 || stage.MessageID != stage.Images[0].ID {
		return false
	}
	file, _, err := e.openGeneratedMedia(turn.ThreadID, stage.Images[0])
	if err != nil {
		return false
	}
	return file.Close() == nil
}

func (e *Engine) orphanedImageToolResult(turn *store.Turn, call orphanedToolCall, events []store.Event) (string, string, bool) {
	if toolCallName(call.Text) != generateImageToolName || !isManagerAgent(call.AgentID) {
		return "", "", false
	}
	stage := latestImageStage(events, turn.ID, call.ToolCallID)
	if stage == nil || stage.ToolCallID != call.ToolCallID || stage.Text == "running" || stage.Text == "unknown" {
		return swarm.HandoffUnknownToolResult, errImageUnknown.Error(), true
	}
	if stage.Text == "completed" {
		// The same media ID attributed to different calls is contradictory.
		for i := range events {
			other := &events[i]
			if other.TurnID == turn.ID && other.Kind == KindImageGeneration && other.ToolCallID != call.ToolCallID && other.MessageID == stage.MessageID && other.Text == "completed" {
				return swarm.HandoffUnknownToolResult, errImageUnknown.Error(), true
			}
		}
		if !e.confirmedImage(turn, call.ToolCallID, stage) {
			return swarm.HandoffUnknownToolResult, errImageUnknown.Error(), true
		}
		return imageToolResult(nil), "", true
	}
	code := stage.Err
	if code == "" {
		code = errImageUnknown.Error()
	}
	return imageToolFailure(code), code, true
}
