package engine

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/schema"
)

const goalWaitPremature = "The current delegation is finished."
const goalWaitCollected = "The original worker results were collected."

// A final automatic goal turn keeps replacing one running generation. The
// ordinary one-wake budget must not turn the next running generation into a
// human collection card.
type goalWaitFixture struct {
	e         *Engine
	thread    *store.Thread
	turn      *store.Turn
	mode      string
	managers  atomic.Int32
	workers   atomic.Int32
	mu        sync.Mutex
	id        string
	yields    int
	collected bool
	entered   []chan struct{}
	release   []chan struct{}
	cancelled []chan struct{}
	released  []atomic.Bool
	relOnce   []sync.Once
	resumed   chan struct{}
}

func newGoalWaitFixture(t *testing.T, mode string) *goalWaitFixture {
	t.Helper()
	slots := 1
	if mode == "generations" || mode == "ordinary-progress" {
		slots = 2
	}
	f := &goalWaitFixture{mode: mode, resumed: make(chan struct{}), entered: make([]chan struct{}, slots), release: make([]chan struct{}, slots), cancelled: make([]chan struct{}, slots), released: make([]atomic.Bool, slots), relOnce: make([]sync.Once, slots)}
	for i := 0; i < slots; i++ {
		f.entered[i], f.release[i], f.cancelled[i] = make(chan struct{}), make(chan struct{}), make(chan struct{})
	}
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.URL.Path != "/chat/completions" {
			t.Error("goal wait fixture escaped keyless loopback")
		}
		var input ordinaryLifecycleInput
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Error(err)
			http.Error(w, "invalid fixture request", http.StatusBadRequest)
			return
		}
		if len(input.Messages) > 0 && input.Messages[0].Role == schema.System && input.Messages[0].Content == sessionMemoryPrompt() {
			writeContextFlowReply(w, input.Stream, map[string]any{"content": "The original worker lifecycle remains recorded in its source events."}, "stop")
			return
		}
		if len(input.Messages) > 0 && input.Messages[0].Role == schema.System && input.Messages[0].Content == scheduleAnswerPrompt {
			if input.Stream || len(input.Tools) != 0 || input.ToolChoice != "none" || len(input.Messages) != 2 {
				t.Error("schedule policy must remain separate, non-streaming and tool-free")
			}
			writeContextFlowReply(w, false, map[string]any{"content": `{"claims":[]}`}, "stop")
			return
		}
		manager := false
		for _, tool := range input.Tools {
			manager = manager || tool.Function.Name == "spawn_agent"
		}
		if !manager {
			f.serveWorker(t, w, r)
			return
		}
		f.readSpawnID(t, input.Messages)
		call := func(id, name string, args any) {
			payload, _ := json.Marshal(args)
			writeContextFlowReply(w, true, map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": id, "type": "function", "function": map[string]any{"name": name, "arguments": string(payload)}}}}, "tool_calls")
		}
		step := int(f.managers.Add(1))
		if strings.HasPrefix(mode, "background-") && step >= 2 {
			switch step {
			case 2, 3:
				f.waitEntered(t, r, 0)
				writeContextFlowReply(w, true, map[string]any{"content": "The delegated check is still pending."}, "stop")
			case 4:
				if !f.released[0].Load() && mode != "background-steer" {
					t.Error("manager polled before the worker finished")
				}
				if mode == "background-steer" {
					f.releaseWorker(0)
				}
				call("goal-wait", "wait_agents", map[string]any{"agent_ids": []string{f.workerID()}, "timeout_s": 30})
			case 5:
				f.noteCollected(t, input.Messages, f.result(0))
				call("background-confirm", ToolGoalProgress, json.RawMessage(goalProgressWithReceipt("goal-wait")))
			case 6:
				call("background-complete", ToolCompleteGoal, map[string]any{})
			default:
				writeContextFlowReply(w, true, map[string]any{"content": goalWaitCollected}, "stop")
			}
			return
		}
		if strings.HasPrefix(mode, "claim-") && step >= 2 {
			switch step {
			case 2:
				f.waitEntered(t, r, 0)
				if mode == "claim-finished" {
					f.releaseWorker(0)
					f.waitFinished(t)
				}
				call("claim-early-progress", ToolGoalProgress, json.RawMessage(goalProgressFixture))
			case 3:
				if !strings.Contains(scriptedToolReceipt(scheduleCompletionRequest{Messages: input.Messages}, "claim-early-progress"), "outstanding results") {
					t.Error("ready snapshot accepted before collection")
				}
				call("claim-close", ToolCompleteGoal, map[string]any{"summary": "First stage complete, delegated review still pending."})
			case 4:
				if !strings.Contains(scriptedToolReceipt(scheduleCompletionRequest{Messages: input.Messages}, "claim-close"), "wait_agents") {
					t.Error("worker-specific completion refusal did not reach manager")
				}
				p := f.pending()
				th, err := f.e.Store().GetThread(f.thread.ID)
				if err != nil || len(p) != 1 || p[0].Running != (mode == "claim-active") {
					t.Error("worker not in expected state", p, err)
				} else if th.GoalComplete {
					t.Error("manager completed with outstanding work")
				}
				f.releaseWorker(0)
				call("claim-wait", "wait_agents", map[string]any{"agent_ids": []string{f.workerID()}, "timeout_s": 30})
			case 5:
				seen := false
				for _, msg := range input.Messages {
					if msg.Role == schema.Tool && msg.ToolCallID == "claim-wait" && strings.Contains(msg.Content, f.result(0)) {
						seen = true
					}
				}
				if !seen || len(f.pending()) != 0 {
					t.Error("missing actual final worker result")
				}
				call("after-collect-progress", ToolGoalProgress, json.RawMessage(goalProgressWithReceipt("claim-wait")))
			case 6:
				call("after-wait", ToolCompleteGoal, map[string]any{"summary": "The entire result was collected."})
			default:
				writeContextFlowReply(w, input.Stream, map[string]any{"content": "Result collected."}, "stop")
			}
			return
		}
		switch step {
		case 1:
			call("goal-spawn", "spawn_agent", map[string]any{"role": "verifier", "task": "Inspect the assigned inputs and report the verified result."})
		case 2:
			f.waitEntered(t, r, 0)
			if mode == "ordinary-progress" {
				f.releaseWorker(0)
				call("progress-collect", "wait_agents", map[string]any{"agent_ids": []string{f.workerID()}, "timeout_s": 30})
				return
			}
			if mode == "finished" {
				f.releaseWorker(0)
				f.waitFinished(t)
			}
			f.writePremature(w)
		case 3:
			if mode == "finished" {
				f.writePremature(w)
				return
			}
			if mode == "restart" {
				call("goal-wait", "wait_agents", map[string]any{"agent_ids": []string{f.workerID()}, "timeout_s": 30})
				return
			}
			if mode == "interrupt" {
				t.Errorf("interrupt during the running wait started another manager request")
				f.writePremature(w)
				return
			}
			call("goal-resume", "resume_agent", map[string]any{"agent_id": f.workerID(), "task": "Continue the assigned inspection and report the verified result."})
		case 4:
			if mode == "restart" {
				f.noteCollected(t, input.Messages, f.result(0))
				writeContextFlowReply(w, true, map[string]any{"content": goalWaitCollected}, "stop")
				return
			}
			if mode == "ordinary-progress" {
				f.waitEntered(t, r, 1)
				writeContextFlowReply(w, true, map[string]any{"content": ordinaryProgressText}, "stop")
				return
			}
			if mode != "generations" {
				t.Errorf("unexpected manager request %d in %s", step, mode)
				f.writePremature(w)
				return
			}
			f.waitEntered(t, r, 1)
			f.writePremature(w)
		case 5:
			if mode != "generations" && mode != "ordinary-progress" {
				t.Errorf("unexpected manager request %d in %s", step, mode)
				f.writePremature(w)
				return
			}
			call("goal-wait", "wait_agents", map[string]any{"agent_ids": []string{f.workerID()}, "timeout_s": 30})
		case 6:
			f.noteCollected(t, input.Messages, f.result(1))
			writeContextFlowReply(w, true, map[string]any{"content": goalWaitCollected}, "stop")
		default:
			t.Errorf("unexpected manager request %d in %s", step, mode)
			f.writePremature(w)
		}
	}))
	t.Cleanup(endpoint.Close)
	f.e = newTestEngine(t)
	f.e.cfg.Swarm.AutoTitle = false
	f.e.cfg.Swarm.Graph = false
	f.e.cfg.Swarm.ComposerPredictions = false
	f.e.cfg.Memory.Enabled, f.e.cfg.Memory.AutoReview = false, false
	f.e.cfg.Models.Providers[0].BaseURL, f.e.cfg.Models.Providers[0].APIKey = endpoint.URL, ""
	f.e.cfg.Models.Providers[0].Model = "offline-goal-worker-wait"
	f.e.pool = provider.New(f.e.cfg)
	var err error
	f.thread, err = f.e.CreateThread("final goal worker wait", "", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = f.e.Interrupt(f.thread.ID)
		for i := range f.release {
			f.releaseWorker(i)
		}
	})
	return f
}

