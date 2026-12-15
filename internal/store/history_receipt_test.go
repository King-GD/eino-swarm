package store

import (
	"errors"
	"strings"
	"testing"

	"gorm.io/gorm"
)

func TestHistoryAdmissionCannotLoseAReceiptWhenTheSequenceReadFails(t *testing.T) {
	f := newHistoryEvidenceFixture(t)
	blocked := errors.New("unavailable timeline")
	if err := f.s.db.Callback().Row().Before("gorm:row").Register("history:sequence", func(tx *gorm.DB) {
		if strings.Contains(tx.Statement.SQL.String(), "terminal_seq_high_water") {
			_ = tx.AddError(blocked)
		}
	}); err != nil {
		t.Fatal(err)
	}
	for _, entry := range []TurnAdmission{
		{InitialEvent: &Event{Kind: "history_report_requested"}},
		{InheritedFrom: f.turn.ID},
		{Goal: &GoalTurnAdmission{ResumeEvent: &Event{Kind: "goal_resumed"}}},
	} {
		entry.Turn = &Turn{ThreadID: f.turn.ThreadID}
		if got, err := f.s.CreateAdmittedTurn(t.Context(), entry); !errors.Is(err, blocked) || len(got) != 0 {
			t.Fatalf("lost event seed error: %v", err)
		}
		if _, err := f.s.GetTurn(entry.Turn.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("unadmitted turn remains: %v", err)
		}
	}
}

func TestHistoryAdmissionKeepsTheOriginalInputWhenKeywordRepairFailsDuringAnEdit(t *testing.T) {
	f := newHistoryEvidenceFixture(t)
	s, thread := f.s, f.turn.ThreadID
	old := seedTurn(t, s, thread, "user_message", "original")
	cut, err := firstUserEvent(s, old.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.IndexThread(thread); err != nil {
		t.Fatal(err)
	}
	if err := s.db.Exec("CREATE TRIGGER fail_index BEFORE UPDATE ON search_docs BEGIN SELECT RAISE(ABORT,'index unavailable'); END").Error; err != nil {
		t.Fatal(err)
	}
	edit := &RewindReplacement{
		Turn: &Turn{ThreadID: thread, UserText: "edit", PlanModeAtStart: new(bool)}, Message: Message{Role: "user", Content: "edit"},
		BeforeUser: &Event{Kind: "history_report_requested"}, UserEvent: Event{Kind: "user_message", Text: "edit"},
	}
	if _, _, err := s.ReplaceFromEventSeq(cut.Seq, edit); err == nil || !strings.Contains(err.Error(), "index unavailable") {
		t.Fatalf("missing indexing error: %v", err)
	}
	if ev, err := s.GetEvent(thread, cut.Seq); err != nil || ev.TurnID != old.ID || ev.Text != old.UserText {
		t.Fatalf("lost original input: %+v, %v", ev, err)
	}
	if rows, err := s.ListTurnEvents(edit.Turn.ID); err != nil || len(rows) != 0 {
		t.Fatalf("partial report retained: %+v, %v", rows, err)
	}
}

func TestHistoryReceiptOnlyAcknowledgesAnExactLiveOwner(t *testing.T) {
	f := newHistoryEvidenceFixture(t)
	e := Event{ThreadID: f.turn.ThreadID, TurnID: f.turn.ID, Kind: "history_read_started", ToolCallID: "call", Text: "a\x00b"}
	for _, kind := range []string{"history_report_requested", "history_read_started"} {
		event := e
		event.Kind = kind
		if err := f.s.AppendHistoryReceipt(t.Context(), &event); err != nil {
			t.Fatal(err)
		}
		stored, err := f.s.GetEvent(event.ThreadID, event.Seq)
		if err != nil || stored.Text != e.Text || stored.Kind != kind || stored.ToolCallID != e.ToolCallID {
			t.Fatalf("lost receipt: %+v %v", stored, err)
		}
	}
	for _, mutation := range []string{"wrong kind", "missing turn", "ignored insert"} {
		event := e
		switch mutation {
		case "wrong kind":
			event.Kind = "other"
		case "missing turn":
			event.TurnID = "unknown"
		case "ignored insert":
			if err := f.s.db.Exec("CREATE TRIGGER ignore_read BEFORE INSERT ON events BEGIN SELECT RAISE(IGNORE); END").Error; err != nil {
				t.Fatal(err)
			}
		}
		if err := f.s.AppendHistoryReceipt(t.Context(), &event); err == nil || event.Seq != 0 {
			t.Fatalf("acknowledged %s: %v", mutation, err)
		}
	}
}

func TestHistoryAdmissionRejectsAnAlteredReportOrParent(t *testing.T) {
	for _, choice := range []string{"report", "inherit", "link", "edit"} {
		t.Run(choice, func(t *testing.T) {
			f := newHistoryEvidenceFixture(t)
			s, thread := f.s, f.turn.ThreadID
			if err := s.db.Exec("CREATE TRIGGER corrupt_choice AFTER INSERT ON events WHEN NEW.kind IN ('history_registry_inherited','history_report_requested') BEGIN UPDATE events SET source_turn_id='lost' WHERE id=NEW.id; END").Error; err != nil {
				t.Fatal(err)
			}
			switch choice {
			case "link":
				target := historyRegistrySuccessor(t, f)
				if ev, created, err := s.RecordHistoryRegistryInheritanceEvent(t.Context(), thread, target.ID, f.turn.ID); err == nil || created || ev != nil {
					t.Fatalf("altered inheritance accepted: %v", err)
				}
			case "edit":
				original := seedTurn(t, s, thread, "user_message", "input")
				cut, err := firstUserEvent(s, original.ID)
				if err != nil {
					t.Fatal(err)
				}
				turn := &Turn{ThreadID: thread, UserText: "edit", PlanModeAtStart: new(bool)}
				if _, _, err := s.ReplaceFromEventSeq(cut.Seq, &RewindReplacement{Turn: turn, Message: Message{Role: "user", Content: turn.UserText}, BeforeUser: &Event{Kind: "history_report_requested"}, UserEvent: Event{Kind: "user_message", Text: turn.UserText}}); err == nil {
					t.Fatal("edit lost explicit mode")
				}
				if ev, err := s.GetEvent(thread, cut.Seq); err != nil || ev.TurnID != original.ID {
					t.Fatalf("original input lost: %+v %v", ev, err)
				}
			default:
				turn := &Turn{ThreadID: thread}
				a := TurnAdmission{Turn: turn, Input: Message{Role: "user", Content: "text"}}
				if choice == "report" {
					a.InitialEvent = &Event{Kind: "history_report_requested"}
				} else {
					a.InheritedFrom = f.turn.ID
				}
				if evs, err := s.CreateAdmittedTurn(t.Context(), a); err == nil || len(evs) > 0 {
					t.Fatalf("altered choice accepted: %v", err)
				}
				if _, err := s.GetTurn(turn.ID); err == nil {
					t.Fatal("turn survived the missing choice")
				}
			}
			var n int64
			if err := s.db.Model(&Event{}).Where("source_turn_id=?", "lost").Count(&n).Error; err != nil || n != 0 {
				t.Fatalf("invalid receipt retained: n=%d err=%v", n, err)
			}
		})
	}
}
