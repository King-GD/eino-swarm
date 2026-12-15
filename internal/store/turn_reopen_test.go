package store

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestReopenFailedTurnKeepsElapsedTimeAndRejectsASecondOpen(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "turns.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	withThreads(t, s, "thread")
	turn := &Turn{ThreadID: "thread", UserText: "Inspect the assigned work.", Status: TurnRunning}
	if err := s.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishTurn(turn.ID, TurnError, "partial", "the service refused"); err != nil {
		t.Fatal(err)
	}
	started := time.Now().UTC().Add(-2500 * time.Millisecond)
	reopened, marker, err := s.ReopenFailedTurn(turn.ThreadID, turn.ID, started, "resume")
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.GetTurn(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != TurnRunning || got.Error != "" || got.Final != "" || got.EndedAt != nil {
		t.Fatalf("reopened turn: %+v", got)
	}
	if got.StartedAt.Sub(started).Abs() > time.Second {
		t.Fatalf("started at %s, want %s", got.StartedAt, started)
	}
	if reopened.ID != turn.ID || reopened.Status != TurnRunning || reopened.EndedAt != nil || !reopened.StartedAt.Equal(got.StartedAt) {
		t.Fatalf("returned different turn: %+v", reopened)
	}
	if _, _, err := s.ReopenFailedTurn(turn.ThreadID, turn.ID, time.Now().UTC(), "again"); !errors.Is(err, ErrTurnNotFailed) {
		t.Fatalf("second reopen: %v", err)
	}
	again, err := s.GetTurn(turn.ID)
	if err != nil || again.Status != TurnRunning || again.Error != "" {
		t.Fatalf("second reopen changed the running turn: %+v, %v", again, err)
	}

	done := &Turn{ThreadID: "thread", UserText: "A finished request.", Status: TurnRunning}
	if err := s.CreateTurn(done); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishTurn(done.ID, TurnDone, "answered", ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.ReopenFailedTurn(done.ThreadID, done.ID, time.Now().UTC(), "again"); !errors.Is(err, ErrTurnNotFailed) {
		t.Fatalf("done turn: %v", err)
	}
	finished, err := s.GetTurn(done.ID)
	if err != nil || finished.Status != TurnDone || finished.Final != "answered" {
		t.Fatalf("done turn changed: %+v, %v", finished, err)
	}
	if _, _, err := s.ReopenFailedTurn(turn.ThreadID, "missing", time.Now().UTC(), "again"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing turn: %v", err)
	}
	events, err := s.ListEvents(turn.ThreadID, 0, 0)
	if err != nil || len(events) != 1 || marker.Seq <= 0 || events[0].Seq != marker.Seq || marker.Completion ||
		events[0].TurnID != turn.ID || events[0].Kind != KindFailureContinued || events[0].Text != "resume" {
		t.Fatalf("expected just one retry receipt: %+v %v", events, err)
	}
}

// Even a trigger that silently skips or changes the notice must leave the
// original failure and timestamps intact, ready for another human retry.
func TestReopenFailedTurnRollsBackWithoutItsMarker(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "turns.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	withThreads(t, s, "thread", "other")
	turn := &Turn{ThreadID: "thread", UserText: "Review the evidence."}
	if err := s.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishTurn(turn.ID, TurnError, "partial", "failed"); err != nil {
		t.Fatal(err)
	}
	before, err := s.GetTurn(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.ReopenFailedTurn("other", turn.ID, time.Now(), "retry"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("wrong retry owner: %v", err)
	}
	for _, trigger := range []string{
		"BEFORE UPDATE ON turns BEGIN SELECT RAISE(ABORT, 'cannot reopen'); END",
		"BEFORE INSERT ON events BEGIN SELECT RAISE(IGNORE); END",
		"BEFORE INSERT ON events BEGIN SELECT RAISE(ABORT, 'cannot save marker'); END",
		"AFTER INSERT ON events BEGIN UPDATE events SET kind='other' WHERE id=NEW.id; END",
	} {
		if err := s.DB().Exec("CREATE TRIGGER refuse_retry " + trigger).Error; err != nil {
			t.Fatal(err)
		}
		got, marker, err := s.ReopenFailedTurn(turn.ThreadID, turn.ID, time.Now(), "retry")
		if err == nil || got != nil || marker.Seq != 0 {
			t.Fatalf("admitted rejected retry: %+v %+v %v", got, marker, err)
		}
		if err := s.DB().Exec("DROP TRIGGER refuse_retry").Error; err != nil {
			t.Fatal(err)
		}
		after, err := s.GetTurn(turn.ID)
		if err != nil || after.Status != TurnError || after.Final != before.Final || after.Error != before.Error ||
			after.EndedAt == nil || !after.EndedAt.Equal(*before.EndedAt) || !after.StartedAt.Equal(before.StartedAt) {
			t.Fatalf("retry altered original failure: %+v %v", after, err)
		}
		if rows, err := s.ListTurnEvents(turn.ID); err != nil || len(rows) != 0 {
			t.Fatalf("refused retry left events: %+v %v", rows, err)
		}
	}
}
