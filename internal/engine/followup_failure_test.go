package engine

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

type followupWarningLog struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *followupWarningLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *followupWarningLog) snapshot() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func followupFailureTrigger(t *testing.T, e *Engine, name, sql string) {
	t.Helper()
	if err := e.Store().DB().Exec(sql).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := e.Store().DB().Exec("DROP TRIGGER IF EXISTS " + name).Error; err != nil {
			t.Error(err)
		}
	})
}

func assertFollowupRows(t *testing.T, e *Engine, threadID string, want ...*store.Followup) {
	t.Helper()
	rows, err := e.ListFollowups(threadID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != len(want) {
		t.Fatalf("queue has %d rows, want %d: %+v", len(rows), len(want), rows)
	}
	for i, f := range want {
		if rows[i].ID != f.ID || rows[i].Text != f.Text {
			t.Fatalf("queue row %d lost identity, text or order: %+v, want %+v", i, rows[i], f)
		}
	}
}

// A failure to persist the model input must leave the queued request in its
// original place. A partially created running turn can otherwise be recovered
// alongside that same queue row after a process replacement.
func TestFollowupInputWriteFailureLeavesNoRecoverableTurn(t *testing.T) {
	e := newTestEngine(t)
	thread, err := e.CreateThread("Queue admission fault", "", "")
	if err != nil {
		t.Fatal(err)
	}
	first, err := e.Store().EnqueueFollowup(thread.ID, "First queued request.")
	if err != nil {
		t.Fatal(err)
	}
	selected, err := e.Store().EnqueueFollowup(thread.ID, "Selected queued request.")
	if err != nil {
		t.Fatal(err)
	}
	followupFailureTrigger(t, e, "refuse_followup_input", `CREATE TRIGGER refuse_followup_input BEFORE INSERT ON messages
		WHEN NEW.content = 'Selected queued request.'
		BEGIN SELECT RAISE(ABORT, 'queued input unavailable'); END`)
	turn, err := e.SteerFollowup(thread.ID, selected.ID)
	if turn != nil || err == nil || !strings.Contains(err.Error(), "queued input unavailable") {
		t.Fatalf("failed input write appeared to start the turn: %+v, %v", turn, err)
	}
	turns, err := e.Store().ListTurns(thread.ID)
	if err != nil || len(turns) != 0 {
		t.Fatalf("partial start left a recoverable turn: %+v, %v", turns, err)
	}
	assertFollowupRows(t, e, thread.ID, first, selected)
}

func TestAutomaticFollowupInputWriteFailureLeavesItsPlace(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	e, wire := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, request scheduleCompletionRequest) {
		if step == 1 {
			close(entered)
			<-release
		}
		writeContextFlowReply(w, request.Stream, map[string]any{"content": "Request finished."}, "stop")
	})
	defer unblock()
	logs := &followupWarningLog{}
	e.log = slog.New(slog.NewJSONHandler(logs, nil))
	thread, err := e.CreateThread("Automatic queue admission fault", "", "")
	if err != nil {
		t.Fatal(err)
	}
	first, err := e.StartTurn(thread.ID, "Original request.")
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("first model request did not start")
	}
	queued := queueWhileRunning(t, e, thread.ID, "Oldest queued request.")
	next := queueWhileRunning(t, e, thread.ID, "Next queued request.")
	followupFailureTrigger(t, e, "refuse_automatic_followup_input", `CREATE TRIGGER refuse_automatic_followup_input BEFORE INSERT ON messages
		WHEN NEW.content = 'Oldest queued request.'
		BEGIN SELECT RAISE(IGNORE); END`)
	unblock()
	waitForTurn(t, e, first.ID)
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(logs.snapshot(), "admitted turn input wrote 0 rows") && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !strings.Contains(logs.snapshot(), "admitted turn input wrote 0 rows") {
		t.Fatalf("automatic queue delivery did not report the incomplete write: %s", logs.snapshot())
	}
	turns, err := e.Store().ListTurns(thread.ID)
	if err != nil || len(turns) != 1 || len(wire.snapshot()) != 1 {
		t.Fatalf("an unwritten queued input appeared to start: %+v, %v", turns, err)
	}
	assertFollowupRows(t, e, thread.ID, queued, next)
}