func (f *goalWaitFixture) serveWorker(t *testing.T, w http.ResponseWriter, r *http.Request) {
	t.Helper()
	i := int(f.workers.Add(1)) - 1
	if f.mode == "restart" && i == 1 {
		f.blockWorker(w, r, 0, f.resumed, f.result(0))
		return
	}
	if f.mode == "ordinary-progress" && i == 2 {
		f.blockWorker(w, r, 1, f.resumed, f.result(1))
		return
	}
	slots := len(f.entered)
	if i < 0 || i >= slots {
		t.Errorf("unexpected worker request %d", i+1)
		http.Error(w, "unexpected worker", http.StatusBadRequest)
		return
	}
	f.blockWorker(w, r, i, f.entered[i], f.result(i))
}

func (f *goalWaitFixture) blockWorker(w http.ResponseWriter, r *http.Request, slot int, started chan struct{}, result string) {
	w.Header().Set("Content-Type", "text/event-stream")
	_, _ = fmt.Fprint(w, "data: {\"id\":\"goal-worker\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"reasoning_content\":\"Inspecting the assigned inputs.\"},\"finish_reason\":null}]}\n\n")
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
	if started != nil {
		select {
		case <-started:
		default:
			close(started)
		}
	}
	select {
	case <-f.release[slot]:
		writeContextFlowReply(w, true, map[string]any{"content": result}, "stop")
	case <-r.Context().Done():
		if slot < len(f.cancelled) && !f.released[slot].Load() {
			select {
			case <-f.cancelled[slot]:
			default:
				close(f.cancelled[slot])
			}
		}
	}
}

