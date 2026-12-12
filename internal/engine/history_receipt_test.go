package engine

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestHistoryReadRejectsChangedOrRemovedReceiptsBeforeReturningData(t *testing.T) {
	for _, stmt := range []string{
		"DELETE FROM events WHERE id=NEW.id",
		"UPDATE events SET text='different' WHERE id=NEW.id",
		"UPDATE events SET tool_call_id='different' WHERE id=NEW.id",
		"DELETE FROM turns WHERE id=NEW.turn_id",
	} {
		t.Run(stmt, func(t *testing.T) {
			e, turn, query, spy, ctx := guardedHistoryFixture(t)
			sub := e.Subscribe(turn.ThreadID)
			defer sub.Close()
			if err := e.store.DB().Exec("CREATE TRIGGER alter_read AFTER INSERT ON events WHEN NEW.kind='history_read_started' BEGIN " + stmt + "; END").Error; err != nil {
				t.Fatal(err)
			}
			out, err := query.InvokableRun(ctx, `{"sql":"SELECT 1"}`)
			if err == nil || out != "" || spy.calls.Load() != 0 {
				t.Fatalf("unverified receipt opened the reader: calls=%d err=%v", spy.calls.Load(), err)
			}
			select {
			case ev := <-sub.C:
				t.Fatalf("published failed check: %+v", ev)
			default:
			}
			if rows, err := e.store.ListTurnEvents(turn.ID); err != nil || len(rows) != 0 {
				t.Fatalf("rolled back marker still visible: %v %v", rows, err)
			}
		})
	}
}

// Holding the actual broadcast lock separates a committed read marker
// from the later reader invocation without substituting a fake writer.
func TestHistoryReadCanceledAfterCommitKeepsTheStartButDoesNotRead(t *testing.T) {
	e, turn, query, spy, parent := guardedHistoryFixture(t)
	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)
	sub := e.Subscribe(turn.ThreadID)
	defer sub.Close()
	done := make(chan error, 1)
	e.mu.Lock()
	go func() {
		_, err := query.InvokableRun(ctx, `{}`)
		done <- err
	}()
	deadline := time.Now().Add(3 * time.Second)
	var seen bool
	var err error
	for time.Now().Before(deadline) {
		seen, err = e.store.TurnHasHistoryQuery(turn.ThreadID, turn.ID)
		if err != nil || seen {
			break
		}
		time.Sleep(time.Millisecond)
	}
	cause := errors.New("cancel after durable start")
	cancel(cause)
	e.mu.Unlock()
	runErr := <-done
	if err != nil || !seen || !errors.Is(runErr, cause) || spy.calls.Load() != 0 {
		t.Fatalf("receipt=%v lookup=%v query=%v calls=%d", seen, err, runErr, spy.calls.Load())
	}
	select {
	case ev := <-sub.C:
		if ev.Kind != KindHistoryReadStarted || ev.TurnID != turn.ID {
			t.Fatalf("unexpected event: %+v", ev)
		}
	default:
		t.Fatal("committed start was not published")
	}
}

func TestHistoryRequestDoesNotAcknowledgeAnErasedChoice(t *testing.T) {
	e, turn, _, _, _ := guardedHistoryFixture(t)
	if err := e.store.DB().Exec("CREATE TRIGGER erase_request AFTER INSERT ON events WHEN NEW.kind='history_report_requested' BEGIN DELETE FROM events WHERE id=NEW.id; END").Error; err != nil {
		t.Fatal(err)
	}
	if err := e.recordHistoryReportRequest(turn); err == nil {
		t.Fatal("erased mode request accepted")
	}
}
