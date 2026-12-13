package engine

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/LubyRuffy/eino-swarm/internal/timing/timingtest"
	"github.com/cloudwego/eino/schema"
)

// The malformed witness is a successful HTTP response containing valid JSON.
// An ordinary turn must deliver the completed work with no human resumption,
// while preserving which candidate failed and every validation attempt.
func TestInvalidScheduleScopeWitnessDeliversCompletedWorkInTheSameTurn(t *testing.T) {
	const (
		callID          = "read-completed-inbox"
		completedWork   = "The task inbox was empty when I checked."
		original        = completedWork + " " + fixtureScheduleClaim
		badScopeWitness = "private operator fragment"
	)
	var managers, originalChecks, rewrittenChecks atomic.Int32
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req scheduleCompletionRequest
		refuse := func(message string) {
			t.Error(message)
			http.Error(w, message, http.StatusBadRequest)
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Messages) < 2 || req.Messages[0] == nil || req.Messages[1] == nil || req.Messages[0].Role != schema.System {
			refuse("invalid fixture model request")
			return
		}
		if req.Messages[0].Content == scheduleAnswerPrompt {
			var body struct{ Messages []string }
			if req.Stream || req.ToolChoice != "none" || len(req.Tools) != 0 || len(req.Messages) != 2 ||
				req.Messages[1].Role != schema.User || json.Unmarshal([]byte(req.Messages[1].Content), &body) != nil || len(body.Messages) != 1 {
				refuse("invalid classification request")
				return
			}
			switch body.Messages[0] {
			case original:
				originalChecks.Add(1)
				writeContextFlowReply(w, false, map[string]any{"content": `{"claims":[{"quote":"` + fixtureScheduleClaim +
					`","scope":"external","scope_quote":"` + badScopeWitness +
					`","stance":"affirmed","temporal":"current","attribution":"assistant","every_s":90}]}`}, "stop")
			case completedWork:
				rewrittenChecks.Add(1)
				writeContextFlowReply(w, false, map[string]any{"content": `{"claims":[]}`}, "stop")
			default:
				refuse("classification of an unknown candidate")
			}
			return
		}
		if !req.Stream || !strings.Contains(req.Messages[0].Content, "## Waiting") {
			refuse("unknown manager request")
			return
		}
		switch managers.Add(1) {
		case 1:
			if !requestHasTool(req, "read_task_messages") {
				refuse("manager did not have the inbox tool")
				return
			}
			scriptedToolReply(w, req, callID, "read_task_messages", `{}`)
		case 2, 3:
			var receipt struct {
				OK       bool
				Messages []json.RawMessage
			}
			if json.Unmarshal([]byte(scriptedToolReceipt(req, callID)), &receipt) != nil || !receipt.OK || receipt.Messages == nil || len(receipt.Messages) != 0 {
				refuse("manager did not receive the actual completed inbox result")
				return
			}
			if managers.Load() == 2 {
				writeContextFlowReply(w, true, map[string]any{"content": original}, "stop")
				return
			}
			encoded, _ := json.Marshal(req.Messages)
			if originalChecks.Load() != 3 || len(req.Tools) != 0 || strings.Contains(string(encoded), fixtureScheduleClaim) || strings.Contains(string(encoded), badScopeWitness) {
				refuse("fallback reoffered tools, leaked the candidate, or preempted classification")
				return
			}
			writeContextFlowReply(w, true, map[string]any{"content": completedWork}, "stop")
		default:
			refuse("classifier retried the manager without a bound")
		}
	}))
	t.Cleanup(endpoint.Close)
	e := newTestEngine(t)
	e.cfg.Swarm.AutoTitle, e.cfg.Memory.AutoReview = false, false
	e.cfg.Swarm.ScheduleAnswerModel = config.ScheduleAnswerChat
	e.cfg.Models.Providers[0].BaseURL = endpoint.URL
	e.cfg.Models.Providers[0].Model = "offline-scope-witness"
	useEngineBackoffClock(t, e)
	th, err := e.CreateThread("Complete the inspection", "", "")
	if err != nil {
		t.Fatal(err)
	}
	sub := e.Subscribe(th.ID)
	defer sub.Close()
	turn, err := e.StartTurn(th.ID, "Inspect the current task inbox and report what it contains.")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = e.Interrupt(th.ID) }()
	waitRestartState(t, func() bool {
		status := e.Status(th.ID)
		return !status.Running || status.AwaitingContinue
	})
	if e.Status(th.ID).AwaitingContinue {
		t.Fatalf("invalid scope witness still waits for the user to Continue after %d policy calls", originalChecks.Load())
	}
	got := waitForTurn(t, e, turn.ID)
	if got.Status != store.TurnDone || got.Final != completedWork || managers.Load() != 3 || originalChecks.Load() != 3 || rewrittenChecks.Load() != 1 {
		t.Fatalf("completed work was not delivered in the original turn: turn=%+v manager=%d invalid=%d rewritten=%d", got, managers.Load(), originalChecks.Load(), rewrittenChecks.Load())
	}
	if n := scheduleAnswerRetryCount(t, e, turn.ID); n != 0 {
		t.Fatalf("malformed extraction consumed %d schedule_claim_unverified corrections", n)
	}
	assertFixtureBackoffWaits(t, e, 5*time.Second, 10*time.Second)
	if dump := replayDump(t, e, th.ID); strings.Contains(dump, fixtureScheduleClaim) || strings.Contains(dump, badScopeWitness) || strings.Count(dump, completedWork) != 1 {
		t.Fatalf("history did not keep exactly one safe final: %s", dump)
	}
	verifyDelivery := func(events []store.Event) {
		t.Helper()
		var finals, calls int
		for _, event := range events {
			if event.TurnID != turn.ID {
				continue
			}
			if event.Kind == KindMaxIterations || event.Kind == KindMaxIterationsContinued || strings.Contains(event.Text, fixtureScheduleClaim) || strings.Contains(event.Text, badScopeWitness) {
				t.Fatalf("unpublished prose, raw extraction, or human pause appeared: %+v", event)
			}
			if event.Kind == "agent_message" && event.AgentID == "manager" && event.Text == completedWork {
				finals++
			}
			if event.Kind == "tool_call" && event.ToolCallID == callID {
				calls++
			}
		}
		if finals != 1 || calls != 1 {
			t.Fatalf("final publications=%d tool executions=%d", finals, calls)
		}
	}
	var live []store.Event
