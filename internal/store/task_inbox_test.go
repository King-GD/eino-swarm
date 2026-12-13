package store

import (
	"errors"
	"testing"
)

func TestTaskInboxLiveSendRequiresOriginalEndpointsAndSourceTurn(t *testing.T) {
	s := open(t)
	withThreads(t, s, "source", "recipient", "other")
	if err := s.CreateTurn(&Turn{ID: "sending", ThreadID: "source"}); err != nil {
		t.Fatal(err)
	}
	message := Event{Kind: KindTaskMessage, ThreadID: "recipient", AgentID: "manager",
		SourceThreadID: "source", SourceTurnID: "sending", Text: "data"}
	for _, change := range []func(*Event){
		func(ev *Event) { ev.Kind = "user_message" },
		func(ev *Event) { ev.SourceThreadID = ev.ThreadID },
		func(ev *Event) { ev.SourceThreadID = "other" },
		func(ev *Event) { ev.SourceTurnID = "gone" },
		func(ev *Event) { ev.ThreadID = "gone" },
		func(ev *Event) { ev.Text = " " },
	} {
		ev := message
		change(&ev)
		if err := s.AppendTaskMessage(&ev); err == nil || ev.Seq != 0 {
			t.Errorf("invalid event got a sequence: %+v", ev)
		}
	}
	for _, id := range []string{"source", "recipient"} {
		for _, archived := range []bool{true, false} {
			if err := s.UpdateThread(id, map[string]any{"archived": archived}); err != nil {
				t.Fatal(err)
			}
			ev := message
			err := s.AppendTaskMessage(&ev)
			if (err != nil) != archived || (ev.Seq == 0) != archived {
				t.Fatalf("%s archived=%t seq=%d err=%v", id, archived, ev.Seq, err)
			}
		}
	}
	// Removing the source must not retroactively invalidate stored messages.
	if err := s.DeleteThread("source"); err != nil {
		t.Fatal(err)
	}
	rows, err := s.ListEvents(message.ThreadID, 0, 0)
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows=%d err=%v", len(rows), err)
	}
	for _, row := range rows {
		if row.SourceThreadID != "source" || row.SourceTurnID != "sending" || row.Text != message.Text {
			t.Fatalf("lost source metadata: %+v", row)
		}
	}
	if err := s.db.Exec("DROP TABLE turns").Error; err != nil {
		t.Fatal(err)
	}
	if err := s.AppendTaskMessage(&message); err == nil || message.Seq != 0 {
		t.Fatalf("unavailable source lookup acknowledged: %v", err)
	}
}

func TestTaskInboxRepeatedPagesPreserveDefaultPositionAndActivity(t *testing.T) {
	s := open(t)
	th := &Thread{ID: "reader"}
	if err := s.CreateThread(th); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{KindTaskMessage, "tool_result", KindTaskMessage, KindTaskMessage} {
		if err := s.AppendEvent(&Event{ThreadID: th.ID, Kind: kind}); err != nil {
			t.Fatal(err)
		}
	}
	for _, test := range []struct {
		after *int64
		limit int
		count int
		next  int64
		more  bool
	}{
		{nil, 2, 2, 3, true},
		{new(int64), 1, 1, 1, true},
		{new(int64(90)), 1, 0, 90, false},
		{nil, 100, 1, 4, false},
		{nil, 1, 0, 4, false},
	} {
		page, err := s.ReadTaskInbox(th.ID, test.after, test.limit)
		if err != nil || len(page.Events) != test.count || page.Next != test.next || page.More != test.more {
			t.Fatalf("page=%+v err=%v", page, err)
		}
	}
	got, err := s.GetThread(th.ID)
	if err != nil || got.TaskMessageThroughSeq != 4 || !got.UpdatedAt.Equal(th.UpdatedAt) {
		t.Fatalf("reader changed activity or regressed: %+v %v", got, err)
	}
	if _, err := s.ReadTaskInbox("absent", nil, 2); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := s.ReadTaskInbox(th.ID, nil, 0); err == nil {
		t.Fatal("empty page accepted")
	}
}

func TestTaskInboxRefusesUnconfirmedReadWithoutLeakingAPage(t *testing.T) {
	for _, fault := range []string{
		"BEFORE UPDATE OF task_message_through_seq ON threads BEGIN SELECT RAISE(IGNORE); END",
		"BEFORE UPDATE OF task_message_through_seq ON threads BEGIN SELECT RAISE(ABORT,'no write'); END",
		"AFTER UPDATE OF task_message_through_seq ON threads BEGIN DELETE FROM threads WHERE id=NEW.id; END",
		"AFTER UPDATE OF task_message_through_seq ON threads BEGIN UPDATE threads SET task_message_through_seq=22 WHERE id=NEW.id; END",
	} {
		s := open(t)
		withThreads(t, s, "reader")
		if err := s.AppendEvent(&Event{ThreadID: "reader", Kind: KindTaskMessage}); err != nil {
			t.Fatal(err)
		}
		if err := s.db.Exec("CREATE TRIGGER cursor_fault " + fault).Error; err != nil {
			t.Fatal(err)
		}
		page, err := s.ReadTaskInbox("reader", nil, 10)
		if err == nil || len(page.Events) != 0 || page.Next != 0 || page.More {
			t.Fatalf("uncommitted result: %+v %v", page, err)
		}
		th, err := s.GetThread("reader")
		if err != nil || th.TaskMessageThroughSeq != 0 {
			t.Fatalf("failed advance changed state: %+v %v", th, err)
		}
	}
}