// A delayed automatic drain belongs to its completed turn. A newer turn that
// the human stopped leaves the queue for an explicit later send.
func TestLateAutomaticFollowupCannotUndoStop(t *testing.T) {
	entered := make(chan struct{})
	e, wire := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, r *http.Request, step int, request scheduleCompletionRequest) {
		if step == 2 {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, ": still running\n\n")
			w.(http.Flusher).Flush()
			close(entered)
			<-r.Context().Done()
			return
		}
		writeContextFlowReply(w, request.Stream, map[string]any{"content": "Request finished."}, "stop")
	})
	thread, err := e.CreateThread("Stop and delayed queue", "", "")
	if err != nil {
		t.Fatal(err)
	}
	first, err := e.StartTurn(thread.ID, "Complete this request.")
	if err != nil {
		t.Fatal(err)
	}
	waitForTurn(t, e, first.ID)
	second, err := e.StartTurn(thread.ID, "Start separate work.")
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("second model request did not start")
	}
	queued := queueWhileRunning(t, e, thread.ID, "Keep for a later send.")
	if err := e.Interrupt(thread.ID); err != nil {
		t.Fatal(err)
	}
	if cancelled := waitForTurn(t, e, second.ID); cancelled.Status != store.TurnCancelled {
		t.Fatalf("newer turn was not stopped: %+v", cancelled)
	}
	if e.runtimeFor(thread.ID).flushFollowup(store.TurnDone, first.ID) {
		t.Fatal("the earlier turn consumed the queue after the newer turn stopped")
	}
	assertFollowupRows(t, e, thread.ID, queued)
	if got := len(wire.snapshot()); got != 2 {
		t.Fatalf("Stop allowed another model request: %d", got)
	}
	manual, err := e.SteerFollowup(thread.ID, queued.ID)
	if err != nil || manual == nil || manual.UserText != queued.Text {
		t.Fatalf("the later explicit send could not use the preserved row: %+v, %v", manual, err)
	}
	waitForTurn(t, e, manual.ID)
}

// Removing the row is the first irreversible step. A failed delete must
// neither start the text nor report success to the caller.
func TestSteerFollowupDoesNotConsumeOrStartAfterDeleteFails(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	first, err := e.Store().EnqueueFollowup(th.ID, "keep the first request")
	if err != nil {
		t.Fatal(err)
	}
	second, err := e.Store().EnqueueFollowup(th.ID, "keep the next request")
	if err != nil {
		t.Fatal(err)
	}
	followupFailureTrigger(t, e, "refuse_followup_delete", `CREATE TRIGGER refuse_followup_delete BEFORE DELETE ON followups BEGIN SELECT RAISE(ABORT, 'followup delete unavailable'); END`)
	turn, err := e.SteerFollowup(th.ID, first.ID)
	if turn != nil || err == nil || !strings.Contains(err.Error(), "followup delete unavailable") {
		t.Fatalf("failed deletion became a successful send: turn=%+v err=%v", turn, err)
	}
	assertFollowupRows(t, e, th.ID, first, second)
	turns, err := e.Store().ListTurns(th.ID)
	if err != nil || len(turns) != 0 || e.Status(th.ID).Running {
		t.Fatalf("failed deletion started work: turns=%+v err=%v", turns, err)
	}
}

