package engine

import (
	"strings"
	"testing"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func hasGoalActivity(t *testing.T, e *Engine, threadID, turnID string) bool {
	t.Helper()
	a, err := e.goalActivity(threadID, turnID)
	if err != nil {
		t.Fatal(err)
	}
	return a.counted
}

func TestCountedGoalActivityIgnoresLifecycleTools(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	events := []store.Event{
		{ThreadID: th.ID, TurnID: "tn_1", Kind: swarm.NotifyToolCall.String(), Text: ToolCompleteGoal + "({})"},
		{ThreadID: th.ID, TurnID: "tn_1", Kind: swarm.NotifyToolCall.String(), Text: ToolBlockGoal + "({})"},
		{ThreadID: th.ID, TurnID: "tn_1", Kind: swarm.NotifyToolCall.String(), Text: " \t"},
		{ThreadID: th.ID, TurnID: "tn_1", Kind: swarm.NotifyAgentMessage.String(), Text: "still going"},
		{ThreadID: th.ID, TurnID: "tn_1", Kind: KindRestartCheckpoint, Text: strings.Repeat("hidden", 1024)},
	}
	for i := range events {
		if err := e.Store().AppendEvent(&events[i]); err != nil {
			t.Fatal(err)
		}
	}
	if hasGoalActivity(t, e, th.ID, "tn_1") {
		t.Fatal("complete_goal and block_goal must not count as progress")
	}
	if err := e.Store().AppendEvent(&store.Event{
		ThreadID: th.ID, TurnID: "tn_1", Kind: swarm.NotifyToolCall.String(), Text: "wait_agents({})",
	}); err != nil {
		t.Fatal(err)
	}
	if !hasGoalActivity(t, e, th.ID, "tn_1") {
		t.Fatal("a live wait is progress, not an empty continuation")
	}
	if hasGoalActivity(t, e, th.ID, "tn_other") {
		t.Fatal("activity on another turn must not leak")
	}
}

func TestAContinuationWithoutToolsStopsAutoContinue(t *testing.T) {
	e := newTestEngine(t)
	e.Config().Swarm.GoalMaxAutoTurns = 8
	th, _ := e.CreateThread("", "", "")
	if err := e.SetThreadGoal(th.ID, "keep going"); err != nil {
		t.Fatal(err)
	}
	empty := &store.Turn{
		ThreadID:     th.ID,
		Status:       store.TurnDone,
		GoalContinue: true,
		ProviderID:   th.ProviderID,
		Model:        th.Model,
	}
	if err := e.Store().CreateTurn(empty); err != nil {
		t.Fatal(err)
	}
	e.runtimeFor(th.ID).continueGoal(store.TurnDone)

	got, err := e.Store().GetThread(th.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !got.GoalIdle || got.GoalBlocked || got.GoalCapped {
		t.Fatalf("want an idle open goal, got %+v", got)
	}
	if !hasKind(t, e, th.ID, KindGoalIdle) {
		t.Fatal("missing goal_idle event")
	}
	turns, _ := e.Store().ListTurns(th.ID)
	if len(turns) != 1 {
		t.Fatalf("an empty continuation must not start another turn, got %d", len(turns))
	}

	e.runtimeFor(th.ID).continueGoal(store.TurnDone)
	turns, _ = e.Store().ListTurns(th.ID)
	if len(turns) != 1 {
		t.Fatalf("a held goal must stay held, got %d", len(turns))
	}
}

func TestAContinuationWithToolsKeepsAutoContinue(t *testing.T) {
	provider.SetCompleteOpenGoal(false)
	t.Cleanup(func() { provider.SetCompleteOpenGoal(true) })

	e := newTestEngine(t)
	e.Config().Swarm.GoalMaxAutoTurns = 8
	th, _ := e.CreateThread("", "", "")
	if err := e.SetThreadGoal(th.ID, "keep going"); err != nil {
		t.Fatal(err)
	}
	work := &store.Turn{
		ThreadID:     th.ID,
		Status:       store.TurnDone,
		GoalContinue: true,
		ProviderID:   th.ProviderID,
		Model:        th.Model,
	}
	if err := e.Store().CreateTurn(work); err != nil {
		t.Fatal(err)
	}
	if err := e.Store().AppendEvent(&store.Event{
		ThreadID: th.ID, TurnID: work.ID,
		Kind: swarm.NotifyToolCall.String(), AgentID: swarm.DefaultManagerID,
		Text: "wait_agents({})",
	}); err != nil {
		t.Fatal(err)
	}

	e.runtimeFor(th.ID).continueGoal(store.TurnDone)
	turns := waitForTurnCount(t, e, th.ID, 2)
	if !turns[1].GoalContinue {
		t.Fatalf("a continuation with tools must start the next turn: %+v", turns[1])
	}
	got, _ := e.Store().GetThread(th.ID)
	if got.GoalIdle {
		t.Fatal("tool activity must not hold auto-continue")
	}
	_ = e.Interrupt(th.ID)
	waitSettled(t, e, th.ID)
}

func TestAHumanMessagePreservesAHeldGoal(t *testing.T) {
	provider.SetCompleteOpenGoal(false)
	t.Cleanup(func() { provider.SetCompleteOpenGoal(true) })
	e := newTestEngine(t)
	th, _ := e.CreateThread("", "", "")
	if err := e.SetThreadGoal(th.ID, "keep going"); err != nil {
		t.Fatal(err)
	}
	if err := e.Store().UpdateThread(th.ID, map[string]any{"goal_idle": true, "goal_auto_turns": 3}); err != nil {
		t.Fatal(err)
	}
	turn, err := e.StartTurn(th.ID, "keep going")
	if err != nil {
		t.Fatal(err)
	}
	waitForTurn(t, e, turn.ID)
	waitSettled(t, e, th.ID)
	got, _ := e.Store().GetThread(th.ID)
	turns, _ := e.Store().ListTurns(th.ID)
	if !got.GoalIdle || got.GoalAutoTurns != 3 || len(turns) != 1 {
		t.Fatalf("an ordinary message must preserve idle pursuit and its budget: idle=%v auto=%d turns=%d", got.GoalIdle, got.GoalAutoTurns, len(turns))
	}
}

func TestResumeClearsAHeldGoal(t *testing.T) {
	provider.SetCompleteOpenGoal(false)
	t.Cleanup(func() { provider.SetCompleteOpenGoal(true) })
	e := newTestEngine(t)
	e.Config().Swarm.GoalMaxAutoTurns = 1
	th, _ := e.CreateThread("", "", "")
	if err := e.SetThreadGoal(th.ID, "keep going"); err != nil {
		t.Fatal(err)
	}
	if err := e.Store().UpdateThread(th.ID, map[string]any{"goal_idle": true}); err != nil {
		t.Fatal(err)
	}
	turn, err := e.ResumeThreadGoal(th.ID)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := e.Store().GetThread(th.ID)
	if got.GoalIdle {
		t.Fatal("resume must clear the hold")
	}
	waitForTurn(t, e, turn.ID)
	turns := waitForTurnCount(t, e, th.ID, 2)
	waitForRecordedGoalCap(t, e, th.ID)
	got, _ = e.Store().GetThread(th.ID)
	if !turns[0].GoalContinue || !turns[1].GoalContinue || got.GoalIdle || !got.GoalCapped || got.GoalAutoTurns != 1 {
		t.Fatalf("explicit resume must grant a new continuation budget: thread=%+v turns=%+v", got, turns)
	}
}

func TestGoalContinuesWhenTheManagerStopsCallingTools(t *testing.T) {
	provider.SetCompleteOpenGoal(false)
	t.Cleanup(func() { provider.SetCompleteOpenGoal(true) })

	e := newTestEngine(t)
	e.Config().Swarm.GoalMaxAutoTurns = 8
	th, _ := e.CreateThread("", "", "")
	if err := e.SetThreadGoal(th.ID, "keep going"); err != nil {
		t.Fatal(err)
	}
	first, err := e.StartTurn(th.ID, "start the work")
	if err != nil {
		t.Fatal(err)
	}
	waitForTurn(t, e, first.ID)
	turns := waitForTurnCount(t, e, th.ID, 2)
	if !turns[1].GoalContinue {
		t.Fatalf("the model stopping tools must auto-continue, got %+v", turns[1])
	}
	if hasKind(t, e, th.ID, KindGoalSession) {
		t.Fatal("a model checkpoint must not record goal_session")
	}
	_ = e.Interrupt(th.ID)
	waitSettled(t, e, th.ID)
}

func TestHoldGoalIdleIsIdempotentAndSkipsMissingThreads(t *testing.T) {
	e := newTestEngine(t)
	e.runtimeFor("th_missing").continueGoal(store.TurnDone)
	th, _ := e.CreateThread("", "", "")
	e.runtimeFor(th.ID).continueGoal(store.TurnDone)
	if hasKind(t, e, th.ID, KindGoalIdle) {
		t.Fatal("no standing objective to hold")
	}
	if err := e.SetThreadGoal(th.ID, "keep going"); err != nil {
		t.Fatal(err)
	}
	turn := store.Turn{ThreadID: th.ID, GoalContinue: true, Status: store.TurnDone}
	if err := e.store.CreateTurn(&turn); err != nil {
		t.Fatal(err)
	}
	e.runtimeFor(th.ID).continueGoal(store.TurnDone)
	e.runtimeFor(th.ID).continueGoal(store.TurnDone)
	events, _ := e.Replay(th.ID, 0)
	n := 0
	for _, ev := range events {
		if ev.Kind == KindGoalIdle {
			n++
			if !strings.Contains(ev.Text, "no progress") {
				t.Fatalf("idle notice=%q", ev.Text)
			}
		}
	}
	if n != 1 {
		t.Fatalf("holding twice must not emit twice, got %d", n)
	}
}

func TestLastThreadTurnIsNilWhenEmpty(t *testing.T) {
	e := newTestEngine(t)
	if lastThreadTurn(e, "th_missing") != nil {
		t.Fatal("a missing thread has no last turn")
	}
	th, _ := e.CreateThread("", "", "")
	if lastThreadTurn(e, th.ID) != nil {
		t.Fatal("a new conversation has no last turn")
	}
}

func TestTurnHasCountedGoalActivityRejectsAnEmptyTurn(t *testing.T) {
	e := newTestEngine(t)
	th, _ := e.CreateThread("", "", "")
	if hasGoalActivity(t, e, th.ID, "") {
		t.Fatal("an empty turn id is not activity")
	}
	if hasGoalActivity(t, e, th.ID, "tn_missing") {
		t.Fatal("a turn with no events is not activity")
	}
}
