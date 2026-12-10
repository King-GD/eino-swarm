package store

import (
	"errors"
	"strings"
	"testing"
)

func TestGoalAdmissionLeavesThePauseWhenItsResumeReceiptFails(t *testing.T) {
	s := open(t)
	thread := &Thread{Title: "Awaiting a decision", Goal: "Verify the outcome", GoalAutoTurns: 2,
		GoalBlocked: true, GoalBlockReason: "Waiting"}
	if err := s.CreateThread(thread); err != nil {
		t.Fatal(err)
	}
	previous := &Turn{ThreadID: thread.ID, Status: TurnDone}
	if err := s.CreateTurn(previous); err != nil {
		t.Fatal(err)
	}
	if err := s.DB().Exec(`CREATE TRIGGER reject_goal_resume BEFORE INSERT ON events
		WHEN NEW.kind = 'goal_resumed' BEGIN SELECT RAISE(ABORT, 'resume receipt rejected'); END`).Error; err != nil {
		t.Fatal(err)
	}
	admission := TurnAdmission{Turn: &Turn{ThreadID: thread.ID, GoalContinue: true},
		Input: Message{Role: "user", Content: "Continue checking"},
		Goal:  &GoalTurnAdmission{Expected: *thread, ResumeEvent: &Event{Kind: "goal_resumed", Role: "human"}}}
	if events, err := s.CreateAdmittedTurn(t.Context(), admission); len(events) > 0 || err == nil || !strings.Contains(err.Error(), "resume receipt rejected") {
		t.Fatalf("a receipt failure became a successful start: %+v, %v", events, err)
	}
	after, err := s.GetThread(thread.ID)
	if err != nil || !after.GoalBlocked || after.GoalAutoTurns != 2 || after.GoalBlockReason != "Waiting" {
		t.Fatalf("receipt failure changed the paused objective: %+v, %v", after, err)
	}
	if err := s.DB().Exec("DROP TRIGGER reject_goal_resume").Error; err != nil {
		t.Fatal(err)
	}
	admission.Turn = &Turn{ThreadID: thread.ID, GoalContinue: true}
	events, err := s.CreateAdmittedTurn(t.Context(), admission)
	if err != nil || len(events) != 1 || events[0].TurnID != previous.ID || events[0].Kind != "goal_resumed" || events[0].Role != "human" {
		t.Fatalf("the successful receipt lost its original transcript identity: %+v, %v", events, err)
	}
	after, err = s.GetThread(thread.ID)
	if err != nil || after.GoalBlocked || after.GoalAutoTurns != 0 || after.GoalBlockReason != "" {
		t.Fatalf("accepted continuation did not reopen the objective: %+v, %v", after, err)
	}
	rows, err := s.ListTurns(thread.ID)
	if err != nil || len(rows) != 2 || rows[1].ID != admission.Turn.ID {
		t.Fatalf("goal receipt and successor did not commit together: %+v, %v", rows, err)
	}
}

func TestAutomaticGoalAdmissionCannotSpendANewerGoalBudget(t *testing.T) {
	for _, newer := range []string{"objective", "predecessor", "accepted budget", "pause"} {
		t.Run(newer, func(t *testing.T) {
			s := open(t)
			thread := &Thread{Goal: "Verify the outcome"}
			if err := s.CreateThread(thread); err != nil {
				t.Fatal(err)
			}
			previous := &Turn{ThreadID: thread.ID, Status: TurnDone}
			if err := s.CreateTurn(previous); err != nil {
				t.Fatal(err)
			}
			admission := TurnAdmission{Turn: &Turn{ThreadID: thread.ID, GoalContinue: true},
				Input: Message{Role: "user", Content: "Continue checking"},
				Goal:  &GoalTurnAdmission{Expected: *thread, Predecessor: previous.ID}}
			wantCount, wantTurns := 0, 1
			wantGoal := thread.Goal
			var fields map[string]any
			switch newer {
			case "objective":
				wantGoal = "Confirm the next stage"
				fields = map[string]any{"goal": wantGoal}
			case "predecessor":
				if err := s.CreateTurn(&Turn{ThreadID: thread.ID, Status: TurnDone}); err != nil {
					t.Fatal(err)
				}
				wantTurns++
			case "accepted budget":
				wantCount = 1
				fields = map[string]any{"goal_auto_turns": wantCount}
			case "pause":
				fields = map[string]any{"goal_capped": true}
			}
			if err := s.UpdateThread(thread.ID, fields); err != nil {
				t.Fatal(err)
			}
			if _, err := s.CreateAdmittedTurn(t.Context(), admission); !errors.Is(err, ErrGoalAdmissionChanged) {
				t.Fatalf("stale automatic continuation was accepted: %v", err)
			}
			after, err := s.GetThread(thread.ID)
			if err != nil || after.GoalAutoTurns != wantCount || after.Goal != wantGoal || after.GoalCapped != (newer == "pause") {
				t.Fatalf("refused start changed the newer goal: %+v, %v", after, err)
			}
			if turns, err := s.ListTurns(thread.ID); err != nil || len(turns) != wantTurns {
				t.Fatalf("refused start wrote a turn: %+v, %v", turns, err)
			}
		})
	}
}

func TestGoalAdmissionRejectsAnIgnoredStateWrite(t *testing.T) {
	for _, kind := range []string{"manual", "automatic"} {
		t.Run(kind, func(t *testing.T) {
			s := open(t)
			thread := &Thread{Goal: "Verify the outcome", GoalAutoTurns: 1, GoalBlocked: kind == "manual"}
			if err := s.CreateThread(thread); err != nil {
				t.Fatal(err)
			}
			if err := s.DB().Exec(`CREATE TRIGGER ignore_goal_update BEFORE UPDATE OF goal_auto_turns ON threads
				BEGIN SELECT RAISE(IGNORE); END`).Error; err != nil {
				t.Fatal(err)
			}
			goal := &GoalTurnAdmission{Expected: *thread}
			if kind == "manual" {
				goal.ResumeEvent = &Event{Kind: "goal_resumed", Role: "human"}
			}
			events, err := s.CreateAdmittedTurn(t.Context(), TurnAdmission{Goal: goal,
				Turn: &Turn{ThreadID: thread.ID, GoalContinue: true}, Input: Message{Role: "user", Content: "Continue checking"}})
			if err == nil || !strings.Contains(err.Error(), "admitted goal update wrote 0 rows") || len(events) != 0 {
				t.Fatalf("ignored goal write was accepted: %+v, %v", events, err)
			}
			after, err := s.GetThread(thread.ID)
			if err != nil || after.GoalBlocked != thread.GoalBlocked || after.GoalAutoTurns != thread.GoalAutoTurns {
				t.Fatalf("refusal changed the goal state: %+v, %v", after, err)
			}
			if turns, err := s.ListTurns(thread.ID); err != nil || len(turns) != 0 {
				t.Fatalf("ignored goal write left recoverable work: %+v, %v", turns, err)
			}
		})
	}
}
