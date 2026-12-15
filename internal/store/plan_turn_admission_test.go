package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"gorm.io/gorm"
)

func TestPlanTurnAdmissionUsesTheCurrentModeAndDraft(t *testing.T) {
	const draft = "# Current draft"
	implement := PlanImplementation{ExpectedMarkdown: draft, Markdown: "# Accepted draft"}
	for _, tc := range []struct {
		name        string
		mode        bool
		expected    bool
		implement   *PlanImplementation
		wantRefusal bool
	}{
		{name: "current planning mode retains the draft", mode: true, expected: true},
		{name: "entered planning after preparation", mode: true, wantRefusal: true},
		{name: "left planning after preparation", expected: true, wantRefusal: true},
		{name: "draft changed during implementation preparation", mode: true, expected: true,
			implement: &PlanImplementation{ExpectedMarkdown: "# Earlier draft", Markdown: "# Submitted draft"}, wantRefusal: true},
		{name: "implementation requires a planning conversation", implement: &implement, wantRefusal: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := open(t)
			thread := &Thread{Title: "Plan admission", PlanMode: tc.mode, PlanMarkdown: draft}
			if err := s.CreateThread(thread); err != nil {
				t.Fatal(err)
			}
			const text = "Review the current plan."
			turn := &Turn{ThreadID: thread.ID, UserText: text}
			input := Message{Role: "user", Content: text, Source: MessageSourceHuman}
			event, err := s.CreateAdmittedTurn(t.Context(), TurnAdmission{
				Turn:  turn,
				Input: input,
				Plan:  &PlanTurnAdmission{ExpectedMode: tc.expected, Implementation: tc.implement},
			})
			if event != nil || tc.wantRefusal && !errors.Is(err, ErrPlanChanged) || !tc.wantRefusal && err != nil {
				t.Fatalf("unexpected plan admission result: event=%+v err=%v", event, err)
			}
			after, err := s.GetThread(thread.ID)
			if err != nil || after.PlanMode != tc.mode || after.PlanMarkdown != draft {
				t.Fatalf("planning admission modified the stored plan: %+v, %v", after, err)
			}
			if tc.wantRefusal {
				assertPlanAdmissionTranscript(t, s, thread.ID, nil, Message{})
			} else {
				assertPlanAdmissionTranscript(t, s, thread.ID, turn, input)
			}
		})
	}
}

func TestPlanTurnAdmissionRefusesAMissingConversation(t *testing.T) {
	s := open(t)
	turn := &Turn{ThreadID: "missing"}
	event, err := s.CreateAdmittedTurn(t.Context(), TurnAdmission{Turn: turn, Plan: &PlanTurnAdmission{ExpectedMode: true}})
	if event != nil || !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("an unavailable plan state was accepted: event=%+v err=%v", event, err)
	}
	assertPlanAdmissionTranscript(t, s, turn.ThreadID, nil, Message{})
}

func TestPlanningFollowupKeepsWaitingWhenStorageRefusesItsClaim(t *testing.T) {
	s := open(t)
	thread := &Thread{Title: "Planning with a follow-up", PlanMode: true, PlanMarkdown: "# Current draft"}
	if err := s.CreateThread(thread); err != nil {
		t.Fatal(err)
	}
	item, err := s.EnqueueFollowup(thread.ID, "Review the unfinished plan.")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.db.Exec(`CREATE TRIGGER refuse_planning_claim BEFORE DELETE ON followups
		BEGIN SELECT RAISE(ABORT, 'fixture queue claim failed'); END`).Error; err != nil {
		t.Fatal(err)
	}
	admission := TurnAdmission{
		Turn:  &Turn{ThreadID: thread.ID, UserText: item.Text},
		Input: Message{Role: "user", Content: item.Text, Source: MessageSourceHuman},
		Plan:  &PlanTurnAdmission{ExpectedMode: true}, Followup: item, FirstFollowup: true,
	}
	if event, err := s.CreateAdmittedTurn(t.Context(), admission); event != nil || err == nil || !strings.Contains(err.Error(), "fixture queue claim failed") {
		t.Fatalf("the refused queue claim was acknowledged: event=%+v err=%v", event, err)
	}
	waiting, err := s.FirstFollowup(thread.ID)
	if err != nil || waiting == nil || waiting.ID != item.ID || waiting.Seq != item.Seq || waiting.Text != item.Text {
		t.Fatalf("the refused admission changed the waiting request: %+v, %v", waiting, err)
	}
	after, err := s.GetThread(thread.ID)
	if err != nil || !after.PlanMode || after.PlanMarkdown != thread.PlanMarkdown {
		t.Fatalf("the refused admission changed the plan: %+v, %v", after, err)
	}
	assertPlanAdmissionTranscript(t, s, thread.ID, nil, Message{})
}