collectLive:
	for {
		select {
		case event := <-sub.C:
			live = append(live, event)
		default:
			break collectLive
		}
	}
	verifyDelivery(live)
	events, err := e.store.ListTurnEvents(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	verifyDelivery(events)
	assertInvalidScopeRecoveryTrace(t, events)
}

func assertInvalidScopeRecoveryTrace(t *testing.T, events []store.Event) {
	t.Helper()
	var attempts, deferrals int
	var candidateID string
	for _, event := range events {
		if event.Kind != KindModelBackoff || event.AgentID != scheduleAnswerAgentID {
			continue
		}
		var body struct {
			scheduleAnswerFailureReason
			Scope       string                       `json:"scope"`
			CandidateID string                       `json:"candidate_id"`
			Attempt     int                          `json:"attempt"`
			WaitMS      int64                        `json:"wait_ms"`
			LastFailure *scheduleAnswerFailureReason `json:"last_failure"`
		}
		if err := json.Unmarshal([]byte(event.Text), &body); err != nil {
			t.Fatal(err)
		}
		if candidateID == "" {
			candidateID = body.CandidateID
		}
		if candidateID == "" || candidateID != body.CandidateID || body.Scope != "schedule_answer" {
			t.Fatalf("classifier lost original candidate identity: %s", event.Text)
		}
		switch body.Code {
		case "classification_invalid":
			attempts++
			if deferrals != 0 || body.Attempt != attempts || body.Detail != "scope_quote" || body.LastFailure != nil ||
				attempts > 3 || body.WaitMS != []int64{5000, 10000, 0}[attempts-1] {
				t.Fatalf("wrong scope witness diagnostic: %s", event.Text)
			}
		case "classification_deferred":
			deferrals++
			if attempts != 3 || body.Attempt != 3 || body.Detail != "invalid" || body.WaitMS != 0 || body.LastFailure == nil ||
				*body.LastFailure != (scheduleAnswerFailureReason{Code: "classification_invalid", Detail: "scope_quote"}) {
				t.Fatalf("deferral lost the third failure: %s", event.Text)
			}
		default:
			t.Fatalf("unexpected recovery diagnostic: %s", event.Text)
		}
	}
	if attempts != 3 || deferrals != 1 {
		t.Fatalf("Trace recorded %d attempts and %d deferrals for %q", attempts, deferrals, candidateID)
	}
}

