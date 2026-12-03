package engine

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

func TestGoalWaitRetargetsADifferentRunningGeneration(t *testing.T) {
	expected := []swarm.PendingAgent{{AgentID: "worker-b", Generation: 2, Running: true}}
	current := []swarm.PendingAgent{{AgentID: "worker-a", Generation: 4, Running: true}}
	next, err := applyGoalWait(swarm.ErrPendingGenerationChanged, expected, current)
	if err != nil || !samePending(next, current) {
		t.Fatalf("different running generation: next=%+v err=%v", next, err)
	}
	left := []swarm.PendingAgent{{AgentID: "worker-b", Generation: 2, Running: true}, {AgentID: "worker-a", Generation: 4, Running: true}}
	right := []swarm.PendingAgent{{AgentID: "worker-a", Generation: 4, Running: true}, {AgentID: "worker-b", Generation: 2, Running: true}}
	if !samePending(left, right) {
		t.Fatal("identity comparison depended on slice order")
	}
	tied := []swarm.PendingAgent{{AgentID: "worker-a", Generation: 2, Running: true}, {AgentID: "worker-a", Generation: 1, Running: true}}
	if !samePending(tied, []swarm.PendingAgent{{AgentID: "worker-a", Generation: 1, Running: true}, {AgentID: "worker-a", Generation: 2, Running: true}}) {
		t.Fatal("same worker generations compared unequal")
	}
	if samePending(left, right[:1]) {
		t.Fatal("different pending lengths compared equal")
	}
}

func TestGoalWaitStopsWhenTheSameRunningGenerationDoesNotFinish(t *testing.T) {
	expected := []swarm.PendingAgent{{AgentID: "worker-a", Generation: 3, Running: true}}
	for _, err := range []error{nil, swarm.ErrPendingGenerationChanged} {
		next, got := applyGoalWait(err, expected, append([]swarm.PendingAgent(nil), expected...))
		if !errors.Is(got, errFinalGoalWaitIncomplete) || next != nil {
			t.Fatalf("same running snapshot err=%v: next=%+v got=%v", err, next, got)
		}
	}
}

func TestGoalWaitReturnsFinishedAndMixedDebtToTheOrdinaryGate(t *testing.T) {
	expected := []swarm.PendingAgent{
		{AgentID: "worker-a", Generation: 1, Running: true},
		{AgentID: "worker-b", Generation: 2, Running: true},
	}
	ready := []swarm.PendingAgent{
		{AgentID: "worker-a", Generation: 1},
		{AgentID: "worker-b", Generation: 2},
	}
	cases := [][]swarm.PendingAgent{
		ready,
		nil,
		{{AgentID: "worker-a", Generation: 1}},
		{{AgentID: "worker-a", Generation: 1}, {AgentID: "worker-b", Generation: 2, Running: true}},
		{{AgentID: "worker-a", Generation: 9}},
	}
	for _, current := range cases {
		next, readyFlag := nextGoalWait(nil, expected, current)
		next, err := applyGoalWait(nil, expected, current)
		if err != nil || len(next) != 0 {
			t.Fatalf("debt re-entered the running wait: current=%+v next=%+v err=%v ready=%v", current, next, err, readyFlag)
		}
	}
	if _, readyFlag := nextGoalWait(nil, expected, ready); !readyFlag {
		t.Fatal("exact finished generations were not complete")
	}
	if !allKnownRunning(expected) || allKnownRunning(nil) || allKnownRunning(ready) {
		t.Fatal("running-generation predicate changed")
	}
}

