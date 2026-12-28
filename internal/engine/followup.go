package engine

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// EnqueueFollowup records a message to run after the current turn finishes.
// It is not steering: the manager will not see this text until a later turn.
// Nothing running is idle, not a silent queue that never flushes.
func (e *Engine) EnqueueFollowup(threadID, text string) (*store.Followup, error) {
	return e.EnqueueFollowupWithScope(threadID, text, false)
}

// EnqueueFollowupWithScope retains the mode observed before reading the body.
func (e *Engine) EnqueueFollowupWithScope(threadID, text string, requirePlanning bool) (*store.Followup, error) {
	return e.enqueueFollowupInput(threadID, &UserInput{Text: text, RequirePlanning: requirePlanning})
}

func (e *Engine) enqueueFollowupInput(threadID string, in *UserInput) (*store.Followup, error) {
	text := strings.TrimSpace(in.Text)
	if IsImageCommand(text) || IsOCRCommand(text) {
		return nil, ErrBusy
	}
	th, err := e.store.GetThread(threadID)
	if err != nil {
		return nil, err
	}
	if in.RequirePlanning && !th.PlanMode {
		return nil, store.ErrPlanChanged
	}
	in.planningOnly = in.planningOnly || th.PlanMode
	if _, _, err := e.hydrateUserInput(threadID, *in, "engine: an empty follow-up has nothing to wait for"); err != nil {
		return nil, err
	}
	rt := e.deliveryRuntime(threadID)
	if rt == nil {
		return nil, ErrIdle
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if !rt.running || rt.userStopped || rt.abandoned {
		return nil, ErrIdle
	}
	refs, err := e.saveInputImages(threadID, in.Images)
	if err != nil {
		return nil, err
	}
	item, err := e.store.EnqueueFollowupInput(threadID, text, in.Files, refs, in.planningOnly)
	if err != nil {
		e.discardInputImageRefs(threadID, refs)
	}
	return item, err
}

// ListFollowups returns waiting messages in the order they were typed.
func (e *Engine) ListFollowups(threadID string) ([]store.Followup, error) {
	if _, err := e.store.GetThread(threadID); err != nil {
		return nil, err
	}
	return e.store.ListFollowups(threadID)
}

// FollowupSnapshot orders queue reads from the current engine independently of
// conversation event sequences, which do not change for every queue mutation.
type FollowupSnapshot struct {
	Epoch string `json:"epoch"`
	Seq   uint64 `json:"seq"`
}

type followupSnapshotReader struct {
	mu     sync.Mutex
	latest FollowupSnapshot
}

// ReadFollowupSnapshot serializes sampling and numbering so a Watch push and
// an RPC acknowledgement can be delivered in either order.
func (e *Engine) ReadFollowupSnapshot(threadID string) ([]store.Followup, FollowupSnapshot, error) {
	read := &e.followupReads
	read.mu.Lock()
	defer read.mu.Unlock()
	rows, err := e.ListFollowups(threadID)
	if err != nil {
		return nil, FollowupSnapshot{}, err
	}
	if read.latest.Epoch == "" {
		read.latest.Epoch = store.NewID("fqs_")
	}
	read.latest.Seq++
	return rows, read.latest, nil
}

// DeleteFollowup drops one waiting message. Missing is not found.
func (e *Engine) DeleteFollowup(threadID, id string) error {
	return e.DeleteFollowupRevision(threadID, id, nil)
}

// DeleteFollowupRevision leaves a replacement untouched if the draft
// copied a different version of this waiting message.
func (e *Engine) DeleteFollowupRevision(threadID, id string, expected *int64) error {
	release, err := e.beginAdmission()
	if err != nil {
		return err
	}
	defer release()
	if _, err := e.store.GetThread(threadID); err != nil {
		return err
	}
	item, err := e.store.TakeFollowupRevision(threadID, id, expected)
	if err == nil {
		e.discardInputImageRefs(threadID, item.Images)
	}
	return err
}

// RequeueFollowup saves an edited waiting message at the back of the FIFO.
// The queue can outlive the turn that created it (Stop leaves rows), so this
// does not require a running turn.
func (e *Engine) RequeueFollowup(threadID, id, text string) (*store.Followup, error) {
	return e.RequeueFollowupWithScope(threadID, id, text, false)
}

// RequeueFollowupWithScope protects the edit even when the original row
// came from an execution turn and the editor is now planning.
func (e *Engine) RequeueFollowupWithScope(threadID, id, text string, requirePlanning bool) (*store.Followup, error) {
	if IsImageCommand(text) || IsOCRCommand(text) {
		return nil, ErrBusy
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, fmt.Errorf("engine: an empty follow-up has nothing to wait for")
	}
	if requirePlanning {
		rt := e.runtimeFor(threadID)
		rt.planStateMu.Lock()
		defer rt.planStateMu.Unlock()
		if err := rt.requirePlanning(); err != nil {
			return nil, err
		}
	}
	return e.store.RequeueFollowup(threadID, id, text)
}

// SteerFollowup pulls a waiting message into the running turn at the next
// model boundary. It does not cancel an in-flight tool. A nil turn means
// that injection landed. When nothing is running, the same click starts the
// text as the next turn: Stop leaves the queue, and this button is the user
// saying send it now. A delivery that loses its slot leaves the row waiting.
func (e *Engine) SteerFollowup(threadID, id string) (*store.Turn, error) {
	return e.SteerFollowupWithScope(threadID, id, false)
}

// SteerFollowupWithScope binds the click in addition to the row's own
// restrictions. An execution-capable row can still have a planning click.
func (e *Engine) SteerFollowupWithScope(threadID, id string, requirePlanning bool) (*store.Turn, error) {
	return e.SteerFollowupRevision(threadID, id, requirePlanning, nil)
}

// SteerFollowupRevision keeps the displayed identity across retries. A
// concurrent edit may change the request entirely without changing its ID.
func (e *Engine) SteerFollowupRevision(threadID, id string, requirePlanning bool, expected *int64) (*store.Turn, error) {
	done, err := e.beginAdmission()
	if err != nil {
		return nil, err
	}
	defer done()
	var targetTurnID string
	if rt := e.deliveryRuntime(threadID); rt != nil {
		rt.mu.Lock()
		if rt.running && rt.reg != nil {
			targetTurnID = rt.turnID
		}
		rt.mu.Unlock()
	}
	for attempt := 0; attempt < 8; attempt++ {
		if targetTurnID != "" {
			_, err = e.deliverSteer(threadID, targetTurnID, id, UserInput{RequirePlanning: requirePlanning, ExpectedFollowupSeq: expected}, false)
			if errors.Is(err, ErrDeliveryTurnChanged) {
				return nil, ErrBusy
			}
			if !errors.Is(err, store.ErrFollowupChanged) {
				return nil, err
			}
			continue
		}
		item, err := e.selectedFollowup(threadID, id, expected)
		if err != nil {
			return nil, err
		}
		turn, err := e.startQueuedTurn(queuedTurnInput{item: item}, requirePlanning)
		if !errors.Is(err, store.ErrFollowupChanged) {
			return turn, err
		}
	}
	return nil, store.ErrFollowupChanged
}

// The store checks this selected row's ID and sequence once more when
// consuming it. That second check covers edits after this read.
func (e *Engine) selectedFollowup(threadID, id string, expected *int64) (*store.Followup, error) {
	item, err := e.store.GetFollowup(threadID, id)
	if err == nil && expected != nil && item.Seq != *expected {
		return nil, store.ErrDraftFollowupChanged
	}
	return item, err
}

type queuedTurnInput struct {
	item        *store.Followup
	oldest      bool
	predecessor string
}

func (e *Engine) startQueuedTurn(q queuedTurnInput, requirePlanning bool) (*store.Turn, error) {
	in, err := e.followupInput(q.item)
	if err != nil {
		return nil, err
	}
	in.queuedTurn = &q
	in.RequirePlanning = requirePlanning
	return e.startTurnInput(q.item.ThreadID, in)
}

// flushFollowup starts the oldest waiting message as the next turn after a
// completed or failed turn, handing off to explicitly queued human work.
// Stop, cancellation and restart leave the queue where it is.
// If a late steer already owns the slot, the row stays at the front.
func (rt *runtime) flushFollowup(status, predecessor string) bool {
	if (status != store.TurnDone && status != store.TurnError) || rt.engine.restarting() {
		return false
	}
	done, err := rt.engine.beginAdmission()
	if err != nil {
		return false
	}
	defer done()
	var startErr error
	for attempt := 0; attempt < 8; attempt++ {
		item, err := rt.engine.store.FirstFollowup(rt.threadID)
		if err != nil {
			startErr = err
			break
		}
		if item == nil {
			return false
		}
		_, startErr = rt.engine.startQueuedTurn(queuedTurnInput{item: item, oldest: true, predecessor: predecessor}, false)
		if startErr == nil {
			return true
		}
		if errors.Is(startErr, store.ErrFollowupChanged) {
			continue
		}
		if errors.Is(startErr, ErrBusy) {
			break
		}
		if !strings.Contains(startErr.Error(), "database is locked") &&
			!strings.Contains(startErr.Error(), "SQLITE_BUSY") {
			break
		}
		time.Sleep(time.Duration(20*(attempt+1)) * time.Millisecond)
	}
	if !errors.Is(startErr, ErrBusy) && !errors.Is(startErr, store.ErrFollowupPlanning) {
		rt.engine.log.Warn("could not start the next follow-up",
			"thread", rt.threadID, "err", startErr)
	}
	return false
}