func (f *goalWaitFixture) waitEntered(t *testing.T, r *http.Request, slot int) {
	t.Helper()
	select {
	case <-f.entered[slot]:
	case <-r.Context().Done():
	case <-time.After(5 * time.Second):
		t.Errorf("worker %d did not reach its model request", slot+1)
	}
}

func (f *goalWaitFixture) waitFinished(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		pending := f.pending()
		if len(pending) == 1 && !pending[0].Running && pending[0].Generation > 0 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Errorf("finished worker was still running: %+v", f.pending())
}

func (f *goalWaitFixture) writePremature(w http.ResponseWriter) {
	writeContextFlowReply(w, true, map[string]any{"content": goalWaitPremature}, "stop")
	f.mu.Lock()
	f.yields++
	f.mu.Unlock()
}

func (f *goalWaitFixture) noteCollected(t *testing.T, messages []*schema.Message, result string) {
	t.Helper()
	for _, message := range messages {
		if message.Role == schema.Tool && message.ToolCallID == "goal-wait" && strings.Contains(message.Content, result) {
			f.mu.Lock()
			f.collected = true
			f.mu.Unlock()
			return
		}
	}
	t.Error("wait receipt omitted the running generation's result")
}

func (f *goalWaitFixture) readSpawnID(t *testing.T, messages []*schema.Message) {
	t.Helper()
	for _, message := range messages {
		if message.Role != schema.Tool || message.ToolCallID != "goal-spawn" {
			continue
		}
		var receipt struct {
			AgentID string `json:"agent_id"`
		}
		if json.Unmarshal([]byte(message.Content), &receipt) != nil || receipt.AgentID == "" {
			t.Error("spawn did not return the actual worker identity")
			return
		}
		f.mu.Lock()
		f.id = receipt.AgentID
		f.mu.Unlock()
	}
}

