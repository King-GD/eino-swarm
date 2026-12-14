package engine

import (
	"context"
	"crypto/sha256"
	"encoding/json"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

const (
	goalActivityLimit  = 64
	goalRepeatLimit    = 3
	goalReconsiderCue  = "The same actions returned unchanged results in consecutive continuations. Try a different approach or obtain new evidence. Verify any uncertain side effects before retrying. Another unchanged check will pause automatic pursuit."
	goalWorkerCue      = "A delegated result or manager input is due. Collect finished results with wait_agents. Do not restart pending work."
	goalRepeatedNotice = `{"reason":"unchanged_results","attempt":3}`
)

type goalActivity struct {
	counted, waitOnly, advanced bool
	digest                      [sha256.Size]byte
}

// Ignore transport metadata, never the command, work directory, output,
// error, worker generation or terminal status.
func goalObservation(name, body string) string {
	var fields map[string]json.RawMessage
	if json.Unmarshal([]byte(body), &fields) != nil || fields == nil {
		return body
	}
	if name == "exec" {
		delete(fields, "elapsed_ms")
	}
	delete(fields, "__zwai_graph_source_ref")
	delete(fields, "__zwai_graph_passages")
	canonical, _ := json.Marshal(fields)
	return string(canonical)
}

func (e *Engine) goalActivity(threadID, turnID string) (goalActivity, error) {
	if turnID == "" {
		return goalActivity{}, nil
	}
	rows, err := e.store.GoalActivityEvents(threadID, turnID, goalActivityLimit)
	if err != nil {
		return goalActivity{}, err
	}
	if len(rows) > goalActivityLimit {
		// Never infer a loop from a partial window of evidence.
		return goalActivity{counted: true, advanced: true}, nil
	}
	a := goalActivity{waitOnly: true}
	h := sha256.New()
	enc := json.NewEncoder(h)
	calls := map[string]string{}
	for _, row := range rows {
		if row.Kind == KindGoalProgress {
			var p store.GoalProgress
			if err := json.Unmarshal([]byte(row.Text), &p); err != nil {
				return goalActivity{}, err
			}
			a.counted = true
			a.advanced = a.advanced || p.Advanced
			continue
		}
		if !isManagerAgent(row.AgentID) || row.Kind == "finished" || row.Kind == "spawned" {
			a.counted, a.advanced = true, true
			continue
		}
		switch row.Kind {
		case "tool_call":
			if !goalToolActivity(row.Text) {
				continue
			}
			name, args := splitToolCallText(row.Text)
			calls[row.ToolCallID] = name
			a.counted = true
			a.waitOnly = a.waitOnly && name == "wait_agents"
			_ = enc.Encode(recoveryKey(name, args))
		case "tool_result":
			if name := calls[row.ToolCallID]; name != "" {
				_ = enc.Encode([]string{name, goalObservation(name, row.Text), row.Err})
				delete(calls, row.ToolCallID)
			}
		}
	}
	copy(a.digest[:], h.Sum(nil))
	return a, nil
}

func (rt *runtime) goalPendingAgents() []swarm.PendingAgent {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.parked == nil {
		return nil
	}
	return rt.parked.PendingAgents()
}

// Never infer liveness from a previous wait's text. Only the retained registry
// can opt a continuation into waiting. A finished uncollected result is due now.
func (rt *runtime) nextGoalAction(last *store.Turn) (cue, hold string, err error) {
	current, err := rt.engine.goalActivity(rt.threadID, last.ID)
	if err != nil {
		return "", "", err
	}
	if current.waitOnly && !current.advanced {
		if pending := rt.goalPendingAgents(); len(pending) > 0 {
			return goalWorkerCue, "", nil
		}
	}
	if !current.counted {
		return "", goalIdleNotice, nil
	}
	if current.advanced {
		return "", "", nil
	}
	attempts, err := rt.engine.store.RecentGoalAttempts(rt.threadID, goalRepeatLimit)
	if err != nil || len(attempts) < 2 || attempts[0].ID != last.ID {
		return "", "", err
	}
	repeated := 1
	for _, prior := range attempts[1:] {
		if !prior.GoalContinue || prior.Status != store.TurnDone || prior.ScheduleContinue {
			break
		}
		a, err := rt.engine.goalActivity(rt.threadID, prior.ID)
		if err != nil {
			return "", "", err
		}
		if !a.counted || a.advanced || a.digest != current.digest {
			break
		}
		repeated++
	}
	if repeated >= goalRepeatLimit {
		if len(rt.goalPendingAgents()) > 0 {
			return goalWorkerCue, "", nil
		}
		return "", goalRepeatedNotice, nil
	}
	if repeated > 1 {
		return goalReconsiderCue, "", nil
	}
	return "", "", nil
}

// A wait spends no additional model request. Stop cancels the turn, while a
// queued steer wakes the next manager boundary without consuming the message.
func awaitGoalWorker(ctx context.Context, turn *store.Turn, reg *swarm.Registry) error {
	if !turn.GoalContinue || turn.UserText != GoalContinueText()+" "+goalWorkerCue {
		return nil
	}
	epoch, done := reg.WithEpoch(ctx)
	defer done()
	if reg.TakePreempt() {
		return ctx.Err()
	}
	if err := reg.WaitPendingChange(epoch); err != nil && ctx.Err() == nil {
		reg.TakePreempt()
	}
	return ctx.Err()
}