func TestPlanImplementationCanRetryAfterAtomicStorageRefusal(t *testing.T) {
	for _, tc := range []struct {
		name  string
		at    string
		raise string
		cause string
	}{
		{"plan update refused before writing", "BEFORE UPDATE OF plan_mode ON threads", "RAISE(ABORT, 'fixture before plan update')", "fixture before plan update"},
		{"plan update refused after writing", "AFTER UPDATE OF plan_mode ON threads", "RAISE(FAIL, 'fixture after plan update')", "fixture after plan update"},
		{"plan update omitted", "BEFORE UPDATE OF plan_mode ON threads", "RAISE(IGNORE)", "admitted plan implementation wrote 0 rows"},
		{"turn insert refused", "BEFORE INSERT ON turns", "RAISE(ABORT, 'fixture turn insert')", "fixture turn insert"},
		{"turn insert omitted", "BEFORE INSERT ON turns", "RAISE(IGNORE)", "admitted turn wrote 0 rows"},
		{"input insert refused", "BEFORE INSERT ON messages", "RAISE(ABORT, 'fixture input insert')", "fixture input insert"},
		{"input insert omitted", "BEFORE INSERT ON messages", "RAISE(IGNORE)", "admitted turn input wrote 0 rows"},
		{"input insert refused after writing", "AFTER INSERT ON messages", "RAISE(FAIL, 'fixture after input insert')", "fixture after input insert"},
		{"implementation marker refused", "BEFORE INSERT ON events", "RAISE(ABORT, 'fixture marker insert')", "fixture marker insert"},
		{"implementation marker omitted", "BEFORE INSERT ON events", "RAISE(IGNORE)", "expected one event insert, got 0"},
		{"implementation marker refused after writing", "AFTER INSERT ON events", "RAISE(FAIL, 'fixture after marker insert')", "fixture after marker insert"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const original = "# Draft under review"
			const accepted = "# Draft accepted by the user"
			const request = "Implement the accepted draft."
			s := open(t)
			thread := &Thread{Title: "Plan implementation", PlanMode: true, PlanMarkdown: original}
			if err := s.CreateThread(thread); err != nil {
				t.Fatal(err)
			}
			if err := s.db.Exec(fmt.Sprintf("CREATE TRIGGER refuse_plan_admission %s BEGIN SELECT %s; END", tc.at, tc.raise)).Error; err != nil {
				t.Fatal(err)
			}
			admission := TurnAdmission{
				Turn:  &Turn{ThreadID: thread.ID, UserText: request},
				Input: Message{Role: "user", Content: request, Source: "plan"},
				Plan: &PlanTurnAdmission{ExpectedMode: true,
					Implementation: &PlanImplementation{ExpectedMarkdown: original, Markdown: accepted}},
				InitialEvent: &Event{Kind: KindPlanImplemented},
			}
			if event, err := s.CreateAdmittedTurn(t.Context(), admission); event != nil || err == nil || !strings.Contains(err.Error(), tc.cause) {
				t.Fatalf("storage refusal was not preserved: event=%+v err=%v", event, err)
			}
			after, err := s.GetThread(thread.ID)
			if err != nil || !after.PlanMode || after.PlanMarkdown != original {
				t.Fatalf("failure cost the user their plan: %+v, %v", after, err)
			}
			assertPlanAdmissionTranscript(t, s, thread.ID, nil, Message{})
			if events, err := s.ListEvents(thread.ID, 0, 0); err != nil || len(events) != 0 {
				t.Fatalf("failed implementation left a marker: %+v error=%v", events, err)
			}

			if err := s.db.Exec("DROP TRIGGER refuse_plan_admission").Error; err != nil {
				t.Fatal(err)
			}
			admission.Turn = &Turn{ThreadID: thread.ID, UserText: request}
			events, err := s.CreateAdmittedTurn(t.Context(), admission)
			if err != nil || len(events) != 1 || events[0].Kind != KindPlanImplemented ||
				events[0].ThreadID != thread.ID || events[0].TurnID != admission.Turn.ID {
				t.Fatalf("successful implementation lost its marker: %+v error=%v", events, err)
			}
			if stored, err := s.ListEvents(thread.ID, 0, 0); err != nil || len(stored) != 1 ||
				stored[0].Seq != events[0].Seq || stored[0].ID != events[0].ID {
				t.Fatalf("returned marker differs from replay: %+v error=%v", stored, err)
			}
			after, err = s.GetThread(thread.ID)
			if err != nil || after.PlanMode || after.PlanMarkdown != accepted {
				t.Fatalf("accepted implementation did not publish the accepted draft: %+v, %v", after, err)
			}
			saved, err := s.GetTurn(admission.Turn.ID)
			if err != nil || !saved.MatchesImplementation(accepted) || saved.MatchesImplementation(accepted+" ") ||
				saved.MatchesImplementation(original) || len(saved.ImplementationDigest) != 64 {
				t.Fatal("implementation not bound to the exact accepted body", err)
			}
			body, err := json.Marshal(saved)
			if err != nil || strings.Contains(string(body), saved.ImplementationDigest) || strings.Contains(string(body), accepted) {
				t.Fatal("private plan information entered a turn response")
			}
			assertPlanAdmissionTranscript(t, s, thread.ID, admission.Turn, admission.Input)
		})
	}
}

func assertPlanAdmissionTranscript(t *testing.T, s *Store, threadID string, turn *Turn, input Message) {
	t.Helper()
	turns, turnErr := s.ListTurns(threadID)
	messages, inputErr := s.ListMessages(threadID)
	if err := errors.Join(turnErr, inputErr); err != nil {
		t.Fatal(err)
	}
	if turn == nil {
		if len(turns) != 0 || len(messages) != 0 {
			t.Fatalf("refused plan admission left a partial transcript: turns=%+v input=%+v", turns, messages)
		}
		return
	}
	if len(turns) != 1 || turns[0].ID != turn.ID || turns[0].Status != TurnRunning || turns[0].UserText != input.Content ||
		len(messages) != 1 || messages[0].TurnID != turn.ID || messages[0].Role != input.Role || messages[0].Content != input.Content || messages[0].Source != input.Source {
		t.Fatalf("successful plan admission did not persist complete input ownership: turns=%+v input=%+v", turns, messages)
	}
}
