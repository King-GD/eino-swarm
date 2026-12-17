package store

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func claimPreambleFixture(t *testing.T, s *Store, id string) *Turn {
	t.Helper()
	row, err := s.GetSchedule(id)
	if err != nil {
		t.Fatal(err)
	}
	run := &ScheduleRun{ScheduleID: row.ID, Kind: row.Kind, Status: ScheduleRunRunning, ThreadID: row.ThreadID, TurnID: NewID("tn_")}
	if row.Kind == ScheduleStandalone {
		run.ThreadID = NewID("th_")
	}
	if ok, err := s.CommitScheduleTick(row, map[string]any{"run_count": row.RunCount + 1}, run); !ok || err != nil {
		t.Fatalf("claim: ok=%v err=%v", ok, err)
	}
	return &Turn{ID: run.TurnID, ThreadID: run.ThreadID, ScheduleRunID: run.ID, ScheduleContinue: true}
}

func TestScheduledPreambleUsesExactRecurringFireAndPredecessor(t *testing.T) {
	for _, kind := range []string{ScheduleThread, ScheduleStandalone} {
		t.Run(kind, func(t *testing.T) {
			s := open(t)
			row := &Schedule{Kind: kind, ThreadID: "fixture-thread", EveryS: 60, Title: "Inspection"}
			if kind == ScheduleStandalone {
				row.ThreadID = ""
				row.EveryS = 0
				row.Cron = "* * * * *"
			}
			if err := s.CreateSchedule(row); err != nil {
				t.Fatal(err)
			}
			reject := func(want int) {
				t.Helper()
				turn := claimPreambleFixture(t, s, row.ID)
				for _, bad := range []*Turn{nil, {}, {ID: turn.ID, ThreadID: "another", ScheduleContinue: true, ScheduleRunID: turn.ScheduleRunID}, {ID: "other", ThreadID: turn.ThreadID, ScheduleContinue: true, ScheduleRunID: turn.ScheduleRunID}} {
					if n, p, err := s.RecordScheduledPreamble(bad, 1); err != nil || n != 0 || p {
						t.Fatalf("foreign receipt: %d %t %v", n, p, err)
					}
				}
				if n, p, err := s.RecordScheduledPreamble(turn, 3); err != nil || n != want || p != (want == 3) {
					t.Fatalf("want streak=%d, got %d paused=%t err=%v", want, n, p, err)
				}
				if want < 3 {
					if n, p, err := s.RecordScheduledPreamble(turn, 3); err != nil || n != want || p {
						t.Fatal("counted same run twice")
					}
				}
				if err := s.FinishRun(turn.ScheduleRunID, ScheduleRunError, "a localized summary", true); err != nil {
					t.Fatal(err)
				}
				run, err := s.GetRun(turn.ScheduleRunID)
				if err != nil || run.PreambleStreak != want {
					t.Fatalf("wrong run: %+v %v", run, err)
				}
				wire, _ := json.Marshal(run)
				if !strings.Contains(string(wire), "preamble_streak") || strings.Contains(string(wire), "previous_check") || run.PreviousCheckID != "" && strings.Contains(string(wire), run.PreviousCheckID) {
					t.Fatalf("wire=%s", wire)
				}
				if n, p, err := s.RecordScheduledPreamble(turn, 1); err != nil || p || n != 0 {
					t.Fatal("stale fire counted")
				}
			}
			reject(1)
			if err := s.UpdateSchedule(row.ID, map[string]any{"title": "Renamed"}); err != nil {
				t.Fatal(err)
			}
			fresh, _ := s.GetSchedule(row.ID)
			if ok, err := s.CommitScheduleTick(fresh, map[string]any{"next_run_at": time.Now()}, &ScheduleRun{ScheduleID: row.ID, Kind: kind, Status: ScheduleRunSkippedBusy}); !ok || err != nil {
				t.Fatalf("busy: %v", err)
			}
			reject(2)
			for _, status := range []string{ScheduleRunFindings, ScheduleRunQuiet, ScheduleRunError} {
				turn := claimPreambleFixture(t, s, row.ID)
				if err := s.FinishRun(turn.ScheduleRunID, status, "scheduled_preamble_only", false); err != nil {
					t.Fatal(err)
				}
				reject(1)
			}
			reject(2)
			reject(3)
			got, _ := s.GetSchedule(row.ID)
			wire, _ := json.Marshal(got)
			if got.Status != SchedulePaused || got.LastCheckID == "" || strings.Contains(string(wire), got.LastCheckID) {
				t.Fatalf("pause or private key leaked: %s", wire)
			}
			if _, err := s.ResumeScheduleUnderCap(row.ID, 10); err != nil {
				t.Fatal(err)
			}
			reject(1)
		})
	}
}