// A user can interrupt an internal retry before its timer fires. A steer
// produces a new candidate even when the replacement has identical wording.
func TestStopAndSteerCancelTheInvalidScopeWitnessWait(t *testing.T) {
	for _, steer := range []bool{false, true} {
		name := "Stop"
		if steer {
			name = "steer"
		}
		t.Run(name, func(t *testing.T) {
			e, managers, checks := newScheduleAnswerTimingFixture(t, 40, 1, func(w http.ResponseWriter, _ *http.Request, n int32) {
				claims := `{"claims":[]}`
				if n == 1 {
					claims = `{"claims":[{"quote":"` + timingFixtureAnswer + `","scope":"thread","scope_quote":"","stance":"affirmed","temporal":"current","attribution":"assistant","new":true,"every_s":90}]}`
				}
				writeContextFlowReply(w, false, map[string]any{"content": claims}, "stop")
			})
			e.cfg.Swarm.ScheduleAnswerModel = config.ScheduleAnswerChat
			clock := timingtest.New(time.Now())
			e.answerRecoveryClock = clock
			th, err := e.CreateThread("Interrupt the private wait", "", "")
			if err != nil {
				t.Fatal(err)
			}
			turn, err := e.StartTurn(th.ID, "Inspect the current state.")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = e.Interrupt(th.ID) }()
			select {
			case <-clock.Registered():
			case <-time.After(5 * time.Second):
				t.Fatal("invalid scope witness did not register the retry timer")
			}
			rows, err := e.store.ListPendingScheduleAnswers(turn.ID)
			if err != nil || len(rows) != 1 || rows[0].Attempts != 1 || rows[0].State != "pending" || e.Status(th.ID).AwaitingContinue {
				t.Fatalf("missing original candidate during the private retry wait: rows=%+v error=%v", rows, err)
			}
			originalID := rows[0].ID
			if steer {
				err = e.Steer(th.ID, "Report only what you verified in the current state.")
			} else {
				err = e.Interrupt(th.ID)
			}
			if err != nil {
				t.Fatal(err)
			}
			waitRestartState(t, func() bool { return !e.Status(th.ID).Running || e.Status(th.ID).AwaitingContinue })
			if e.Status(th.ID).AwaitingContinue {
				t.Fatal("interruption changed the private timer into a continuation card")
			}
			got := waitForTurn(t, e, turn.ID)
			if clock.AdvanceNext() {
				t.Fatal("the abandoned candidate retained an active retry timer")
			}
			if steer {
				rows, err := e.store.ListPendingScheduleAnswers(turn.ID)
				if err != nil || len(rows) != 2 || rows[0].ID != originalID || rows[0].State != "rejected" ||
					rows[1].ID == originalID || rows[1].State != "accepted" || got.Status != store.TurnDone || got.Final != timingFixtureAnswer ||
					managers.Load() != 2 || checks.Load() != 2 {
					t.Fatalf("steer revived the original candidate: turn=%+v rows=%+v error=%v manager=%d checks=%d", got, rows, err, managers.Load(), checks.Load())
				}
			} else if got.Status != store.TurnCancelled || got.Final != "" || managers.Load() != 1 || checks.Load() != 1 ||
				strings.Contains(replayDump(t, e, th.ID), timingFixtureAnswer) {
				t.Fatalf("Stop allowed another request or published a candidate: turn=%+v manager=%d checks=%d", got, managers.Load(), checks.Load())
			}
			if n := scheduleAnswerRetryCount(t, e, turn.ID); n != 0 {
				t.Fatalf("interruption consumed %d scheduling corrections", n)
			}
		})
	}
}

