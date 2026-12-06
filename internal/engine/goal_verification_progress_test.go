package engine

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestGoalVerificationWatchKeepsUnconfirmedEvidencePending(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("Check the output", "", "")
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	var watch GoalVerificationWatch
	var absent *GoalVerificationWatch
	if watch.Refresh(ctx, e, th.ID, 0).GoalVerification != nil || e.GoalVerificationProgress(ctx, th) != nil {
		t.Fatal("ordinary goal acquired an executable check")
	}
	result := store.Event{ThreadID: th.ID, Kind: "tool_result", Seq: 1}
	if _, changed := absent.After(ctx, e, result); changed {
		t.Fatal("a watch without verification tracking acquired a projection")
	}
	if _, changed := watch.After(ctx, e, result); changed {
		t.Fatal("ordinary tool traffic must not acquire a check")
	}
	if err := e.SetThreadGoal(th.ID, `--verify "check" Check the output.`); err != nil {
		t.Fatal(err)
	}
	th, err = e.Store().GetThread(th.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertPending := func(p *store.GoalVerificationProgress) {
		t.Helper()
		if p == nil || p.State != "pending" || p.ExitCode != 0 {
			t.Fatalf("invalid evidence should remain pending, got %+v", p)
		}
	}
	goal := store.Event{ThreadID: th.ID, Kind: KindGoal, Seq: th.GoalVerificationSeq}
	update, changed := watch.After(ctx, e, goal)
	if !changed {
		t.Fatal("setting the checked goal must update the watch")
	}
	assertPending(update.GoalVerification)
	for _, frame := range []store.Event{
		{ThreadID: th.ID, Kind: "tool_result"},
		{ThreadID: th.ID, Kind: "delta", Seq: th.GoalVerificationSeq + 1},
	} {
		if _, changed := watch.After(ctx, e, frame); changed {
			t.Fatalf("unrelated or volatile frame changed progress: %+v", frame)
		}
	}
	assertPending(watch.Refresh(ctx, e, "missing", 0).GoalVerification)
	invalid := *th
	invalid.Goal = "--verify"
	assertPending(e.GoalVerificationProgress(ctx, &invalid))
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	assertPending(e.GoalVerificationProgress(cancelled, th))
	workdir, err := e.executionWorkspace(th)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(workdir); err != nil {
		t.Fatal(err)
	}
	assertPending(e.GoalVerificationProgress(ctx, th))
}

func TestGoalVerificationWatchMovesToPendingAtTheNextTurn(t *testing.T) {
	for _, kind := range []string{KindUser, KindGoalContinued} {
		t.Run(kind, func(t *testing.T) {
			e := newTestEngine(t)
			th, err := e.CreateThread("Check the deliverable", "", "")
			if err != nil {
				t.Fatal(err)
			}
			if err := e.SetThreadGoal(th.ID, `--verify "check" Check the deliverable.`); err != nil {
				t.Fatal(err)
			}
			workdir, err := e.executionWorkspace(th)
			if err != nil {
				t.Fatal(err)
			}
			turn := store.Turn{ThreadID: th.ID, Status: store.TurnRunning}
			if err := e.Store().CreateTurn(&turn); err != nil {
				t.Fatal(err)
			}
			put := func(kind, call, text string) store.Event {
				t.Helper()
				ev := store.Event{ThreadID: th.ID, TurnID: turn.ID, Kind: kind, AgentID: "manager", ToolCallID: call, Text: text}
				if err := e.Store().AppendEvent(&ev); err != nil {
					t.Fatal(err)
				}
				return ev
			}
			put("tool_call", "check-id", `exec({"command":"check"})`)
			payload, err := json.Marshal(map[string]any{"full_command": "check", "workdir": workdir, "exit_code": 0, "failed": false})
			if err != nil {
				t.Fatal(err)
			}
			put("tool_result", "check-id", string(payload))
			if err := e.Store().FinishTurn(turn.ID, store.TurnDone, "", ""); err != nil {
				t.Fatal(err)
			}
			var watch GoalVerificationWatch
			if earlier := watch.Refresh(t.Context(), e, th.ID, 0).GoalVerification; earlier == nil || earlier.State != "stale" {
				t.Fatalf("expected a stale check on the old turn, got %+v", earlier)
			}
			turn = store.Turn{ThreadID: th.ID, Status: store.TurnRunning}
			if err := e.Store().CreateTurn(&turn); err != nil {
				t.Fatal(err)
			}
			first := put(kind, "", "Continue with the next slice.")
			update, changed := watch.After(t.Context(), e, first)
			if !changed || update.GoalVerification == nil || update.GoalVerification.State != "pending" {
				t.Fatalf("new turn did not clear the previous check: %+v, changed=%t", update.GoalVerification, changed)
			}
		})
	}
}
