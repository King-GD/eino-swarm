package engine

import (
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

// Deliver after the manager has published an answer but before finalization
// takes its pending inbox. Another client leaves planning as soon as the
// completed event is visible, before the unread input becomes a new turn.
func TestUnreadPlanningSteerCannotBecomeAnExecutionRequest(t *testing.T) {
	const first = "Inspection complete."
	const late = "Compare the other record."
	e, wire := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, req scheduleCompletionRequest) {
		answer := first
		if step > 1 {
			answer = "Review complete."
		}
		writeContextFlowReply(w, req.Stream, map[string]any{"content": answer}, "stop")
	})
	th, err := e.CreateThread("Late clarification", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.SetPlanMode(th.ID, true); err != nil {
		t.Fatal(err)
	}
	rt := e.runtimeFor(th.ID)
	db := e.Store().DB()
	var final atomic.Bool
	if err := db.Callback().Create().After("gorm:create").Register("test:observe_terminal", func(tx *gorm.DB) {
		if ev, ok := tx.Statement.Dest.(*store.Event); ok && ev.ThreadID == th.ID && ev.Kind == swarm.NotifyDone.String() {
			final.Store(true)
		}
	}); err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	var paused atomic.Bool
	var once sync.Once
	resume := func() { once.Do(func() { close(release) }) }
	defer resume()
	if err := db.Callback().Query().Before("gorm:query").Register("test:before_finishing_last_turn", func(tx *gorm.DB) {
		if tx.Statement.Table == "turns" && final.Load() && paused.CompareAndSwap(false, true) {
			close(entered)
			select {
			case <-release:
			case <-time.After(10 * time.Second):
				t.Error("missed mode change")
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	unlock, err := rt.lockFinish(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var gate sync.Once
	defer gate.Do(unlock)
	turn, err := e.StartTurn(th.ID, "Inspect the available record.")
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		events, err := e.Store().ListEvents(th.ID, 0, 200)
		if err != nil {
			t.Fatal(err)
		}
		published := false
		for _, ev := range events {
			if ev.Kind == swarm.NotifyAgentMessage.String() && ev.Text == first {
				published = true
			}
		}
		if published {
			break
		}
		if time.Now().After(deadline) {
			var kinds []string
			for _, ev := range events {
				kinds = append(kinds, ev.Kind)
			}
			t.Fatalf("no manager answer: %v", kinds)
		}
		time.Sleep(5 * time.Millisecond)
	}
	requests := wire.snapshot()
	if len(requests) != 1 || !requestHasTool(requests[0], ToolProposePlan) || requestHasTool(requests[0], "write") {
		t.Fatal("not a planning request")
	}
	receipt, err := e.DeliverComposerInput(th.ID, DeliverySteer, turn.ID, "", UserInput{Text: late})
	if err != nil || receipt.SteerSeq == 0 {
		t.Fatalf("steer: %+v %v", receipt, err)
	}
	gate.Do(unlock)
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatalf("missed terminal event: final=%v requests=%d", final.Load(), len(wire.snapshot()))
	}
	if err := e.SetPlanMode(th.ID, false); err != nil {
		t.Fatal(err)
	}
	resume()
	deadline = time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if calls := wire.snapshot(); len(calls) > 1 {
			last := calls[1]
			t.Fatalf("unread input started after leaving planning: contains steer=%v write=%v", strings.Contains(last.Messages[len(last.Messages)-1].Content, late), requestHasTool(last, "write"))
		}
		rows, err := e.ListFollowups(th.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) > 0 {
			// The queue insert is visible just before the automatic claim.
			// Wait until that attempt gives up its admission before retrying.
			e.mu.Lock()
			pending := e.restart.admissions > 0
			e.mu.Unlock()
			if pending {
				time.Sleep(5 * time.Millisecond)
				continue
			}
			if len(rows) != 1 || rows[0].ExecutionAllowed || rows[0].Text != late {
				t.Fatalf("wrong waiting request: %+v", rows)
			}
			if err := e.SetPlanMode(th.ID, true); err != nil {
				t.Fatal(err)
			}
			resumed, err := e.SteerFollowup(th.ID, rows[0].ID)
			if err != nil || resumed == nil {
				t.Fatalf("resume: %+v %v", resumed, err)
			}
			if got := waitForTurn(t, e, resumed.ID); got.Status != store.TurnDone {
				t.Fatalf("planning retry: %+v", got)
			}
			calls := wire.snapshot()
			if len(calls) != 2 || !requestHasTool(calls[1], ToolProposePlan) || requestHasTool(calls[1], "write") {
				t.Fatal("retry lost planning")
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the unread request silently disappeared")
}