func (f *goalWaitFixture) workerID() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.id
}

func (f *goalWaitFixture) result(slot int) string {
	if slot == 0 {
		return "Verified result from the first running generation."
	}
	return "Verified result from the resumed generation."
}

func (f *goalWaitFixture) releaseWorker(slot int) {
	if slot < 0 || slot >= len(f.relOnce) {
		return
	}
	f.relOnce[slot].Do(func() {
		f.released[slot].Store(true)
		close(f.release[slot])
	})
}

func (f *goalWaitFixture) start(t *testing.T) {
	t.Helper()
	if err := f.e.SetThreadGoal(f.thread.ID, "Verify the assigned state."); err != nil {
		t.Fatal(err)
	}
	if err := f.e.store.UpdateThread(f.thread.ID, map[string]any{"goal_auto_turns": f.e.cfg.Swarm.GoalAutoTurns()}); err != nil {
		t.Fatal(err)
	}
	var err error
	f.turn, err = f.e.StartTurnInput(f.thread.ID, UserInput{Text: GoalContinueText(), ContinueGoal: true})
	if err != nil {
		t.Fatal(err)
	}
}

func (f *goalWaitFixture) pending() []swarm.PendingAgent {
	rt := f.e.runtimeFor(f.thread.ID)
	rt.mu.Lock()
	reg := rt.reg
	rt.mu.Unlock()
	if reg == nil {
		return nil
	}
	return reg.PendingAgents()
}

func (f *goalWaitFixture) awaitManagers(t *testing.T, n int32) {
	t.Helper()
	ordinaryEventually(t, func() bool { return f.managers.Load() >= n }, fmt.Sprintf("manager did not reach request %d", n))
}

func (f *goalWaitFixture) awaitYields(t *testing.T, n int) {
	t.Helper()
	ordinaryEventually(t, func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.yields >= n
	}, "premature completion was not delivered")
}

