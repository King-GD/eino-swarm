package store

import (
	"errors"
	"testing"
)

func TestRecentGoalAttemptsDoNotChargeEarlierWorkAfterHumanResume(t *testing.T) {
	s, scope, _ := storedGoalTurn(t)
	postGoalTrace(t, s, scope, "error", "", "")
	if err := s.AppendEvent(&Event{ThreadID: scope.ThreadID, TurnID: scope.TurnID, Kind: "goal_resumed", Role: "human"}); err != nil {
		t.Fatal(err)
	}
	// A late worker is not an extra failed manager check after the reset.
	postGoalTrace(t, s, scope, "finished", "", "")
	prior, err := s.RecentGoalAttempts(scope.ThreadID, 3)
	if err != nil || len(prior) != 0 {
		t.Fatalf("old attempt survived reset %+v %v", prior, err)
	}
	for i := 0; i < 3; i++ {
		turn := Turn{ThreadID: scope.ThreadID, GoalContinue: true}
		if err := s.CreateTurn(&turn); err != nil {
			t.Fatal(err)
		}
		scope.TurnID = turn.ID
		postGoalTrace(t, s, scope, "tool_call", "r", "read({})")
		postGoalTrace(t, s, scope, "restart_checkpoint", "", "private")
		postGoalTrace(t, s, scope, "tool_result", "r", "{}")
		postGoalTrace(t, s, scope, "done", "", "")
		if err := s.FinishTurn(turn.ID, TurnDone, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	attempts, err := s.RecentGoalAttempts(scope.ThreadID, 2)
	if err != nil || len(attempts) != 2 || attempts[0].ID != scope.TurnID || attempts[1].Seq >= attempts[0].Seq {
		t.Fatalf("latest attempts %+v %v", attempts, err)
	}
	rows, err := s.GoalActivityEvents(scope.ThreadID, scope.TurnID, 1)
	if err != nil || len(rows) != 2 || rows[0].Kind != "tool_call" || rows[1].Kind != "tool_result" {
		t.Fatalf("bounded window %+v %v", rows, err)
	}
	if rows, err := s.GoalActivityEvents(scope.ThreadID, scope.TurnID, 0); rows != nil || err != nil {
		t.Fatal("unbounded activity read")
	}
	if rows, err := s.RecentGoalAttempts(scope.ThreadID, -1); rows != nil || err != nil {
		t.Fatal("unbounded retry read")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecentGoalAttempts(scope.ThreadID, 1); err == nil {
		t.Error("suppressed storage failure")
	}
}

func TestGoalActivityAndPauseCommitAtomically(t *testing.T) {
	for _, mode := range []string{"success", "event", "stale"} {
		t.Run(mode, func(t *testing.T) {
			s, scope, _ := storedGoalTurn(t)
			if mode == "event" {
				if err := s.DB().Exec(`CREATE TRIGGER reject_idle BEFORE INSERT ON events WHEN NEW.kind='goal_idle' BEGIN SELECT RAISE(ABORT,'failed'); END`).Error; err != nil {
					t.Fatal(err)
				}
			}
			if mode == "stale" {
				if err := s.CreateTurn(&Turn{ThreadID: scope.ThreadID}); err != nil {
					t.Fatal(err)
				}
			}
			changed, err := s.PauseGoalAfterTurn(scope, 0, &Event{Kind: "goal_idle", Text: "unchanged"})
			if changed != (mode == "success") || (err != nil) != (mode == "event") {
				t.Fatalf("pause %v %v", changed, err)
			}
			th, err := s.GetThread(scope.ThreadID)
			if err != nil || th.GoalCapped || th.GoalIdle != changed {
				t.Fatalf("pause flags diverged %+v %v", th, err)
			}
			if _, err := s.PauseGoalAfterTurn(scope, 0, &Event{Kind: "other"}); err == nil {
				t.Fatal("invalid pause accepted")
			}
		})
	}
}

func TestGoalProgressRefreshAndTheChecklistCommitTogether(t *testing.T) {
	for _, mode := range []string{"auto", "assigned", "generated", "renamed", "tool-title", "one-shot", "human", "insert-error", "prompt-error", "edit", "old-scope", "no-scope"} {
		t.Run(mode, func(t *testing.T) {
			s, scope, wake := storedGoalTurn(t)
			scope.ClaimedPrompt = "check current result"
			fields := map[string]any{"prompt": scope.ClaimedPrompt, "status": ScheduleActive, "title": "initial", "title_auto": true}
			switch mode {
			case "assigned":
				fields["title_auto"] = false
			case "one-shot":
				fields["status"] = ScheduleDone
			case "human":
				fields["created_by"] = ScheduleCreatedHuman
			case "edit":
				fields["prompt"] = "manual update"
			case "old-scope":
				scope.Goal = "retired"
			case "no-scope":
				scope.ClaimedPrompt = ""
			}
			if err := s.UpdateSchedule(wake.ID, fields); err != nil {
				t.Fatal(err)
			}
			if mode == "generated" || mode == "renamed" || mode == "tool-title" {
				if ok, err := s.ApplyAutoScheduleTitle(wake.ID, scope.ClaimedPrompt, "Generated old name"); err != nil || !ok {
					t.Fatalf("generate name %t %v", ok, err)
				}
				patch := map[string]any{"title": "chosen", "title_auto": false}
				switch mode {
				case "renamed":
					if err := s.UpdateSchedule(wake.ID, patch); err != nil {
						t.Fatal(err)
					}
				case "tool-title":
					if err := s.ReplaceThreadWakeForTurn(&scope, scope.ThreadID, wake.ID, patch); err != nil {
						t.Fatal(err)
					}
				}
			}
			if mode == "insert-error" || mode == "prompt-error" {
				statement := `CREATE TRIGGER reject_snapshot BEFORE INSERT ON events WHEN NEW.kind='goal_progress' BEGIN SELECT RAISE(ABORT,'injected'); END`
				if mode == "prompt-error" {
					statement = `CREATE TRIGGER reject_refresh BEFORE UPDATE OF prompt ON schedules BEGIN SELECT RAISE(ABORT,'injected'); END`
				}
				if err := s.DB().Exec(statement).Error; err != nil {
					t.Fatal(err)
				}
			}
			input := GoalChecklist{Items: []GoalCriterion{{Criterion: "Inspect all results"}}, NextStep: "read next result"}
			p, err := s.RecordGoalProgress(t.Context(), scope, 0, input, &Event{ToolCallID: "progress"})
			failed := mode == "insert-error" || mode == "prompt-error" || mode == "old-scope"
			if (err != nil) != failed || p.Ready || p.Advanced {
				t.Fatalf("record %+v %v", p, err)
			}
			if mode == "one-shot" {
				if err := s.RearmScheduleForTurn(&scope, wake.ID, 10, map[string]any{}); err != nil {
					t.Fatal(err)
				}
			}
			saved, err := s.GetSchedule(wake.ID)
			want, title := fields["prompt"].(string), "initial"
			switch mode {
			case "auto", "one-shot", "generated":
				want, title = input.NextStep, ""
			case "assigned":
				want = input.NextStep
			case "renamed", "tool-title":
				want, title = input.NextStep, "chosen"
			}
			if err != nil || saved.Prompt != want || saved.Title != title || !saved.NextRunAt.Equal(wake.NextRunAt) {
				t.Fatalf("want %q %q got %+v %v", want, title, saved, err)
			}
			latest, err := s.LatestGoalProgress(t.Context(), scope.ThreadID)
			if err != nil || (latest.Seq == 0) != failed {
				t.Fatalf("record divergence %+v %v", latest, err)
			}
		})
	}
}

func TestGoalMinimumRequiresPositiveEvidenceWithoutWeakeningExactCounts(t *testing.T) {
	count, observed := int64(3), int64(4)
	exact := acceptanceList()
	exact.Items[0].Expected, exact.Items[0].Observed = &count, &observed
	if _, _, err := exact.validate(GoalChecklist{}); !errors.Is(err, ErrGoalProgress) {
		t.Fatal("exact overflow passed")
	}
	minimum := acceptanceList()
	minimum.Items[0].Expected, minimum.Items[0].Observed, minimum.Items[0].AtLeast = &count, &observed, true
	if _, _, err := minimum.validate(exact); !errors.Is(err, ErrGoalProgress) {
		t.Fatal("silently replaced an exact target")
	}
	if ready, advanced, err := minimum.validate(GoalChecklist{}); err != nil || !ready || !advanced {
		t.Fatalf("minimum failed %v", err)
	}
	minimum.Items[0].Done, minimum.Items[0].Evidence, minimum.NextStep = false, "", "inspect again"
	if _, _, err := minimum.validate(GoalChecklist{}); !errors.Is(err, ErrGoalProgress) {
		t.Fatal("unsupported increase counted")
	}
}

func TestGoalRecoveryReadsOnlyTheLatestManagerActionsForThisAttempt(t *testing.T) {
	s, scope, _ := storedGoalTurn(t)
	turns := []string{scope.TurnID}
	if rows, err := s.GoalRecoveryCalls(scope.ThreadID, nil, 0, 1); err != nil || len(rows) != 0 {
		t.Fatal("missing attempt selected recovery history")
	}
	postGoalTrace(t, s, scope, "tool_call", "prior", "exec({})")
	postGoalTrace(t, s, scope, "tool_call", "last", "write({})")
	postGoalTrace(t, s, scope, "tool_result", "last", "receipt")
	for _, row := range []*Event{
		{TurnID: "unrelated", AgentID: "manager"},
		{TurnID: scope.TurnID, AgentID: "worker"},
		{TurnID: scope.TurnID, AgentID: "manager", WorkerGeneration: 1},
	} {
		row.ThreadID, row.Kind = scope.ThreadID, "tool_call"
		if err := s.AppendEvent(row); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := s.GoalRecoveryCalls(scope.ThreadID, turns, 0, 1)
	if err != nil || len(rows) != 1 || rows[0].ToolCallID != "last" || rows[0].Text != "write({})" {
		t.Fatalf("wrong recovery scope %v %v", rows, err)
	}
	if more, err := s.GoalRecoveryCalls(scope.ThreadID, turns, rows[0].Seq, 4); err != nil || len(more) != 0 {
		t.Fatalf("old actions included %v %v", more, err)
	}
	if GoalInspectionSucceeded("write", "written") || GoalInspectionSucceeded("read", "encoding=utf-8 path=work.txt offset=0") {
		t.Fatal("an invalid inspection unlocked recovery")
	}
}
