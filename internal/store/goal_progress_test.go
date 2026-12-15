package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	swarm "github.com/LubyRuffy/eino-swarm"
	"gorm.io/gorm"
)

func acceptanceList() GoalChecklist {
	return GoalChecklist{Items: []GoalCriterion{{Criterion: "Inspect required inputs", Done: true, Evidence: "All inputs read."}}}
}

func openAcceptanceList() GoalChecklist {
	return GoalChecklist{Items: []GoalCriterion{{Criterion: "Inspect required inputs"}}, NextStep: "Inspect all inputs."}
}

func TestGoalChecklistPreservesFullCriteriaAndRequiresEvidence(t *testing.T) {
	cases := []string{
		`{}`, `{"items":[{}]}`, `{"items":[{"criterion":"a"},{"criterion":" a "}],"next_step":"x"}`,
		`{"items":[{"criterion":"a","expected":0,"observed":0}],"next_step":"x"}`,
		`{"items":[{"criterion":"a","expected":2}],"next_step":"x"}`,
		`{"items":[{"criterion":"a","observed":2}],"next_step":"x"}`,
		`{"items":[{"criterion":"a","expected":2,"observed":-1}],"next_step":"x"}`,
		`{"items":[{"criterion":"a","expected":9007199254740992,"observed":0}],"next_step":"x"}`,
		`{"items":[{"criterion":"a","expected":2,"observed":1,"done":true,"evidence":"x"}]}`,
		`{"items":[{"criterion":"a","done":true,"evidence":"  "}]}`,
		`{"items":[{"criterion":"a","done":true,"evidence":"x","call_id":" bad"}]}`,
		`{"items":[{"criterion":"a","done":true,"evidence":"x"}],"next_step":"y"}`,
		`{"items":[{"criterion":"a","done":false}]}`,
		`{"items":[{"criterion":"a"}],"next_step":"` + strings.Repeat("界", 513) + `"}`,
	}
	for _, raw := range cases {
		var c GoalChecklist
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			t.Fatal(err)
		}
		if _, _, err := c.validate(GoalChecklist{}); !errors.Is(err, ErrGoalProgress) {
			t.Errorf("invalid input accepted: %s", raw)
		}
	}
	var c GoalChecklist
	if err := json.Unmarshal([]byte(`{"items":[{"criterion":" A ","expected":3,"observed":1,"evidence":"One returned."},{"criterion":"B"}],"next_step":" read again "}`), &c); err != nil {
		t.Fatal(err)
	}
	if ready, advanced, err := c.validate(GoalChecklist{}); err != nil || ready || !advanced || c.Items[0].Criterion != "A" || c.NextStep != "read again" {
		t.Fatalf("stage: %+v %v", c, err)
	}
	if _, advanced, err := c.validate(c); err != nil || advanced {
		t.Fatalf("reporting the same facts advanced the goal (%v)", err)
	}
	for _, raw := range []string{
		`[{"criterion":"A","expected":3,"observed":1}]`,
		`[{"criterion":"A"},{"criterion":"B"}]`,
		`[{"criterion":"A","expected":2,"observed":1},{"criterion":"B"}]`,
		`[{"criterion":"A","expected":3,"observed":3},{"criterion":"C"}]`,
	} {
		candidate := GoalChecklist{NextStep: "Continue."}
		if err := json.Unmarshal([]byte(raw), &candidate.Items); err != nil {
			t.Fatal(err)
		}
		if _, _, err := candidate.validate(c); !errors.Is(err, ErrGoalProgress) {
			t.Errorf("lost condition: %s", raw)
		}
	}
}