// A real running swarm cannot accept steering when its event write fails.
// The clicked row keeps its existing position and the original turn stays live.
func TestSteerFollowupRestoresTheRequestAfterLiveSteerStorageFails(t *testing.T) {
	t.Setenv("ZWAI_MOCK_WORKER_DELAY_MS", "1200")
	e := newTestEngine(t)
	th, err := e.CreateThread("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := e.StartTurn(th.ID, "keep the current task running")
	if err != nil {
		t.Fatal(err)
	}
	first := queueWhileRunning(t, e, th.ID, "the selected request")
	second := queueWhileRunning(t, e, th.ID, "the next request")
	followupFailureTrigger(t, e, "refuse_followup_steer", `CREATE TRIGGER refuse_followup_steer BEFORE INSERT ON events WHEN NEW.kind = 'steer' BEGIN SELECT RAISE(ABORT, 'steer event unavailable'); END`)
	started, err := e.SteerFollowup(th.ID, first.ID)
	if started != nil || err == nil || !strings.Contains(err.Error(), "steer event unavailable") {
		t.Fatalf("failed live steering started another turn: turn=%+v err=%v", started, err)
	}
	assertFollowupRows(t, e, th.ID, first, second)
	st := e.Status(th.ID)
	if !st.Running || st.TurnID != turn.ID {
		t.Fatalf("failed steering changed the live turn: %+v", st)
	}
	events, err := e.Replay(th.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range events {
		if ev.Kind == KindSteer && ev.Text == first.Text {
			t.Fatalf("rejected steering was reported as persisted: %+v", ev)
		}
	}
	if err := e.Interrupt(th.ID); err != nil {
		t.Fatal(err)
	}
	if got := waitForTurn(t, e, turn.ID); got.Status != store.TurnCancelled {
		t.Fatalf("stop did not cancel the original turn: %+v", got)
	}
	assertFollowupRows(t, e, th.ID, first, second)
}

func TestSteerFollowupRestoresTheRequestWhenIdleStartCannotResolveItsProvider(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	first, err := e.Store().EnqueueFollowup(th.ID, "retry this request")
	if err != nil {
		t.Fatal(err)
	}
	second, err := e.Store().EnqueueFollowup(th.ID, "the next request")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Store().UpdateThread(th.ID, map[string]any{"provider_id": "provider-that-was-removed"}); err != nil {
		t.Fatal(err)
	}
	turn, err := e.SteerFollowup(th.ID, first.ID)
	if turn != nil || err == nil || !strings.Contains(err.Error(), "provider-that-was-removed") {
		t.Fatalf("unusable provider was accepted: turn=%+v err=%v", turn, err)
	}
	assertFollowupRows(t, e, th.ID, first, second)
	if e.Status(th.ID).Running {
		t.Fatal("a failed provider resolution occupied a live slot")
	}
}

// No separate restore write is needed when a failed steer rolls back its
// queue claim. The user's input survives even when INSERT is also unavailable.
func TestSteerFollowupKeepsItsRowWhenSteerAndRestoreWritesAreUnavailable(t *testing.T) {
	t.Setenv("ZWAI_MOCK_WORKER_DELAY_MS", "1200")
	e := newTestEngine(t)
	logs := &followupWarningLog{}
	e.log = slog.New(slog.NewJSONHandler(logs, nil))
	th, err := e.CreateThread("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := e.StartTurn(th.ID, "keep the current task running")
	if err != nil {
		t.Fatal(err)
	}
	first := queueWhileRunning(t, e, th.ID, "private queued request content")
	second := queueWhileRunning(t, e, th.ID, "leave this next request")
	followupFailureTrigger(t, e, "refuse_live_steer", `CREATE TRIGGER refuse_live_steer BEFORE INSERT ON events WHEN NEW.kind = 'steer' BEGIN SELECT RAISE(ABORT, 'original steer failure'); END`)
	followupFailureTrigger(t, e, "refuse_followup_restore", `CREATE TRIGGER refuse_followup_restore BEFORE INSERT ON followups BEGIN SELECT RAISE(ABORT, 'followup restoration failure'); END`)
	started, err := e.SteerFollowup(th.ID, first.ID)
	if started != nil || err == nil || !strings.Contains(err.Error(), "original steer failure") || strings.Contains(err.Error(), "restoration failure") {
		t.Fatalf("restore masked the original error: turn=%+v err=%v", started, err)
	}
	assertFollowupRows(t, e, th.ID, first, second)
	got := logs.snapshot()
	if strings.Contains(got, "followup restoration failure") {
		t.Fatalf("the failure attempted to reinsert the original row: %s", got)
	}
	if strings.Contains(got, first.Text) {
		t.Fatal("recovery warning leaked the queued message content")
	}
	if err := e.Interrupt(th.ID); err != nil {
		t.Fatal(err)
	}
	if got := waitForTurn(t, e, turn.ID); got.Status != store.TurnCancelled {
		t.Fatalf("failed steering did not retain the original turn: %+v", got)
	}
}

func TestLiveQueueInsertRequiresBothDurableRows(t *testing.T) {
	for _, missing := range []struct{ table, when string }{
		{"events", "NEW.kind = 'steer'"},
		{"messages", "NEW.content = '[steer] Use the queued request.'"},
	} {
		t.Run(missing.table, func(t *testing.T) {
			t.Setenv("ZWAI_MOCK_WORKER_DELAY_MS", "1200")
			e := newTestEngine(t)
			thread, err := e.CreateThread("Incomplete live delivery", "", "")
			if err != nil {
				t.Fatal(err)
			}
			turn, err := e.StartTurn(thread.ID, "Keep this request running.")
			if err != nil {
				t.Fatal(err)
			}
			queued := queueWhileRunning(t, e, thread.ID, "Use the queued request.")
			followupFailureTrigger(t, e, "skip_live_insert", fmt.Sprintf(
				`CREATE TRIGGER skip_live_insert BEFORE INSERT ON %s WHEN %s BEGIN SELECT RAISE(IGNORE); END`, missing.table, missing.when))
			receipt, err := e.DeliverComposerInput(thread.ID, DeliverySteer, turn.ID, queued.ID, UserInput{})
			if err == nil || receipt.SteerSeq != 0 {
				t.Fatalf("partial storage produced a successful steering receipt: %+v, %v", receipt, err)
			}
			assertFollowupRows(t, e, thread.ID, queued)
			if hasKind(t, e, thread.ID, KindSteer) {
				t.Fatal("the rejected request left a visible steering event")
			}
			messages, err := e.Store().ListMessages(thread.ID)
			if err != nil {
				t.Fatal(err)
			}
			for _, message := range messages {
				if strings.Contains(message.Content, queued.Text) {
					t.Fatal("the rejected request left a model input")
				}
			}
			if err := e.Interrupt(thread.ID); err != nil {
				t.Fatal(err)
			}
			waitForTurn(t, e, turn.ID)
		})
	}
}