func TestScheduledPreambleClaimWithoutCadenceChange(t *testing.T) {
	s := open(t)
	row := &Schedule{Kind: ScheduleThread, ThreadID: "fixture-thread", EveryS: 60, Title: "Inspection"}
	if err := s.CreateSchedule(row); err != nil {
		t.Fatal(err)
	}
	first := claimPreambleFixture(t, s, row.ID)
	if count, paused, err := s.RecordScheduledPreamble(first, 3); err != nil || paused || count != 1 {
		t.Fatalf("first count=%d paused=%t err=%v", count, paused, err)
	}
	if err := s.FinishRun(first.ScheduleRunID, ScheduleRunError, "incomplete", true); err != nil {
		t.Fatal(err)
	}
	current, err := s.GetSchedule(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	run := &ScheduleRun{ID: NewID("srun_"), ScheduleID: current.ID, Kind: current.Kind, ThreadID: current.ThreadID, TurnID: NewID("tn_"), Status: ScheduleRunRunning}
	if ok, err := s.CommitScheduleTick(current, nil, run); !ok || err != nil {
		t.Fatalf("claim: ok=%t err=%v", ok, err)
	}
	fresh, err := s.GetSchedule(row.ID)
	if err != nil || fresh.LastCheckID != run.ID || run.PreviousCheckID != first.ScheduleRunID || !fresh.NextRunAt.Equal(current.NextRunAt) {
		t.Fatalf("lost claim or advanced cadence: %+v err=%v", fresh, err)
	}
	turn := &Turn{ID: run.TurnID, ScheduleRunID: run.ID, ThreadID: run.ThreadID, ScheduleContinue: true}
	if count, paused, err := s.RecordScheduledPreamble(turn, 3); err != nil || paused || count != 2 {
		t.Fatalf("next count=%d paused=%t err=%v", count, paused, err)
	}
}

func TestScheduledPreambleCannotPauseChangedWork(t *testing.T) {
	for _, mode := range []string{"prompt", "cadence", "target", "pause/resume", "cancel", "rearm", "replace", "expired", "superseded", "one shot", "unbound legacy"} {
		t.Run(mode, func(t *testing.T) {
			s := open(t)
			row := &Schedule{Kind: ScheduleThread, ThreadID: "t", Prompt: "Check", EveryS: 60}
			if mode == "one shot" {
				row.DelayS = 60
				row.EveryS = 0
			}
			if err := s.CreateSchedule(row); err != nil {
				t.Fatal(err)
			}
			turn := claimPreambleFixture(t, s, row.ID)
			update := func(fields map[string]any) {
				t.Helper()
				if err := s.UpdateSchedule(row.ID, fields); err != nil {
					t.Fatal(err)
				}
			}
			switch mode {
			case "prompt":
				update(map[string]any{"prompt": "Review"})
			case "cadence":
				update(map[string]any{"every_s": 90})
			case "target":
				update(map[string]any{"thread_id": "new", "kind": ScheduleThread})
			case "pause/resume":
				update(map[string]any{"status": SchedulePaused})
				update(map[string]any{"status": ScheduleActive})
			case "cancel":
				if _, err := s.CancelSchedule(row.ID); err != nil {
					t.Fatal(err)
				}
			case "rearm":
				if err := s.RearmScheduleForTurn(nil, row.ID, 10, map[string]any{"next_run_at": time.Now()}); err != nil {
					t.Fatal(err)
				}
			case "replace":
				if err := s.ReplaceThreadWakeForTurn(nil, row.ThreadID, row.ID, map[string]any{"prompt": "Replacement"}); err != nil {
					t.Fatal(err)
				}
			case "expired":
				update(map[string]any{"status": ScheduleDone})
			case "superseded":
				claimPreambleFixture(t, s, row.ID)
			case "unbound legacy":
				update(map[string]any{"last_check_id": nil})
			}
			if n, p, err := s.RecordScheduledPreamble(turn, 1); n != 0 || p || err != nil {
				t.Fatalf("late result wrote streak=%d paused=%t err=%v", n, p, err)
			}
			got, err := s.GetSchedule(row.ID)
			if err != nil || got.Status == SchedulePaused {
				t.Fatalf("unowned pause: %v %v", got, err)
			}
		})
	}
}

func TestScheduledPreamblePauseAndCountRollbackTogether(t *testing.T) {
	for _, table := range []string{"schedule_runs", "schedules"} {
		t.Run(table, func(t *testing.T) {
			s := open(t)
			row := &Schedule{Kind: ScheduleThread, ThreadID: "fixture", EveryS: 60}
			if err := s.CreateSchedule(row); err != nil {
				t.Fatal(err)
			}
			turn := claimPreambleFixture(t, s, row.ID)
			if err := s.DB().Exec("CREATE TRIGGER ignore_write BEFORE UPDATE ON " + table + " BEGIN SELECT RAISE(IGNORE); END").Error; err != nil {
				t.Fatal(err)
			}
			if n, p, err := s.RecordScheduledPreamble(turn, 1); err == nil || p || n != 0 {
				t.Fatalf("lost failure: %d %t %v", n, p, err)
			}
			got, _ := s.GetSchedule(row.ID)
			run, _ := s.GetRun(turn.ScheduleRunID)
			if got.Status != ScheduleActive || run.PreambleStreak != 0 {
				t.Fatal("partial pause or streak")
			}
		})
	}
}

func TestScheduledExecutionUsesOnlyActualTurnReceipts(t *testing.T) {
	s := open(t)
	const synthetic = "retry cleanup"
	th := &Thread{Title: "Scheduled execution"}
	if err := s.CreateThread(th); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		kind, text, err string
		want            bool
	}{
		{"schedule_report", "", "", true},
		{"tool_result", "", "failed", true},
		{"tool_result", synthetic, "", true},
		{"tool_result", "", synthetic, true},
		{"tool_result", synthetic, synthetic, false},
		{"builtin_tool", "", "", true},
		{"agent_message", "a result", "", false},
		{"tool_call", "", "", false},
	} {
		id := NewID("tn_")
		ev := Event{ThreadID: th.ID, TurnID: id, Kind: tc.kind, Text: tc.text, Err: tc.err}
		if err := s.AppendEvent(&ev); err != nil {
			t.Fatal(err)
		}
		if found, err := s.HasScheduledExecution(th.ID, id, synthetic); err != nil || found != tc.want {
			t.Errorf("activity for %+v: %v %v", tc, found, err)
		}
		if found, err := s.HasScheduledExecution("unrelated", id, synthetic); err != nil || found {
			t.Fatal("foreign receipt")
		}
	}
	if err := s.DB().Exec("ALTER TABLE events RENAME TO hidden_scheduled_execution").Error; err != nil {
		t.Fatal(err)
	}
	if found, err := s.HasScheduledExecution(th.ID, "unknown", synthetic); err == nil || found {
		t.Fatal("unknown receipt did not surface")
	}
}

