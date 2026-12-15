package engine

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// Saving a draft and leaving planning cannot supply the human acceptance
// for a later, unrelated manager request. Even after explicit implementation,
// the approval is scoped to that run. Inspect the actual provider surface.
func TestOnlyAnImplementationTurnCanAuthorizeTheSavedPlan(t *testing.T) {
	const draft = "# Catalog procedure\nUpdate the pending approval register."
	var calls atomic.Int32
	e, _ := distillWire(t, func(w http.ResponseWriter, req scheduleCompletionRequest, _ int) {
		system := req.Messages[0].Content
		if replyNoScheduleClaimsFixture(t, w, system, req.Stream, len(req.Tools)) {
			return
		}
		if requestHasTool(req, "spawn_agent") {
			n := calls.Add(1)
			approved := strings.Contains(system, "accepted the plan")
			shown := strings.Contains(system, draft)
			// Inspect user history too. The execution cue is synthetic at
			// step 3. Only the actual human quote in step 5 may persist.
			cues := 0
			for _, msg := range req.Messages {
				if msg.Role == "user" && strings.Contains(msg.Content, PlanImplementText()) {
					cues++
				}
			}
			want := 0
			if n == 3 || n >= 5 {
				want = 1
			}
			if cues != want {
				t.Errorf("manager request %d: user approval cues=%d want=%d", n, cues, want)
			}
			planning := requestHasTool(req, ToolProposePlan)
			if approved != (n == 3) || shown != (n == 2 || n == 3) || planning != (n == 2) || requestHasTool(req, "write") == planning {
				t.Errorf("manager request %d, approved=%t, saved draft=%t, planning=%t, write=%t", n, approved, shown, planning, requestHasTool(req, "write"))
			}
		}
		writeContextFlowReply(w, req.Stream, map[string]any{"content": "Checked."}, "stop")
	})
	e.cfg.Memory.AutoReview = false
	e.cfg.Memory.AutoDream = false
	e.cfg.Swarm.AutoTitle = false
	th := distillFixtureThread(t, e, "", "draft lifecycle")
	mode := func(on bool) {
		t.Helper()
		if err := e.SetPlanMode(th.ID, on); err != nil {
			t.Fatal(err)
		}
	}
	finish := func(turn *store.Turn, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		if got := waitForTurn(t, e, turn.ID); got.Status != store.TurnDone {
			t.Fatal(got.Status, got.Error)
		}
		waitSettled(t, e, th.ID)
	}
	mode(true)
	if err := e.SavePlanMarkdown(th.ID, draft); err != nil {
		t.Fatal(err)
	}
	mode(false)
	finish(e.StartTurn(th.ID, "Which items are still open?"))
	mode(true)
	finish(e.StartTurn(th.ID, "Review the draft."))
	finish(e.ImplementPlan(th.ID))
	finish(e.StartTurn(th.ID, "Check the next request."))
	// Neither the text of a plan notice nor another copy of the same draft
	// is a substitute for the actual implementation event.
	finish(e.StartTurn(th.ID, PlanImplementText()))
	// An internal input label alone cannot mint an approval receipt either.
	finish(e.StartTurnInput(th.ID, UserInput{Text: "Inspect changes.", ImplementPlan: true}))
	events, err := e.Replay(th.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	approvals := 0
	for _, event := range events {
		if event.Kind == KindPlanImplemented {
			approvals++
		}
	}
	if approvals != 1 {
		t.Fatalf("approval events = %d", approvals)
	}
	got, err := e.store.GetThread(th.ID)
	if err != nil || got.PlanMarkdown != draft || calls.Load() != 6 {
		t.Fatalf("draft/requests: %v %d", err, calls.Load())
	}
}

// Executing the plan does not resume a standing objective paused by entering
// planning. A model must not be offered a way to replace that pause.
func TestImplementingAPlanCannotReclassifyAPausedGoal(t *testing.T) {
	var requests atomic.Int32
	e, _ := distillWire(t, func(w http.ResponseWriter, req scheduleCompletionRequest, _ int) {
		if replyNoScheduleClaimsFixture(t, w, req.Messages[0].Content, req.Stream, len(req.Tools)) {
			return
		}
		if requestHasTool(req, "spawn_agent") {
			n := requests.Add(1)
			for _, name := range []string{ToolCompleteGoal, ToolBlockGoal, ToolReopenGoal, ToolGoalProgress} {
				if requestHasTool(req, name) {
					t.Errorf("paused objective still advertises %s", name)
				}
			}
			if n == 1 && requestHasTool(req, ToolBlockGoal) {
				graphToolCall(w, req, "probe-paused", ToolBlockGoal, `{"reason":"Pending catalog review."}`)
				return
			}
		}
		writeContextFlowReply(w, req.Stream, map[string]any{"content": "Reviewed."}, "stop")
	})
	e.cfg.Memory.AutoReview = false
	e.cfg.Memory.AutoDream = false
	e.cfg.Swarm.AutoTitle = false
	th := distillFixtureThread(t, e, "", "goal scope")
	if err := e.SetThreadGoal(th.ID, "Inspect the pending changes."); err != nil {
		t.Fatal(err)
	}
	if err := e.SetPlanMode(th.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := e.SavePlanMarkdown(th.ID, "Review the catalog."); err != nil {
		t.Fatal(err)
	}
	turn, err := e.ImplementPlan(th.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := waitForTurn(t, e, turn.ID); got.Status != store.TurnDone {
		t.Fatal(got.Status, got.Error)
	}
	waitSettled(t, e, th.ID)
	got, err := e.store.GetThread(th.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !got.GoalCapped || got.GoalBlocked || got.GoalComplete || requests.Load() == 0 {
		t.Errorf("implementation overwrote the pause, capped=%t blocked=%t complete=%t requests=%d", got.GoalCapped, got.GoalBlocked, got.GoalComplete, requests.Load())
	}
}

// A process can exit after committing implementation and before the first
// model call. Restore must distinguish it from an ordinary turn with identical
// words, even though both still have the same saved plan on the thread.
func TestRestoredPlanAuthorityComesFromTheAdmittedTurn(t *testing.T) {
	for _, approved := range []bool{true, false} {
		name := "left"
		if approved {
			name = "accepted"
		}
		t.Run(name, func(t *testing.T) {
			const text = "# Archived draft\nInspect the Copperorbit status."
			var managers atomic.Int32
			e, _ := distillWire(t, func(w http.ResponseWriter, req scheduleCompletionRequest, _ int) {
				if replyNoScheduleClaimsFixture(t, w, req.Messages[0].Content, req.Stream, len(req.Tools)) {
					return
				}
				if requestHasTool(req, "spawn_agent") {
					managers.Add(1)
					system := req.Messages[0].Content
					if strings.Contains(system, approvedReference) != approved || strings.Contains(system, laterReference) ||
						strings.Contains(system, text) != approved || strings.Contains(system, "accepted the plan") != approved || !requestHasTool(req, "write") {
						t.Errorf("wrong restored scope for approved=%v", approved)
					}
				}
				writeContextFlowReply(w, req.Stream, map[string]any{"content": "Checked."}, "stop")
			})
			e.cfg.Memory.AutoReview = false
			e.cfg.Swarm.AutoTitle = false
			th := planReferenceProject(t, e)
			if err := e.SetPlanMode(th.ID, true); err != nil {
				t.Fatal(err)
			}
			if err := e.SavePlanMarkdown(th.ID, text); err != nil {
				t.Fatal(err)
			}
			if !approved {
				if err := e.SetPlanMode(th.ID, false); err != nil {
					t.Fatal(err)
				}
			}
			turn := &store.Turn{ThreadID: th.ID, ProjectID: th.ProjectID, ProviderID: th.ProviderID, Model: th.Model, UserText: PlanImplementText()}
			admission := store.TurnAdmission{
				Turn:  turn,
				Input: store.Message{Role: "user", Content: turn.UserText, Source: inputMessageSource(UserInput{ImplementPlan: approved})},
				Plan:  &store.PlanTurnAdmission{ExpectedMode: approved},
			}
			if approved {
				admission.Plan.Implementation = &store.PlanImplementation{ExpectedMarkdown: text, Markdown: text}
				admission.InitialEvent = &store.Event{Kind: KindPlanImplemented, AgentID: swarm.DefaultManagerID, Text: planImplementedNotice}
			}
			if err := e.commitTurnAdmission(t.Context(), admission); err != nil {
				t.Fatal(err)
			}
			if err := e.Restore(t.Context(), nil); err != nil {
				t.Fatal(err)
			}
			if got := waitForTurn(t, e, turn.ID); got.Status != store.TurnDone {
				t.Fatal(got.Status, got.Error)
			}
			waitSettled(t, e, th.ID)
			if managers.Load() == 0 {
				t.Fatal("no restored manager input")
			}
		})
	}
}
