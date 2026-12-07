package store

import (
	"errors"
	"testing"

	"gorm.io/gorm"
)

func TestOpenTranscriptOnlyMarksItsUnfinishedScheduledTurn(t *testing.T) {
	s := open(t)
	thread := completionThread(t, s)
	other := completionThread(t, s)
	for _, test := range []struct {
		name      string
		threadID  string
		scheduled bool
		terminal  string
		agent     string
		visible   bool
	}{
		{name: "active scheduled", threadID: thread.ID, scheduled: true, visible: true},
		{name: "worker terminal", threadID: thread.ID, scheduled: true, terminal: "done", agent: "worker", visible: true},
		{name: "completed manager", threadID: thread.ID, scheduled: true, terminal: "done", agent: "manager"},
		{name: "failed manager", threadID: thread.ID, scheduled: true, terminal: "error"},
		{name: "ordinary turn", threadID: thread.ID},
		{name: "different thread", threadID: other.ID, scheduled: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			turn := &Turn{ThreadID: test.threadID, ScheduleContinue: test.scheduled}
			if err := s.CreateTurn(turn); err != nil {
				t.Fatal(err)
			}
			if test.terminal != "" {
				ev := &Event{ThreadID: test.threadID, TurnID: turn.ID, Kind: test.terminal, AgentID: test.agent}
				if err := s.AppendEvent(ev); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.MarkRunningScheduledTurnVisible(thread.ID); err != nil {
				t.Fatal(err)
			}
			got, err := s.GetTurn(turn.ID)
			if err != nil || got.ScheduleResultVisible != test.visible {
				t.Fatalf("wrong persisted observation: turn=%+v err=%v", got, err)
			}
		})
	}
}

func TestTranscriptObservationReturnsItsStorageFailure(t *testing.T) {
	s := open(t)
	thread := completionThread(t, s)
	writeFailure := errors.New("visibility write unavailable")
	if err := s.DB().Callback().Update().Before("gorm:update").Register(t.Name(), func(tx *gorm.DB) {
		tx.AddError(writeFailure)
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkRunningScheduledTurnVisible(thread.ID); !errors.Is(err, writeFailure) {
		t.Fatalf("transcript observation error = %v", err)
	}
}
