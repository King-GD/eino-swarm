package engine

import (
	"errors"
	"fmt"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// KindRewound marks where a conversation was truncated so a user message can
// be resent from that position; its text is the first removed seq. A live
// client needs the cut point to drop the rows that just vanished, and one
// that lagged or reconnected finds it through catch-up because it is stored.
const KindRewound = store.KindRewound

var rewindWait = 30 * time.Second

func (e *Engine) peekRewind(threadID string, fromSeq int64) ([]store.ImageRef, error) {
	ev, err := e.store.GetEvent(threadID, fromSeq)
	if err != nil {
		return nil, err
	}
	if ev.Kind != KindUser {
		return nil, ErrNotRewindable
	}
	return append([]store.ImageRef(nil), ev.Images...), nil
}

func (e *Engine) applyRewind(threadID string, fromSeq int64) error {
	return e.commitRewind(threadID, fromSeq, nil)
}

func (e *Engine) commitRewind(threadID string, fromSeq int64, edit *store.RewindReplacement) error {
	rt := e.runtimeFor(threadID)
	if st := rt.status(); st.Running {
		runningID := st.TurnID
		rt.interrupt()
		rt.waitIdle(rewindWait)
		if rt.status().Running {
			return fmt.Errorf("engine: the running turn did not stop in time")
		}
		// waitIdle is the runtime going idle, which happens *before* the
		// terminal event is recorded. Truncating in that window lets done
		// land after the cut. Wait until FinishTurn so that row is in, then
		// delete it with everything else from this seq.
		e.waitTurnClosed(runningID, rewindWait)
	}

	// Storage commits the cut and its replay marker together. Publish under
	// recordMu so a later event cannot reach the subscriber before the cut.
	// The runtime lock keeps a parked Registry's durable owner in step with
	// the cut. Failed writes leave that Registry attached to the old turn.
	rt.mu.Lock()
	if rt.running {
		rt.mu.Unlock()
		return ErrBusy
	}
	e.recordMu.Lock()
	var marker store.Event
	var drop []string
	var err error
	var retired *swarm.Registry
	if edit == nil {
		marker, drop, err = e.store.TruncateFromEventSeq(threadID, fromSeq)
	} else {
		edit.UserEvent = store.Event{Kind: KindUser, AgentID: swarm.DefaultManagerID, Text: edit.Turn.UserText, Images: edit.Message.Images}
		marker, drop, err = e.store.ReplaceFromEventSeq(fromSeq, edit)
	}
	if err == nil {
		for _, id := range drop {
			e.droppedTurns[id] = struct{}{}
			if rt.turnID == id && rt.parked != nil {
				retired, rt.parked = rt.parked, nil
				rt.dropParkedMCPExecutionLocked(retired)
				if rt.workerAccounting != nil && rt.workerAccounting.registry == retired {
					rt.workerAccounting = nil
				}
			}
		}
		e.broadcast(marker)
		if edit != nil {
			if edit.BeforeUser != nil {
				e.broadcast(*edit.BeforeUser)
			}
			edit.Turn.UserEventStored = true
			e.broadcast(edit.UserEvent)
		}
	}
	e.recordMu.Unlock()
	rt.mu.Unlock()
	if err != nil {
		return err
	}
	if retired != nil {
		retired.Close()
	}
	e.generations.Lock()
	delete(e.generations.threads, threadID)
	e.generations.Unlock()
	e.reindex(threadID)
	return nil
}

// The edit already owns its new timeline position. Expose preparation errors
// on that turn, where it can be retried, and acknowledge the committed input.
func (e *Engine) finishCommittedEdit(turn *store.Turn, cause error) (*store.Turn, error) {
	if err := e.store.FinishTurn(turn.ID, store.TurnError, "", cause.Error()); err != nil {
		e.logPersistFailure("could not close accepted edit", err, "thread", turn.ThreadID, "turn", turn.ID)
		return turn, nil
	}
	turn.Status, turn.Error = store.TurnError, cause.Error()
	e.record(store.Event{ThreadID: turn.ThreadID, TurnID: turn.ID, Kind: swarm.NotifyError.String(),
		AgentID: swarm.DefaultManagerID, Err: turn.Error})
	return turn, nil
}

func (e *Engine) waitTurnClosed(turnID string, d time.Duration) {
	if turnID == "" {
		return
	}
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		turn, err := e.store.GetTurn(turnID)
		if errors.Is(err, store.ErrNotFound) {
			return
		}
		if err == nil && turn.Status != store.TurnRunning {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (e *Engine) loadImageInputs(threadID string, refs []store.ImageRef) []ImageInput {
	if len(refs) == 0 {
		return nil
	}
	images := make([]ImageInput, 0, len(refs))
	for _, ref := range refs {
		data, mime, err := e.ReadInputImage(threadID, ref.ID)
		if err != nil {
			e.log.Warn("could not reload a pasted image", "thread", threadID, "image", ref.ID, "err", err)
			continue
		}
		if ref.MIME != "" {
			mime = ref.MIME
		}
		images = append(images, ImageInput{Name: ref.Name, MIME: mime, Data: data})
	}
	return images
}