func (f *goalWaitFixture) remainQuiet(t *testing.T, managers int32) {
	t.Helper()
	baseline := f.collectionCounts(t)
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if got := f.managers.Load(); got != managers {
			t.Fatalf("manager advanced from %d to %d while a known generation was still running", managers, got)
		}
		if f.e.Status(f.thread.ID).AwaitingContinue {
			t.Fatal("running generation opened a human collection card")
		}
		for kind, n := range f.collectionCounts(t) {
			if n > baseline[kind] {
				t.Fatalf("running generation recorded %s", kind)
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (f *goalWaitFixture) collectionCounts(t *testing.T) map[string]int {
	t.Helper()
	events, err := f.e.store.ListTurnEvents(f.turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, event := range events {
		if !isManagerAgent(event.AgentID) {
			continue
		}
		switch event.Kind {
		case KindMaxIterations:
			var pause workerCollectionPause
			if json.Unmarshal([]byte(event.Text), &pause) == nil && pause.Reason == "workers_uncollected" {
				counts[event.Kind]++
			}
		case KindWorkersCollectionResumed:
			counts[event.Kind]++
		case KindModelRetry:
			var body struct{ Reason string }
			if json.Unmarshal([]byte(event.Text), &body) == nil && body.Reason == "workers_uncollected" {
				counts[event.Kind]++
			}
		}
	}
	return counts
}

func (f *goalWaitFixture) collectionEvent(t *testing.T) string {
	t.Helper()
	events, err := f.e.store.ListTurnEvents(f.turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if !isManagerAgent(event.AgentID) {
			continue
		}
		switch event.Kind {
		case KindMaxIterations, KindWorkersCollectionResumed:
			return event.Kind
		case KindModelRetry:
			var body struct{ Reason string }
			if json.Unmarshal([]byte(event.Text), &body) == nil && body.Reason == "workers_uncollected" {
				return event.Kind
			}
		}
	}
	return ""
}

func (f *goalWaitFixture) assertWithheld(t *testing.T) {
	t.Helper()
	events, err := f.e.store.ListTurnEvents(f.turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if strings.Contains(event.Text, goalWaitPremature) {
			t.Fatalf("uncollected completion escaped its turn: kind=%s", event.Kind)
		}
	}
	if strings.Contains(replayDump(t, f.e, f.thread.ID), goalWaitPremature) {
		t.Fatal("uncollected completion reached assistant replay")
	}
}

func TestFinalGoalRunningGenerationsDoNotOpenAHumanCollectionCard(t *testing.T) {
	f := newGoalWaitFixture(t, "generations")
	f.start(t)
	f.awaitManagers(t, 2)
	f.awaitYields(t, 1)
	first := f.pending()
	if len(first) != 1 || !first[0].Running || first[0].Generation <= 0 {
		t.Fatalf("first generation was not running: %+v", first)
	}
	f.remainQuiet(t, 2)
	f.releaseWorker(0)
	f.awaitManagers(t, 4)
	f.awaitYields(t, 2)
	second := f.pending()
	if len(second) != 1 || second[0].AgentID != first[0].AgentID || !second[0].Running || second[0].Generation <= first[0].Generation {
		t.Fatalf("resumed generation was not running: first=%+v second=%+v", first, second)
	}
	f.remainQuiet(t, 4)
	f.releaseWorker(1)
	got := waitForTurn(t, f.e, f.turn.ID)
	if got.Status != store.TurnDone || got.Final != goalWaitCollected {
		t.Fatalf("turn: %+v", got)
	}
	f.mu.Lock()
	collected := f.collected
	f.mu.Unlock()
	if !collected {
		t.Fatal("manager did not receive the resumed generation's result")
	}
	if kind := f.collectionEvent(t); kind != "" {
		t.Fatalf("repeatable running wait recorded %s", kind)
	}
	f.assertWithheld(t)
}

func TestFinalGoalCollectionWaitStopsWhenTheTurnIsInterrupted(t *testing.T) {
	f := newGoalWaitFixture(t, "interrupt")
	f.start(t)
	f.awaitManagers(t, 2)
	f.awaitYields(t, 1)
	f.remainQuiet(t, 2)
	if err := f.e.Interrupt(f.thread.ID); err != nil {
		t.Fatal(err)
	}
	got := waitForTurn(t, f.e, f.turn.ID)
	if got.Status != store.TurnCancelled || f.e.Status(f.thread.ID).AwaitingContinue || got.Final == goalWaitPremature {
		t.Fatalf("interrupt during the running wait: %+v awaiting=%v", got, f.e.Status(f.thread.ID).AwaitingContinue)
	}
	f.assertWithheld(t)
}

func TestFinalGoalFinishedWorkersStillPauseForAHuman(t *testing.T) {
	f := newGoalWaitFixture(t, "finished")
	f.start(t)
	ordinaryEventually(t, func() bool { return f.e.Status(f.thread.ID).AwaitingContinue }, "finished debt did not pause for a human")
	deadline := time.Now().Add(300 * time.Millisecond)
	for time.Now().Before(deadline) {
		if f.managers.Load() != 3 || !f.e.Status(f.thread.ID).AwaitingContinue {
			t.Fatalf("finished debt resumed itself: managers=%d awaiting=%v", f.managers.Load(), f.e.Status(f.thread.ID).AwaitingContinue)
		}
		time.Sleep(10 * time.Millisecond)
	}
	events, err := f.e.store.ListTurnEvents(f.turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	retries, pauses, resumes := 0, 0, 0
	automatic := false
	for _, event := range events {
		if !isManagerAgent(event.AgentID) {
			continue
		}
		switch event.Kind {
		case KindModelRetry:
			var body struct{ Reason string }
			if json.Unmarshal([]byte(event.Text), &body) == nil && body.Reason == "workers_uncollected" {
				retries++
			}
		case KindMaxIterations:
			var pause workerCollectionPause
			if json.Unmarshal([]byte(event.Text), &pause) == nil && pause.Reason == "workers_uncollected" {
				pauses++
				automatic = pause.AutomaticResume
			}
		case KindWorkersCollectionResumed:
			resumes++
		}
	}
	turn, _ := f.e.store.GetTurn(f.turn.ID)
	if turn == nil || turn.Status != store.TurnRunning || retries != 1 || pauses != 1 || automatic || resumes != 0 {
		t.Fatalf("finished debt changed the ordinary human pause: turn=%+v retries=%d pauses=%d automatic=%v resumes=%d", turn, retries, pauses, automatic, resumes)
	}
	f.assertWithheld(t)
}

func TestFinalGoalHumanPauseSettlesOnRestartWhileTheWorkerIsRunning(t *testing.T) {
	f := newGoalWaitFixture(t, "restart")
	f.start(t)
	f.awaitManagers(t, 2)
	f.awaitYields(t, 1)
	f.remainQuiet(t, 2)
	pending := f.pending()
	if len(pending) != 1 || !pending[0].Running || pending[0].Generation <= 0 {
		t.Fatalf("restart fixture lost the running generation: %+v", pending)
	}
	pause := workerCollectionPause{Reason: "workers_uncollected", WaitID: "wait-final", Limit: 2, Extend: 40, Workers: pending, AutomaticResume: false}
	for _, worker := range pending {
		pause.WorkerIDs = append(pause.WorkerIDs, worker.AgentID)
	}
	body, err := json.Marshal(pause)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.e.store.AppendEvent(&store.Event{ThreadID: f.thread.ID, TurnID: f.turn.ID, AgentID: swarm.DefaultManagerID, Kind: KindMaxIterations, Text: string(body)}); err != nil {
		t.Fatal(err)
	}
	next := coldRestartReplayEngine(t, f.e)
	f.e = next
	if restored, err := next.ResumeOrphanedTurns(); err != nil || restored != 1 {
		t.Fatalf("resume=%d %v", restored, err)
	}
	ordinaryAwait(t, f.resumed, "replacement did not reach the worker's actual HTTP adapter")
	f.remainQuiet(t, 2)
	continued := 0
	events, err := next.store.ListTurnEvents(f.turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.Kind == KindMaxIterationsContinued && isManagerAgent(event.AgentID) {
			continued++
		}
	}
	if continued != 1 || next.Status(f.thread.ID).AwaitingContinue {
		t.Fatalf("stored running pause stayed on the human card: continued=%d awaiting=%v", continued, next.Status(f.thread.ID).AwaitingContinue)
	}
	f.releaseWorker(0)
	got := waitForTurn(t, next, f.turn.ID)
	if got.Status != store.TurnDone || got.Final != goalWaitCollected || ordinaryCorrectionCount(t, next, f.turn.ID) != 0 {
		t.Fatalf("settled pause did not collect the original generation: %+v corrections=%d", got, ordinaryCorrectionCount(t, next, f.turn.ID))
	}
	f.assertWithheld(t)
}
func TestGoalOnlyClosesAfterTheManagerCollectsItsLastWorker(t *testing.T) {
	for _, mode := range []string{"claim-active", "claim-finished"} {
		t.Run(mode, func(t *testing.T) {
			f := newGoalWaitFixture(t, mode)
			f.e.cfg.Swarm.GoalMaxAutoTurns = 1
			tr, err := f.e.StartTurn(f.thread.ID, "/goal Collect the delegated result and deliver the entire review.")
			if err != nil {
				t.Fatal(err)
			}
			waitForTurn(t, f.e, tr.ID)
			evs, err := f.e.Store().ListTurnEvents(tr.ID)
			if err != nil {
				t.Fatal(err)
			}
			var closed, finished, wait, marks int
			var before, after *bool
			for _, ev := range evs {
				switch {
				case ev.Kind == "tool_result" && (ev.ToolCallID == "claim-close" || ev.ToolCallID == "after-wait"):
					var result struct{ OK bool }
					if json.Unmarshal([]byte(ev.Text), &result) != nil {
						t.Fatal("invalid receipt")
					}
					if ev.ToolCallID == "claim-close" {
						before = &result.OK
					} else {
						after = &result.OK
					}
				case ev.Kind == KindGoalComplete:
					closed = int(ev.Seq)
					marks++
				case ev.Kind == "finished":
					finished = int(ev.Seq)
				case ev.Kind == "tool_result" && ev.ToolCallID == "claim-wait":
					wait = int(ev.Seq)
				}
			}
			th, err := f.e.Store().GetThread(f.thread.ID)
			if err != nil || !th.GoalComplete || before == nil || after == nil || !*after || marks != 1 || finished == 0 || wait == 0 {
				t.Fatalf("missing worker or completion receipt %v %v %v %d %d %d", err, before, after, marks, finished, wait)
			}
			if *before || closed <= wait {
				t.Errorf("closed before collection: accepted=%t completion=%d finished=%d collection=%d", *before, closed, finished, wait)
			}
		})
	}
}

func TestEmptyGoalContinuationWaitsForAWorkerOrSteerWithoutPolling(t *testing.T) {
	for _, mode := range []string{"background-result", "background-steer", "background-stop"} {
		t.Run(mode, func(t *testing.T) {
			f := newGoalWaitFixture(t, mode)
			f.e.cfg.Swarm.GoalMaxAutoTurns = 5
			if _, err := f.e.StartTurn(f.thread.ID, "/goal Collect every delegated result."); err != nil {
				t.Fatal(err)
			}
			f.awaitManagers(t, 3)
			ordinaryEventually(t, func() bool {
				ts, _ := f.e.store.ListTurns(f.thread.ID)
				state, _ := f.e.store.GetThread(f.thread.ID)
				return (len(ts) == 3 && f.e.Status(f.thread.ID).Running && len(f.pending()) == 1) || state.GoalIdle
			}, "goal did not enter a continuation wait")
			state, _ := f.e.store.GetThread(f.thread.ID)
			if state.GoalIdle {
				t.Fatal("the live worker was mistaken for inactivity")
			}
			select {
			case <-f.cancelled[0]:
				t.Fatal("lost the original worker")
			case <-time.After(150 * time.Millisecond):
			}
			if f.managers.Load() != 3 {
				t.Fatal("manager polled despite a live worker")
			}
			switch mode {
			case "background-stop":
				if err := f.e.Interrupt(f.thread.ID); err != nil {
					t.Fatal(err)
				}
				waitForRecordedGoalCap(t, f.e, f.thread.ID)
				await := f.cancelled[0]
				select {
				case <-await:
				case <-time.After(3 * time.Second):
					t.Fatal("stop left worker alive")
				}
				if f.managers.Load() != 3 || hasKind(t, f.e, f.thread.ID, KindGoalComplete) {
					t.Fatal("stop admitted another manager")
				}
				return
			case "background-steer":
				if err := f.e.Steer(f.thread.ID, "Review the remaining results now."); err != nil {
					t.Fatal(err)
				}
			default:
				f.releaseWorker(0)
			}
			f.awaitManagers(t, 7)
			waitSettled(t, f.e, f.thread.ID)
			current, err := f.e.store.GetThread(f.thread.ID)
			if err != nil || !current.GoalComplete || current.GoalIdle || current.GoalBlocked || f.workers.Load() != 1 {
				t.Fatalf("bad completion: %+v %v", current, err)
			}
		})
	}
}