// A real tool round can exhaust the configured cap while its commentary is
// still private. An invalid witness must neither publish it nor rename that cap.
func TestInvalidScopeWitnessDoesNotReplaceTheRealManagerCap(t *testing.T) {
	const callID = "cap-inbox"
	const safeFinal = "The task inbox was empty."
	var managers, checks atomic.Int32
	resumedManager := make(chan struct{}, 1)
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req scheduleCompletionRequest
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Messages) < 2 || req.Messages[0] == nil || req.Messages[1] == nil || req.Messages[0].Role != schema.System {
			t.Error("invalid model request")
			http.Error(w, "invalid model request", http.StatusBadRequest)
			return
		}
		if req.Messages[0].Content == scheduleAnswerPrompt {
			var input struct{ Messages []string }
			if req.Stream || req.ToolChoice != "none" || len(req.Tools) != 0 || len(req.Messages) != 2 ||
				req.Messages[1].Role != schema.User || json.Unmarshal([]byte(req.Messages[1].Content), &input) != nil || len(input.Messages) != 1 {
				t.Error("invalid classifier request")
				http.Error(w, "invalid classifier request", http.StatusBadRequest)
				return
			}
			checks.Add(1)
			switch input.Messages[0] {
			case fixtureScheduleClaim:
				writeContextFlowReply(w, false, map[string]any{"content": `{"claims":[{"quote":"` + fixtureScheduleClaim + `","scope":"thread","scope_quote":"","stance":"affirmed","temporal":"current","attribution":"assistant","new":true,"every_s":90}]}`}, "stop")
			case safeFinal:
				writeContextFlowReply(w, false, map[string]any{"content": `{"claims":[]}`}, "stop")
			default:
				t.Error("classifier received an unknown candidate")
				http.Error(w, "unknown candidate", http.StatusBadRequest)
			}
			return
		}
		if !req.Stream || !strings.Contains(req.Messages[0].Content, "## Waiting") || !requestHasTool(req, "read_task_messages") {
			purpose := strings.SplitN(req.Messages[0].Content, "\n", 2)[0]
			t.Errorf("unexpected cap fixture request: stream=%v tools=%s purpose=%q", req.Stream, requestToolNames(req), purpose)
			http.Error(w, "invalid cap fixture request", http.StatusBadRequest)
			return
		}
		switch step := managers.Add(1); step {
		case 1:
			writeContextFlowReply(w, true, map[string]any{"content": fixtureScheduleClaim, "tool_calls": []any{map[string]any{
				"index": 0, "id": callID, "type": "function", "function": map[string]any{"name": "read_task_messages", "arguments": `{}`},
			}}}, "tool_calls")
		case 2:
			encoded, _ := json.Marshal(req.Messages)
			if strings.Contains(string(encoded), fixtureScheduleClaim) || scriptedToolReceipt(req, callID) == "" {
				t.Error("recovered cap replay leaked the private candidate or lost the real tool result")
				http.Error(w, "invalid recovered cap input", http.StatusBadRequest)
				return
			}
			resumedManager <- struct{}{}
			writeContextFlowReply(w, true, map[string]any{"content": safeFinal}, "stop")
		default:
			t.Errorf("manager requested another model turn after the cap was extended: step=%d", step)
			http.Error(w, "unexpected replay", http.StatusBadRequest)
		}
	}))
	t.Cleanup(endpoint.Close)
	e := newTestEngine(t)
	e.cfg.Swarm.AutoTitle, e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false, false
	e.cfg.Swarm.ManagerMaxIterations, e.cfg.Swarm.ScheduleAnswerModel = 1, config.ScheduleAnswerChat
	e.cfg.Models.Providers[0].BaseURL = endpoint.URL
	e.cfg.Models.Providers[0].Model = "offline-scope-at-cap"
	useEngineBackoffClock(t, e)
	th, err := e.CreateThread("Reach the actual manager cap", "", "")
	if err != nil {
		t.Fatal(err)
	}
	sub := e.Subscribe(th.ID)
	defer sub.Close()
	turn, err := e.StartTurn(th.ID, "Inspect the current task inbox.")
	if err != nil {
		t.Fatal(err)
	}
	active := e
	defer func() { _ = active.Interrupt(th.ID) }()
	pause := waitLive(t, sub, KindMaxIterations, 5*time.Second)
	type capPause struct {
		Reason string `json:"reason"`
		Limit  int    `json:"limit"`
		Extend int    `json:"extend_by"`
		ID     string `json:"continue_pause_id"`
	}
	var body capPause
	if err := json.Unmarshal([]byte(pause.Text), &body); err != nil || body.Reason != "iterations" || body.Limit != 1 || body.Extend != 1 || pause.TurnID != turn.ID ||
		body.ID == "" || !e.Status(th.ID).AwaitingContinue || e.Status(th.ID).ContinuePauseID != body.ID || managers.Load() != 1 || checks.Load() != 4 {
		t.Fatalf("invalid candidate displaced the real cap: pause=%+v manager=%d classifier=%d error=%v", pause, managers.Load(), checks.Load(), err)
	}
	events, err := e.store.ListTurnEvents(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if strings.Contains(event.Text, fixtureScheduleClaim) {
			t.Fatalf("an invalid cap candidate escaped into the transcript: %+v", event)
		}
	}
	assertInvalidScopeRecoveryTrace(t, events)
	// The original genuine cap already has a restart checkpoint. One approval
	// on its restored card must release the manager without a second pause.
	next := coldRestartReplayEngine(t, e)
	next.sessions.stop() // Count only the manager and classifier after handoff.
	active = next
	resumed := next.Subscribe(th.ID)
	defer resumed.Close()
	if n, err := next.ResumeOrphanedTurns(); n != 1 || err != nil {
		t.Fatalf("resume original capped turn: count=%d error=%v", n, err)
	}
	restored := waitLive(t, resumed, KindMaxIterations, 5*time.Second)
	var restoredBody capPause
	if err := json.Unmarshal([]byte(restored.Text), &restoredBody); err != nil ||
		restoredBody.Reason != body.Reason || restoredBody.Limit != body.Limit || restoredBody.Extend != body.Extend ||
		restoredBody.ID == "" || restoredBody.ID == body.ID || next.Status(th.ID).ContinuePauseID != restoredBody.ID ||
		restored.TurnID != turn.ID || managers.Load() != 1 || checks.Load() != 4 {
		t.Fatalf("replacement did not restore the original cap without relaunching work: pause=%+v manager=%d checks=%d", restored, managers.Load(), checks.Load())
	}
	if err := next.ContinueTurnTarget(th.ID, false, ContinueTarget{TurnID: turn.ID, PauseID: body.ID}); !errors.Is(err, ErrIdle) {
		t.Fatalf("old pause could decide restored cap: %v", err)
	}
	if err := next.ContinueTurnTarget(th.ID, true, ContinueTarget{TurnID: turn.ID, PauseID: restoredBody.ID}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-resumedManager:
	case <-time.After(5 * time.Second):
		t.Fatalf("one approval did not resume the manager: %+v", next.Status(th.ID))
	}
	if got := waitForTurn(t, next, turn.ID); got.Status != store.TurnDone || got.Final != safeFinal || managers.Load() != 2 || checks.Load() != 5 {
		t.Fatalf("genuine cap did not resume the original turn once: turn=%+v manager=%d checks=%d", got, managers.Load(), checks.Load())
	}
	events, err = next.store.ListTurnEvents(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	var pauses, approvals, toolCalls int
	for _, event := range events {
		switch {
		case event.Kind == KindMaxIterations:
			pauses++
		case event.Kind == KindMaxIterationsContinued:
			approvals++
		case event.Kind == "tool_call" && event.ToolCallID == callID:
			toolCalls++
		}
		if strings.Contains(event.Text, fixtureScheduleClaim) {
			t.Fatalf("the invalid candidate was replayed after cap recovery: %+v", event)
		}
	}
	if pauses != 2 || approvals != 1 || toolCalls != 1 {
		t.Fatalf("cap lifecycle replayed a pause or execution: pauses=%d approvals=%d calls=%d", pauses, approvals, toolCalls)
	}
	assertInvalidScopeRecoveryTrace(t, events)
}