func TestFinalGoalWaitRetargetsAStaleRunningGeneration(t *testing.T) {
	release := make(chan struct{})
	rel := sync.OnceFunc(func() { close(release) })
	reg := swarm.NewRegistry()
	t.Cleanup(reg.Close)
	t.Cleanup(rel)
	started := make(chan struct{})
	reg.ModelBuilder = func(string, string) model.BaseChatModel {
		return &goalWaitModel{started: started, release: release}
	}
	if _, err := reg.Spawn(t.Context(), "verifier", "Inspect the assigned inputs.", reg.ModelBuilder); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not reach its model call")
	}
	current := reg.PendingAgents()
	if len(current) != 1 || !current[0].Running || current[0].Generation <= 0 {
		t.Fatalf("worker was not a known running generation: %+v", current)
	}
	stale := append([]swarm.PendingAgent(nil), current...)
	stale[0].Generation += 5
	done := make(chan error, 1)
	go func() { done <- waitForFinalGoalWorkers(t.Context(), reg, stale) }()
	select {
	case err := <-done:
		t.Fatalf("stale generation returned before the real one finished: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	rel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("wait did not return after the real generation finished")
	}
}

func TestFinalGoalWaitStopsWhenItsContextIsCancelled(t *testing.T) {
	release := make(chan struct{})
	rel := sync.OnceFunc(func() { close(release) })
	reg := swarm.NewRegistry()
	t.Cleanup(reg.Close)
	t.Cleanup(rel)
	started := make(chan struct{})
	reg.ModelBuilder = func(string, string) model.BaseChatModel {
		return &goalWaitModel{started: started, release: release}
	}
	if _, err := reg.Spawn(context.Background(), "verifier", "Inspect the assigned inputs.", reg.ModelBuilder); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not reach its model call")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- waitForFinalGoalWorkers(ctx, reg, reg.PendingAgents()) }()
	select {
	case err := <-done:
		t.Fatalf("wait returned before cancellation: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancellation did not stop the running wait")
	}
	rel()
}

func TestFinalGoalWaitRejectsFinishedDebtImmediately(t *testing.T) {
	reg := swarm.NewRegistry()
	t.Cleanup(reg.Close)
	start := time.Now()
	err := waitForFinalGoalWorkers(t.Context(), reg, []swarm.PendingAgent{{AgentID: "worker-a", Generation: 1}})
	if !errors.Is(err, errFinalGoalWaitNotRunning) || time.Since(start) > 200*time.Millisecond {
		t.Fatalf("finished debt entered the running wait: %v after %s", err, time.Since(start))
	}
}

func TestFinalGoalPauseSettlesOnlyTheSameRunningGeneration(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("final goal pause", "", "")
	if err != nil {
		t.Fatal(err)
	}
	rt := e.runtimeFor(th.ID)
	th.Goal = "Verify the assigned state."
	th.GoalAutoTurns = e.cfg.Swarm.GoalAutoTurns()
	running := []swarm.PendingAgent{{AgentID: "worker-a", Generation: 4, Running: true}}
	pause := &workerCollectionPause{Reason: "workers_uncollected", WaitID: "wait-final", Workers: running, WorkerIDs: []string{"worker-a"}}
	if !rt.shouldSettleFinalGoalPause(th, pause, running) {
		t.Fatal("same running generation stayed on the human card")
	}
	pause.AutomaticResume = true
	if rt.shouldSettleFinalGoalPause(th, pause, running) {
		t.Fatal("an automatic wake was settled as a human card")
	}
	pause.AutomaticResume = false
	yes := true
	pause.Decision = &yes
	if rt.shouldSettleFinalGoalPause(th, pause, running) {
		t.Fatal("a decided pause was settled again")
	}
	pause.Decision = nil
	finished := []swarm.PendingAgent{{AgentID: "worker-a", Generation: 4}}
	if rt.shouldSettleFinalGoalPause(th, pause, finished) || rt.shouldSettleFinalGoalPause(th, pause, []swarm.PendingAgent{{AgentID: "worker-a", Generation: 5, Running: true}}) {
		t.Fatal("finished or replaced work was treated as the stored running generation")
	}
	th.GoalAutoTurns--
	if rt.shouldSettleFinalGoalPause(th, pause, running) {
		t.Fatal("an earlier automatic turn settled its ordinary pause")
	}
}

