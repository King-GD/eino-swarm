package engine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestGoalVerificationUsesOnlyTheExplicitOption(t *testing.T) {
	for _, tc := range []struct {
		name, text, command string
		invalid             bool
	}{
		{name: "ordinary request", text: "Discuss whether the output is verified"},
		{name: "ordinary literal prefix", text: "--verification Evaluate the output"},
		{name: "explicit check", text: `--verify "test -f output" Deliver the result`, command: "test -f output"},
		{name: "escaped quotes", text: `--verify "test \"$n\" -eq 1" Deliver the result`, command: `test "$n" -eq 1`},
		{name: "missing command", text: "--verify", invalid: true},
		{name: "unquoted command", text: "--verify test Deliver the result", invalid: true},
		{name: "empty command", text: `--verify "" Deliver the result`, invalid: true},
		{name: "null byte", text: `--verify "test\u0000" Deliver the result`, invalid: true},
		{name: "missing objective", text: `--verify "test -f output"`, invalid: true},
		{name: "missing separator", text: `--verify "test -f output"Deliver the result`, invalid: true},
		{name: "too long", text: `--verify "test -f output" ` + strings.Repeat("x", goalMaxRunes), invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, verify, err := normalizeGoal(tc.text)
			if tc.invalid {
				if err == nil {
					t.Fatalf("invalid configuration accepted as %q", got)
				}
				return
			}
			if err != nil || verify != (tc.command != "") {
				t.Fatalf("parsed goal = %q, explicit check = %v, err = %v", got, verify, err)
			}
			cmd, err := goalVerificationCommand(got)
			if err != nil || cmd != tc.command {
				t.Fatalf("command = %q, want %q, err = %v", cmd, tc.command, err)
			}
		})
	}
}

func TestGoalVerificationPreservesLegacyGoalAndBindsEditsToNewEvidence(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("Goal verification migration", "", "")
	if err != nil {
		t.Fatal(err)
	}
	const original = `--verify "test -f output" Discuss the initial result.`
	// This is text a pre-upgrade application could store without selecting
	// verification. Its application API still uses semantic completion.
	if err := e.Store().UpdateThread(th.ID, map[string]any{"goal": original, "goal_started_at": time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if err := e.CompleteThreadGoal(th.ID, "The result was discussed."); err != nil {
		t.Fatal(err)
	}
	if err := e.SetThreadGoal(th.ID, original); err != nil {
		t.Fatal(err)
	}
	before, err := e.Store().GetThread(th.ID)
	if err != nil || before.GoalVerificationSeq <= 0 {
		t.Fatalf("explicit verification was not saved: %+v, %v", before, err)
	}
	if err := e.CompleteThreadGoal(th.ID, "Claims a successful test."); !errors.Is(err, store.ErrGoalVerification) {
		t.Fatalf("completion API bypassed the explicit check: %v", err)
	}
	if err := e.EditThreadGoal(th.ID, `--verify "test -f output" Deliver the revised result.`); err != nil {
		t.Fatal(err)
	}
	after, err := e.Store().GetThread(th.ID)
	if err != nil || after.GoalVerificationSeq <= before.GoalVerificationSeq ||
		!after.GoalStartedAt.Equal(*before.GoalStartedAt) || after.GoalComplete {
		t.Fatalf("editing must update verification ownership and retain goal age: before=%+v after=%+v err=%v", before, after, err)
	}
	if err := e.EditThreadGoal(th.ID, "Discuss the revised outcome."); err != nil {
		t.Fatal(err)
	}
	if err := e.CompleteThreadGoal(th.ID, "The revised result was discussed."); err != nil {
		t.Fatal(err)
	}
}

func TestGoalVerificationRejectsReferencesWithoutAnExplicitCommand(t *testing.T) {
	e := newTestEngine(t)
	if err := e.bindGoalVerification(context.Background(), &store.Thread{}, &store.GoalTurnScope{}, "exec", nil); !errors.Is(err, store.ErrGoalVerification) {
		t.Fatalf("a conventional goal should use semantic assessment: %v", err)
	}
	if err := e.bindGoalVerification(context.Background(), &store.Thread{GoalVerificationSeq: 1}, &store.GoalTurnScope{}, "exec", nil); !errors.Is(err, store.ErrGoalVerification) {
		t.Fatalf("verification metadata with a missing command should fail: %v", err)
	}
}

func TestGoalVerificationConfigurationRollsBackWhenItsTraceCannotBeStored(t *testing.T) {
	for _, tc := range []struct{ name, trigger string }{
		{name: "event error", trigger: `CREATE TRIGGER reject_verified_goal BEFORE INSERT ON events
			WHEN NEW.kind = 'goal' BEGIN SELECT RAISE(ABORT, 'goal receipt unavailable'); END`},
		{name: "event ignored", trigger: `CREATE TRIGGER reject_verified_goal BEFORE INSERT ON events
			WHEN NEW.kind = 'goal' BEGIN SELECT RAISE(IGNORE); END`},
		{name: "metadata ignored", trigger: `CREATE TRIGGER reject_verified_goal BEFORE UPDATE OF goal ON threads
			WHEN NEW.goal_verification_seq > 0 BEGIN SELECT RAISE(IGNORE); END`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newTestEngine(t)
			th, err := e.CreateThread("Goal change rollback", "", "")
			if err != nil {
				t.Fatal(err)
			}
			if err := e.Store().DB().Exec(tc.trigger).Error; err != nil {
				t.Fatal(err)
			}
			command := `/goal --verify "test -f artifact" Deliver it.`
			if _, err := e.StartTurn(th.ID, command); err == nil {
				t.Fatal("a verified goal was acknowledged without its durable update")
			}
			rejected, err := e.Store().GetThread(th.ID)
			if err != nil || rejected.Goal != "" || rejected.GoalVerificationSeq != 0 || hasKind(t, e, th.ID, KindGoal) {
				t.Fatalf("the failed goal update was partially written: %+v %v", rejected, err)
			}
			if err := e.Store().DB().Exec("DROP TRIGGER reject_verified_goal").Error; err != nil {
				t.Fatal(err)
			}
			if err := e.SetThreadGoal(th.ID, strings.TrimPrefix(command, "/goal ")); err != nil {
				t.Fatal(err)
			}
			retry, err := e.Store().GetThread(th.ID)
			if err != nil || retry.GoalVerificationSeq <= 0 || !hasKind(t, e, th.ID, KindGoal) {
				t.Fatalf("retry did not commit verification and its event together: %+v %v", retry, err)
			}
		})
	}
}

func TestGoalVerificationConfigurationSurvivesSearchIndexFailure(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("Goal search index", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Store().DB().Exec(`CREATE TRIGGER reject_goal_index BEFORE UPDATE ON search_docs
		BEGIN SELECT RAISE(ABORT, 'goal search index unavailable'); END`).Error; err != nil {
		t.Fatal(err)
	}
	const goal = `--verify "test -f artifact" Deliver it.`
	if err := e.SetThreadGoal(th.ID, goal); err != nil {
		t.Fatalf("the accepted goal could not be acknowledged: %v", err)
	}
	if err := e.Store().IndexThread(th.ID); err == nil || !strings.Contains(err.Error(), "goal search index unavailable") {
		t.Fatalf("the test did not make the index unavailable: %v", err)
	}
	current, err := e.Store().GetThread(th.ID)
	if err != nil || current.Goal != goal || current.GoalVerificationSeq == 0 || !hasKind(t, e, th.ID, KindGoal) {
		t.Fatalf("the index error lost the goal or its evidence: %+v %v", current, err)
	}
}
