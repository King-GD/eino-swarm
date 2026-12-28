package store

import (
	"context"
	"errors"
	"testing"
)

func TestOCRHistoryScopedByThreadTurnAndStage(t *testing.T) {
	s := openTestStore(t)
	th := &Thread{}
	if err := s.CreateThread(th); err != nil {
		t.Fatal(err)
	}
	turn := &Turn{ThreadID: th.ID, OCRCommand: true}
	if err := s.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendMessages(th.ID, turn.ID, []Message{
		{Role: "assistant", Source: MessageSourceOCRText, Content: "transcript"},
		{Role: "assistant", Source: MessageSourceOCRResult, Content: "answer"},
		{Role: "assistant", Content: "other"},
	}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		thread, id string
		saved      bool
		answer     string
	}{
		{th.ID, turn.ID, true, "answer"}, {th.ID, "other", false, ""}, {"other", turn.ID, false, ""},
	} {
		saved, answer, err := s.OCRHistory(tc.thread, tc.id)
		if err != nil || saved != tc.saved || answer != tc.answer {
			t.Fatalf("saved=%v answer=%q err=%v", saved, answer, err)
		}
	}
}

func TestOCRThreadAdmissionRollback(t *testing.T) {
	s := openTestStore(t)
	th := &Thread{ID: NewID("th_")}
	a := TurnAdmission{Turn: &Turn{ThreadID: th.ID, OCRCommand: true}, NewOCRThread: th, Input: Message{Role: "user", Content: "/ocr"}, InitialEvent: &Event{Kind: "user", Text: "/ocr"}}
	admit := func() error { _, err := s.CreateAdmittedTurn(context.Background(), a); return err }
	a.Turn.ProjectID = "different"
	if !errors.Is(admit(), ErrNotFound) {
		t.Fatal("accepted mismatched thread")
	}
	a.Turn.ProjectID = ""
	for _, table := range []string{"threads", "events"} {
		if err := s.db.Exec("CREATE TRIGGER reject_ocr BEFORE INSERT ON " + table + " BEGIN SELECT RAISE(ABORT, 'fixture'); END").Error; err != nil {
			t.Fatal(err)
		}
		if admit() == nil {
			t.Fatalf("accepted failed write to %s", table)
		}
		if _, err := s.GetThread(th.ID); !errors.Is(err, ErrNotFound) {
			t.Fatal(err)
		}
		if err := s.db.Exec("DROP TRIGGER reject_ocr").Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := admit(); err != nil {
		t.Fatal(err)
	}
	if rows, err := s.ListEventsByTurn(th.ID, a.Turn.ID); err != nil || len(rows) != 1 || rows[0].Seq != 1 {
		t.Fatalf("events=%v err=%v", rows, err)
	}
}
