package store

import (
	"errors"
	"reflect"
	"testing"
)

// History, including later turns and queued work, belongs to the old stream
// until the replacement has been admitted in its prepared mode.
func TestRewindRejectsAReplacementPreparedInAnotherMode(t *testing.T) {
	for _, name := range []string{"enter", "leave", "unknown"} {
		t.Run(name, func(t *testing.T) {
			s := open(t)
			th := &Thread{Title: "Edit receipt", PlanMode: name == "enter"}
			if err := s.CreateThread(th); err != nil {
				t.Fatal(err)
			}
			first := seedTurn(t, s, th.ID, "user_message", "First")
			second := seedTurn(t, s, th.ID, "user_message", "Second")
			cut, err := firstUserEvent(s, first.ID)
			if err != nil {
				t.Fatal(err)
			}
			row, err := s.EnqueueFollowup(th.ID, "Pending")
			if err != nil {
				t.Fatal(err)
			}
			before, err := s.ListEvents(th.ID, 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			mode := !th.PlanMode
			turn := &Turn{ThreadID: th.ID, PlanModeAtStart: &mode, UserText: "Replacement"}
			if name == "unknown" {
				turn.PlanModeAtStart = nil
			}
			edit := &RewindReplacement{Turn: turn, Message: Message{Role: "user", Content: turn.UserText}, UserEvent: Event{Kind: "user_message", Text: turn.UserText}}
			marker, drop, err := s.ReplaceFromEventSeq(cut.Seq, edit)
			got, fetch := s.ListEvents(th.ID, 0, 0)
			waiting, listErr := s.ListFollowups(th.ID)
			if !errors.Is(err, ErrPlanChanged) || marker.Seq != 0 || len(drop) != 0 || fetch != nil || !reflect.DeepEqual(before, got) || listErr != nil || len(waiting) != 1 || waiting[0].ID != row.ID {
				t.Fatalf("err=%v marker=%d removed=%d retained=%v waiting=%d", err, marker.Seq, len(drop), reflect.DeepEqual(before, got), len(waiting))
			}
			if turns, err := s.ListTurns(th.ID); err != nil || len(turns) != 2 || turns[0].ID != first.ID || turns[1].ID != second.ID {
				t.Fatal("changed history", err)
			}
			if _, err := s.GetTurn(edit.Turn.ID); !errors.Is(err, ErrNotFound) {
				t.Fatal("replacement leaked", err)
			}
		})
	}
}