func TestGoalProgressCanOnlyCiteSuccessfulWork(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		ok         bool
	}{
		{"exec", `{"failed":false,"exit_code":0}`, true},
		{"exec", `{"failed":false,"exit_code":1}`, false},
		{"exec", `{"failed":false,"exit_code":0,"status":"running"}`, false},
		{"exec", `{"exit_code":0}`, false},
		{"read", "encoding=utf-8 path=work.txt offset=1\ncontents", true},
		{"read", "encoding=utf-8 path=work.txt\ncontents", false},
		{"read", `{"ok":true}`, true},
		{"read", `{"error":"missing"}`, false},
		{"read", `{"ok":false}`, false},
		{"read", "", false}, {"read", "{", false}, {"read", "null", false}, {"read", "{}", false},
		{"read", "plain unstructured claim", false},
		{"schedule_task", `{"ok":true}`, false},
		{"spawn_agent", `{"ok":true}`, false},
		{"complete_goal", `{"ok":true}`, false},
		{"wait_agents", `{"timed_out":true,"agents":[{"agent_id":"a","status":"running"}]}`, false},
		{"wait_agents", `{"agents":[{"agent_id":"a","status":"failed","error":"timeout"}]}`, false},
		{"wait_agents", `{"agents":[]}`, false},
		{"wait_agents", `{"agents":[{"agent_id":"a","status":"done"}]}`, true},
		{"wait_agents", `{"agents":[{"agent_id":"a","status":"done"},{"agent_id":"b","status":"unknown"}]}`, false},
	} {
		call, result := Event{AgentID: swarm.DefaultManagerID, Text: tc.name + "({})"}, Event{AgentID: swarm.DefaultManagerID, Text: tc.body}
		if successfulGoalWork(call, result) != tc.ok {
			t.Errorf("work %q %q want success %v", tc.name, tc.body, tc.ok)
		}
		result.Err = "transport error"
		if successfulGoalWork(call, result) {
			t.Error("errored receipt accepted")
		}
	}
}

func postGoalTrace(t *testing.T, s *Store, scope GoalTurnScope, kind, id, body string) {
	t.Helper()
	if err := s.AppendEvent(&Event{ThreadID: scope.ThreadID, TurnID: scope.TurnID, Kind: kind, AgentID: swarm.DefaultManagerID, ToolCallID: id, Text: body}); err != nil {
		t.Fatal(err)
	}
}

func TestGoalProgressNeedsMatchingWorkAndLastSuccessfulLocalCheck(t *testing.T) {
	s, scope, _ := storedGoalTurn(t)
	record := func(id string, want bool) {
		t.Helper()
		c := acceptanceList()
		c.Items[0].CallID = id
		p, err := s.RecordGoalProgress(t.Context(), scope, 0, c, &Event{ToolCallID: "progress"})
		if want && (err != nil || !p.Ready || p.Seq == 0) || !want && !errors.Is(err, ErrGoalProgress) {
			t.Fatalf("citation %q got %+v %v", id, p, err)
		}
	}
	record("unknown", false)
	record("progress", false)
	postGoalTrace(t, s, scope, "tool_call", "check", "exec({})")
	record("", false)
	postGoalTrace(t, s, scope, "tool_result", "check", `{"failed":true,"exit_code":1}`)
	record("", false)
	postGoalTrace(t, s, scope, "tool_call", "rerun", "exec({})")
	postGoalTrace(t, s, scope, "tool_result", "rerun", `{"failed":false,"exit_code":0}`)
	record("check", false)
	record("rerun", true)
	postGoalTrace(t, s, scope, "tool_result", "rerun", `{"failed":false,"exit_code":0}`)
	record("rerun", false)
	postGoalTrace(t, s, scope, "tool_call", "", "exec({})")
	record("", false)
}