func TestSettleFinalGoalPauseAppendsOnlyTheContinuedReceipt(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("settle final goal pause", "", "")
	if err != nil {
		t.Fatal(err)
	}
	th.Goal = "Verify the assigned state."
	th.GoalAutoTurns = e.cfg.Swarm.GoalAutoTurns()
	if err := e.store.UpdateThread(th.ID, map[string]any{"goal": th.Goal, "goal_auto_turns": th.GoalAutoTurns}); err != nil {
		t.Fatal(err)
	}
	turn := &store.Turn{ThreadID: th.ID}
	if err := e.store.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	rt := e.runtimeFor(th.ID)
	workers := []swarm.PendingAgent{{AgentID: "worker-a", Generation: 4, Running: true}}
	pause := &workerCollectionPause{Reason: "workers_uncollected", WaitID: "wait-final", Limit: 2, Extend: 40, Workers: workers, WorkerIDs: []string{"worker-a"}}
	body := `{"reason":"workers_uncollected","wait_id":"wait-final","limit":2,"extend_by":40,"worker_ids":["worker-a"],"workers":[{"agent_id":"worker-a","generation":4,"running":true}],"automatic_resume":false}`
	if err := e.store.AppendEvent(&store.Event{ThreadID: th.ID, TurnID: turn.ID, AgentID: swarm.DefaultManagerID, Kind: KindMaxIterations, Text: body}); err != nil {
		t.Fatal(err)
	}
	e.droppedTurns[turn.ID] = struct{}{}
	if err := rt.settleFinalGoalCollectionPause(turn, pause); err == nil || rt.userStopped {
		t.Fatalf("deleted owner was settled: %v stopped=%v", err, rt.userStopped)
	}
	delete(e.droppedTurns, turn.ID)
	stopped := &store.Turn{ThreadID: th.ID}
	if err := e.store.CreateTurn(stopped); err != nil {
		t.Fatal(err)
	}
	if err := e.store.AppendEvent(&store.Event{ThreadID: th.ID, TurnID: stopped.ID, AgentID: swarm.DefaultManagerID, Kind: KindMaxIterations, Text: body}); err != nil {
		t.Fatal(err)
	}
	if err := e.store.AppendEvent(&store.Event{ThreadID: th.ID, TurnID: stopped.ID, AgentID: swarm.DefaultManagerID, Kind: KindUserStopRequested, Text: "Stop requested by the user."}); err != nil {
		t.Fatal(err)
	}
	if err := rt.settleFinalGoalCollectionPause(stopped, pause); !errors.Is(err, context.Canceled) || !rt.userStopped {
		t.Fatalf("stop: %v stopped=%v", err, rt.userStopped)
	}
	rt.userStopped = false
	if err := rt.settleFinalGoalCollectionPause(turn, pause); err != nil {
		t.Fatal(err)
	}
	events, err := e.store.ListTurnEvents(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	continued := 0
	for _, event := range events {
		if event.Kind == KindModelRetry || event.Kind == KindWorkersCollectionResumed {
			t.Fatalf("settlement consumed the ordinary allowance: %s", event.Kind)
		}
		if event.Kind == KindMaxIterationsContinued {
			continued++
			if event.Text != finalGoalCollectionContinueText || event.AgentID != swarm.DefaultManagerID {
				t.Fatalf("continuation: %+v", event)
			}
		}
	}
	if continued != 1 {
		t.Fatalf("continuation receipts: %d", continued)
	}
	if err := rt.settleFinalGoalCollectionPause(turn, pause); err == nil {
		t.Fatal("a settled pause was continued again")
	}
}

func TestOpenFinalGoalPauseLeavesOrdinaryAndBrokenCards(t *testing.T) {
	e, _, turn, rt := newFinalGoalWaitTurn(t)
	reg := swarm.NewRegistry()
	t.Cleanup(reg.Close)
	pause := &workerCollectionPause{Reason: "workers_uncollected", WaitID: "wait-final", Limit: 2, Extend: 40, Workers: []swarm.PendingAgent{{AgentID: "worker-a", Generation: 1, Running: true}}, WorkerIDs: []string{"worker-a"}}
	messages := []adk.Message{runtimeUserMessage("keep this turn")}
	got, settled, err := rt.settleOpenFinalGoalPause(t.Context(), turn, reg, pause, messages)
	if err != nil || settled || len(got) != 1 || got[0].Content != messages[0].Content {
		t.Fatalf("ordinary card was settled: settled=%v err=%v messages=%d", settled, err, len(got))
	}
	if err := e.store.AppendEvent(&store.Event{ThreadID: turn.ThreadID, TurnID: turn.ID, AgentID: swarm.DefaultManagerID, Kind: KindMaxIterations, Text: "{"}); err != nil {
		t.Fatal(err)
	}
	release, started := holdGoalWaitWorker(t, reg)
	defer release()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not reach its model call")
	}
	live := reg.PendingAgents()
	if _, _, err := rt.settleOpenFinalGoalPause(t.Context(), turn, reg, pauseForPending(live), nil); err == nil {
		t.Fatal("a broken collection log was treated as authorization")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	fresh := &store.Turn{ThreadID: turn.ThreadID}
	if err := e.store.CreateTurn(fresh); err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(pauseForPending(live))
	if err != nil {
		t.Fatal(err)
	}
	if err := e.store.AppendEvent(&store.Event{ThreadID: fresh.ThreadID, TurnID: fresh.ID, AgentID: swarm.DefaultManagerID, Kind: KindMaxIterations, Text: string(body)}); err != nil {
		t.Fatal(err)
	}
	if _, settled, err := rt.settleOpenFinalGoalPause(ctx, fresh, reg, pauseForPending(live), nil); !errors.Is(err, context.Canceled) || settled {
		t.Fatalf("cancelled wait: settled=%v err=%v", settled, err)
	}
}

func newFinalGoalWaitTurn(t *testing.T) (*Engine, *store.Thread, *store.Turn, *runtime) {
	t.Helper()
	e := newTestEngine(t)
	th, err := e.CreateThread("final goal settlement", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.SetThreadGoal(th.ID, "Verify the assigned state."); err != nil {
		t.Fatal(err)
	}
	if err := e.store.UpdateThread(th.ID, map[string]any{"goal_auto_turns": e.cfg.Swarm.GoalAutoTurns()}); err != nil {
		t.Fatal(err)
	}
	turn := &store.Turn{ThreadID: th.ID}
	if err := e.store.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	return e, th, turn, e.runtimeFor(th.ID)
}

func pauseForPending(workers []swarm.PendingAgent) *workerCollectionPause {
	pause := &workerCollectionPause{Reason: "workers_uncollected", WaitID: "wait-open", Limit: 2, Extend: 40, Workers: append([]swarm.PendingAgent(nil), workers...)}
	for _, worker := range pause.Workers {
		pause.WorkerIDs = append(pause.WorkerIDs, worker.AgentID)
	}
	return pause
}

func holdGoalWaitWorker(t *testing.T, reg *swarm.Registry) (func(), <-chan struct{}) {
	t.Helper()
	release := make(chan struct{})
	rel := sync.OnceFunc(func() { close(release) })
	t.Cleanup(rel)
	started := make(chan struct{})
	reg.ModelBuilder = func(string, string) model.BaseChatModel {
		return &goalWaitModel{started: started, release: release}
	}
	if _, err := reg.Spawn(context.Background(), "verifier", "Inspect the assigned inputs.", reg.ModelBuilder); err != nil {
		t.Fatal(err)
	}
	return rel, started
}

type goalWaitModel struct {
	started chan struct{}
	release <-chan struct{}
	once    sync.Once
}

func (m *goalWaitModel) Generate(ctx context.Context, _ []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	m.once.Do(func() { close(m.started) })
	select {
	case <-m.release:
		return schema.AssistantMessage("Verified result from the running generation.", nil), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (m *goalWaitModel) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	msg, err := m.Generate(ctx, input, opts...)
	if err != nil {
		return nil, err
	}
	return schema.StreamReaderFromArray([]*schema.Message{msg}), nil
}