// Simulate reopening an existing installation. Neither the assistant's
// text nor a previous error is a substitute for a newly observed outcome.
func TestScheduledOutcomeMigrationPreservesExistingCallsAndStartsUnlinked(t *testing.T) {
	path := filepath.Join(t.TempDir(), "migration.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if s != nil {
			_ = s.Close()
		}
	}()
	thread := &Thread{Title: "Migration test"}
	if err := s.CreateThread(thread); err != nil {
		t.Fatal(err)
	}
	sch := &Schedule{Kind: ScheduleThread, ThreadID: thread.ID, EveryS: 60, Title: "Saved check"}
	if err := s.CreateSchedule(sch); err != nil {
		t.Fatal(err)
	}
	turn := claimPreambleFixture(t, s, sch.ID)
	turn.Status = TurnError
	if err := s.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishRun(turn.ScheduleRunID, ScheduleRunError, "scheduled_preamble_only", true); err != nil {
		t.Fatal(err)
	}
	call := &LLMCall{ThreadID: thread.ID, TurnID: turn.ID, AgentID: "manager", PromptTokens: 123}
	if err := s.AppendLLMCall(call); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		"ALTER TABLE schedules DROP COLUMN last_check_id",
		"ALTER TABLE schedule_runs DROP COLUMN previous_check_id",
		"ALTER TABLE schedule_runs DROP COLUMN preamble_streak",
		"ALTER TABLE llm_calls DROP COLUMN finish_reason",
		"ALTER TABLE llm_calls DROP COLUMN response_status",
		"ALTER TABLE llm_calls DROP COLUMN tool_call_signal",
		"ALTER TABLE llm_calls DROP COLUMN request_id",
	} {
		if err := s.DB().Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := s.GetSchedule(sch.ID)
	if err != nil || saved.LastCheckID != "" || saved.Status != ScheduleActive {
		t.Fatalf("schedule=%+v err=%v", saved, err)
	}
	run, err := s.GetRun(turn.ScheduleRunID)
	if err != nil || run.Status != ScheduleRunError || run.Summary != "scheduled_preamble_only" || run.PreambleStreak != 0 || run.PreviousCheckID != "" {
		t.Fatalf("run=%+v err=%v", run, err)
	}
	calls, err := s.ListLLMCalls(turn.ID)
	if err != nil || len(calls) != 1 || calls[0].ID != call.ID || calls[0].PromptTokens != 123 {
		t.Fatalf("calls=%+v err=%v", calls, err)
	}
	body, err := json.Marshal(calls[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"finish_reason", "response_status", "tool_call_signal", "request_id"} {
		if strings.Contains(string(body), field) {
			t.Fatalf("fabricated metadata %q", field)
		}
	}
	next := claimPreambleFixture(t, s, sch.ID)
	if err := s.CreateTurn(next); err != nil {
		t.Fatal(err)
	}
	if count, paused, err := s.RecordScheduledPreamble(next, 3); err != nil || paused || count != 1 {
		t.Fatalf("count=%d paused=%t err=%v", count, paused, err)
	}
	if err := s.AppendLLMCall(&LLMCall{ThreadID: thread.ID, TurnID: next.ID, AgentID: "manager", FinishReason: "stop", ResponseStatus: "completed", ToolCallSignal: "none", RequestID: "0123456789abcdef0123456789abcdef"}); err != nil {
		t.Fatal(err)
	}
	calls, err = s.ListLLMCalls(next.ID)
	if err != nil || len(calls) != 1 || calls[0].FinishReason != "stop" || calls[0].ResponseStatus != "completed" || calls[0].ToolCallSignal != "none" || calls[0].RequestID != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("new calls=%+v err=%v", calls, err)
	}
}