func TestGoalCompletionRejectsMissingStaleOrCrossTurnProgress(t *testing.T) {
	for _, mode := range []string{"success", "late-call", "missing", "wrong-turn", "another-result", "work", "stopped", "reopen", "steer", "hidden-work", "foil", "same-call", "invalid", "wrong-seq", "other-turn", "unfinished", "blocked", "edited", "unwritable"} {
		t.Run(mode, func(t *testing.T) {
			s, scope, _ := storedGoalTurn(t)
			base, err := s.RecordGoalProgress(t.Context(), scope, 0, openAcceptanceList(), &Event{ToolCallID: "plan"})
			if err != nil {
				t.Fatal(err)
			}
			if mode == "unwritable" {
				if err := s.DB().Exec(`CREATE TRIGGER reject_progress BEFORE INSERT ON events WHEN NEW.kind='goal_progress' BEGIN SELECT RAISE(ABORT,'injected'); END`).Error; err != nil {
					t.Fatal(err)
				}
			}
			p, err := s.RecordGoalProgress(t.Context(), scope, 0, acceptanceList(), &Event{ToolCallID: "proof"})
			if mode == "unwritable" {
				if err == nil || p.Seq != 0 {
					t.Fatal("failed proof reported")
				}
				if got, err := s.LatestGoalProgress(t.Context(), scope.ThreadID); err != nil || got.Seq != base.Seq {
					t.Fatalf("rollback: %+v %v", got, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			scope.CompletionCallID = "finish"
			target := scope
			if mode == "wrong-turn" {
				target.TurnID = "stale"
			}
			if mode == "hidden-work" {
				postGoalTrace(t, s, scope, "tool_call", "old", "read({})")
			}
			if mode == "late-call" || mode == "hidden-work" {
				postGoalTrace(t, s, scope, "tool_call", "proof", "record_goal_progress({})")
			}
			seq := p.Seq
			if mode == "wrong-seq" {
				seq++
			}
			if mode != "missing" {
				postGoalTrace(t, s, target, "tool_result", "proof", fmt.Sprintf(`{"ready":true,"ok":true,"progress_seq":%d}`, seq))
			}
			switch mode {
			case "another-result":
				postGoalTrace(t, s, scope, "tool_result", "proof", "{}")
			case "work":
				postGoalTrace(t, s, scope, "tool_call", "read", "read({})")
			case "stopped":
				postGoalTrace(t, s, scope, "user_stop_requested", "", "")
			case "reopen":
				postGoalTrace(t, s, scope, "goal_resumed", "", "")
			case "steer":
				postGoalTrace(t, s, scope, "steer", "", "")
			case "late-call", "hidden-work":
				postGoalTrace(t, s, scope, "tool_call", "finish", "complete_goal({})")
			case "foil":
				postGoalTrace(t, s, scope, "tool_call", "finish", "read({})")
			case "same-call":
				scope.CompletionCallID = "proof"
			case "invalid", "unfinished":
				raw := "{"
				if mode == "unfinished" {
					raw = `{"goal_seq":0,"ready":true,"items":[{"criterion":"unfinished","done":false}]}`
				}
				if err := s.DB().Model(&Event{}).Where("thread_id=? AND seq=?", scope.ThreadID, p.Seq).Update("text", raw).Error; err != nil {
					t.Fatal(err)
				}
			case "other-turn":
				tr := Turn{ThreadID: scope.ThreadID}
				if err := s.CreateTurn(&tr); err != nil {
					t.Fatal(err)
				}
				scope.TurnID = tr.ID
			case "blocked":
				if err := s.UpdateThread(scope.ThreadID, map[string]any{"goal_blocked": true}); err != nil {
					t.Fatal(err)
				}
			case "edited":
				for _, goal := range []string{"Other objective", scope.Goal} {
					if _, err := s.UpdateGoalWithEvent(&Event{ThreadID: scope.ThreadID, TurnID: scope.TurnID, Text: goal}, false, true); err != nil {
						t.Fatal(err)
					}
				}
				if _, err := s.RecordGoalProgress(t.Context(), scope, 0, acceptanceList(), &Event{ToolCallID: "again"}); !errors.Is(err, ErrGoalProgress) {
					t.Fatalf("old revision accepted %v", err)
				}
			}
			ev := goalEvent(scope)
			ev.Text = `{"summary":"Checked."}`
			changed, err := s.CompleteGoalForTurn(scope, ev)
			want := mode == "success" || mode == "late-call"
			if changed != want || want && (err != nil || !strings.Contains(ev.Text, `"progress_seq":`)) || !want && !errors.Is(err, ErrGoalProgress) {
				t.Fatalf("changed=%v event=%+v err=%v", changed, ev, err)
			}
		})
	}
}

func TestGoalRewindingAnEditCannotRestoreRetiredEvidence(t *testing.T) {
	s, scope, _ := storedGoalTurn(t)
	if _, err := s.RecordGoalProgress(t.Context(), scope, 0, openAcceptanceList(), &Event{ToolCallID: "old"}); err != nil {
		t.Fatal(err)
	}
	tr := Turn{ThreadID: scope.ThreadID}
	if err := s.CreateTurn(&tr); err != nil {
		t.Fatal(err)
	}
	edit := Event{ThreadID: scope.ThreadID, TurnID: tr.ID, Text: "A different objective"}
	if _, err := s.UpdateGoalWithEvent(&edit, false, true); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.TruncateFromEventSeq(scope.ThreadID, edit.Seq); err != nil {
		t.Fatal(err)
	}
	latest, err := s.LatestGoalProgress(t.Context(), scope.ThreadID)
	if err != nil || latest.GoalSeq != edit.Seq || latest.Seq != 0 || len(latest.Items) != 0 {
		t.Fatalf("retired progress crossed a rewind: %+v %v", latest, err)
	}
}

func TestGoalContinuationCannotHideTheLastFailedLocalCheck(t *testing.T) {
	s, scope, _ := storedGoalTurn(t)
	edit := Event{ThreadID: scope.ThreadID, TurnID: scope.TurnID, Text: "Inspect all required work."}
	if _, err := s.UpdateGoalWithEvent(&edit, false, true); err != nil {
		t.Fatal(err)
	}
	scope.Goal = edit.Text
	if _, err := s.RecordGoalProgress(t.Context(), scope, edit.Seq, openAcceptanceList(), &Event{ToolCallID: "initial"}); err != nil {
		t.Fatal(err)
	}
	postGoalTrace(t, s, scope, "tool_call", "check", "exec({})")
	postGoalTrace(t, s, scope, "tool_result", "check", `{"failed":true,"exit_code":5}`)
	advance := func() {
		t.Helper()
		if err := s.FinishTurn(scope.TurnID, TurnDone, "", ""); err != nil {
			t.Fatal(err)
		}
		turn := Turn{ThreadID: scope.ThreadID, GoalContinue: true}
		if err := s.CreateTurn(&turn); err != nil {
			t.Fatal(err)
		}
		scope.TurnID = turn.ID
	}
	advance()
	// A different tool with the same ID on the successor is not the missing exit.
	postGoalTrace(t, s, scope, "tool_call", "check", "read({})")
	postGoalTrace(t, s, scope, "tool_result", "check", `{"ok":true}`)
	if _, err := s.RecordGoalProgress(t.Context(), scope, edit.Seq, acceptanceList(), &Event{ToolCallID: "wrong"}); !errors.Is(err, ErrGoalProgress) {
		t.Fatalf("unresolved local failure crossed a continuation: %v", err)
	}
	postGoalTrace(t, s, scope, "tool_call", "confirmed", "exec({})")
	postGoalTrace(t, s, scope, "tool_result", "confirmed", `{"failed":false,"exit_code":0}`)
	advance()
	if _, err := s.RecordGoalProgress(t.Context(), scope, edit.Seq, acceptanceList(), &Event{ToolCallID: "checked"}); err != nil {
		t.Fatalf("successful local check was lost: %v", err)
	}
}

func TestGoalProgressSurvivesAColdOpenAfterRewindingTheEditTurn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "goal.db")
	openStore := func() *Store {
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() })
		return s
	}
	s := openStore()
	th := &Thread{Goal: "Initial objective"}
	if err := s.CreateThread(th); err != nil {
		t.Fatal(err)
	}
	start := func() GoalTurnScope {
		turn := &Turn{ThreadID: th.ID}
		if err := s.CreateTurn(turn); err != nil {
			t.Fatal(err)
		}
		return GoalTurnScope{ThreadID: th.ID, TurnID: turn.ID, Goal: th.Goal}
	}
	before := start()
	if _, err := s.RecordGoalProgress(t.Context(), before, 0, openAcceptanceList(), &Event{ToolCallID: "prior"}); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishTurn(before.TurnID, TurnDone, "", ""); err != nil {
		t.Fatal(err)
	}
	th.Goal = "Revised objective"
	edit := Event{ThreadID: th.ID, TurnID: start().TurnID, Text: th.Goal}
	if _, err := s.UpdateGoalWithEvent(&edit, false, true); err != nil {
		t.Fatal(err)
	}
	marker, _, err := s.TruncateFromEventSeq(th.ID, edit.Seq)
	if err != nil || marker.Seq <= edit.Seq {
		t.Fatalf("rewind %v %v", marker, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = openStore()
	if p, err := s.LatestGoalProgress(t.Context(), th.ID); err != nil || p.GoalSeq != edit.Seq || p.Seq != 0 {
		t.Fatalf("old conditions became active: %+v %v", p, err)
	}
	after := start()
	fresh := openAcceptanceList()
	fresh.Items[0].Criterion = "Check only the revised work"
	plan, err := s.RecordGoalProgress(t.Context(), after, edit.Seq, fresh, &Event{ToolCallID: "after"})
	if err != nil || plan.Seq <= marker.Seq {
		t.Fatalf("fresh plan %v %v", plan, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = openStore()
	if p, err := s.LatestGoalProgress(t.Context(), th.ID); err != nil || p.Seq != plan.Seq || p.Items[0].Criterion != fresh.Items[0].Criterion {
		t.Fatalf("lost revised conditions %+v %v", p, err)
	}
}

func TestGoalProgressRefusesAnUnreadableOrObsoleteChecklist(t *testing.T) {
	for _, mode := range []string{"thread", "events", "active", "invalid", "closed", "empty", "one-shot"} {
		t.Run(mode, func(t *testing.T) {
			s, scope, wake := storedGoalTurn(t)
			sentinel := errors.New("unavailable proof")
			switch mode {
			case "thread", "events", "active":
				if err := s.DB().Callback().Query().Before("gorm:query").Register("fail-proof", func(tx *gorm.DB) {
					_, counting := tx.Statement.Dest.(*int64)
					if mode == "thread" && tx.Statement.Table == "threads" && len(tx.Statement.Selects) > 0 ||
						mode == "events" && tx.Statement.Table == "events" ||
						mode == "active" && tx.Statement.Table == "turns" && counting {
						_ = tx.AddError(sentinel)
					}
				}); err != nil {
					t.Fatal(err)
				}
			case "invalid", "one-shot":
				postGoalTrace(t, s, scope, GoalProgressKind, "bad", "{")
				if mode == "one-shot" {
					scope.ClaimedPrompt = "carry on"
					if err := s.UpdateSchedule(wake.ID, map[string]any{"prompt": scope.ClaimedPrompt}); err != nil {
						t.Fatal(err)
					}
					if err := s.RearmScheduleForTurn(&scope, wake.ID, 10, map[string]any{}); !errors.Is(err, ErrGoalProgress) {
						t.Fatalf("unreadable proof rearmed a wait: %v", err)
					}
					saved, err := s.GetSchedule(wake.ID)
					if err != nil || saved.Status != ScheduleDone {
						t.Fatal("rearm partially committed")
					}
					return
				}
			case "closed":
				if err := s.Close(); err != nil {
					t.Fatal(err)
				}
			}
			input := openAcceptanceList()
			if mode == "empty" {
				input.Items = nil
			}
			p, err := s.RecordGoalProgress(t.Context(), scope, 0, input, &Event{ToolCallID: "new"})
			if err == nil || p.Seq != 0 {
				t.Fatalf("unsupported proof returned %v %v", p, err)
			}
			if (mode == "thread" || mode == "active" || mode == "events") && !errors.Is(err, sentinel) {
				t.Fatalf("unexpected query error: %v", err)
			}
		})
	}
}
