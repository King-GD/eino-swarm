package engine

import (
	"bytes"
	"net/http"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

const (
	approvedReference = "Copperorbit requires violet."
	laterReference    = "Coralfield requires indigo."
	approvedBody      = "Copperorbit."
	laterBody         = "Coralfield."
)

func planReferenceProject(t *testing.T, e *Engine) *store.Thread {
	t.Helper()
	e.cfg.Swarm.AutoTitle = false
	e.cfg.Memory.AutoReview = false
	e.cfg.Memory.RelevantContext = true
	p, th := projectThread(t, e)
	initial, err := e.ProjectMemory(p.ID).Knowledge()
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.SaveProjectKnowledge(p.ID, initial.Rev, approvedReference+"\n\n"+laterReference)
	if err != nil {
		t.Fatal(err)
	}
	return th
}

// The automatic cue is deliberately generic and cannot find records
// matching the task. Use the actual submitted body for recall only.
func TestApprovedPlanRetrievesItsOwnEvidenceWithoutReplayingTheDraft(t *testing.T) {
	var calls atomic.Int32
	e, _ := distillWire(t, func(w http.ResponseWriter, req scheduleCompletionRequest, _ int) {
		if replyNoScheduleClaimsFixture(t, w, req.Messages[0].Content, req.Stream, len(req.Tools)) {
			return
		}
		if requestHasTool(req, "spawn_agent") {
			step := calls.Add(1)
			system := req.Messages[0].Content
			if strings.Contains(system, approvedReference) != (step == 1) || strings.Contains(system, laterReference) ||
				strings.Contains(system, "accepted the plan") != (step == 1) || !requestHasTool(req, "write") {
				t.Errorf("wrong project reference or authority at manager request %d", step)
			}
			for _, msg := range req.Messages {
				if msg.Role == "user" && strings.Contains(msg.Content, approvedBody) {
					t.Error("draft used as user input")
				}
			}
		}
		writeContextFlowReply(w, req.Stream, map[string]any{"content": "Checked."}, "stop")
	})
	th := planReferenceProject(t, e)
	save := func(text string) {
		t.Helper()
		if err := e.SetPlanMode(th.ID, true); err != nil {
			t.Fatal(err)
		}
		if err := e.SavePlanMarkdown(th.ID, text); err != nil {
			t.Fatal(err)
		}
	}
	save(approvedBody)
	turn, err := e.ImplementPlan(th.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := waitForTurn(t, e, turn.ID); got.Status != store.TurnDone || got.UserText != PlanImplementText() {
		t.Fatal(got.Status, got.Error)
	}
	waitSettled(t, e, th.ID)

	check := func(want bool) {
		t.Helper()
		tagged, err := e.workerConfigurationForTag(t.Context(), th.ID, turn.ID)
		if err != nil {
			t.Fatal(err)
		}
		current, err := e.store.GetThread(th.ID)
		if err != nil {
			t.Fatal(err)
		}
		parked, err := e.parkedRegistry(current, turn)
		if err != nil {
			t.Fatal(err)
		}
		defer parked.Close()
		for _, prompt := range []string{tagged.WorkerPreamble, parked.WorkerConfiguration().WorkerPreamble} {
			if strings.Contains(prompt, approvedReference) != want || strings.Contains(prompt, laterReference) || strings.Contains(prompt, "accepted the plan") {
				t.Errorf("wrong restored worker references, expected original=%t", want)
			}
		}
	}
	check(true)
	// Even if a thread returns to ordinary mode, a later body must not
	// be taken as the requested topic for an old assignment.
	save(laterBody)
	check(false)
	if err := e.SetPlanMode(th.ID, false); err != nil {
		t.Fatal(err)
	}
	check(false)
	// A real human can quote the whole generic cue. That does not select
	// either draft or authorize its implementation.
	later, err := e.StartTurn(th.ID, PlanImplementText())
	if err != nil {
		t.Fatal(err)
	}
	if got := waitForTurn(t, e, later.ID); got.Status != store.TurnDone {
		t.Fatal(got.Status, got.Error)
	}
	waitSettled(t, e, th.ID)
	if calls.Load() != 2 {
		t.Fatal(calls.Load())
	}
}

// Inject a new draft with the original mode still in place. Recovery must
// stop before reconstructing workers, and a later manager read must not
// replace a body that already passed admission.
func TestApprovedPlanCannotSelectANewerBodyDuringRestorationOrManagerSetup(t *testing.T) {
	for _, phase := range []string{"resume", "manager", "absent-event"} {
		t.Run(phase, func(t *testing.T) {
			var sent atomic.Bool
			e, _ := distillWire(t, func(w http.ResponseWriter, req scheduleCompletionRequest, _ int) {
				sent.Store(true)
				writeContextFlowReply(w, req.Stream, map[string]any{"content": "Checked."}, "stop")
			})
			th := planReferenceProject(t, e)
			if err := e.SetPlanMode(th.ID, true); err != nil {
				t.Fatal(err)
			}
			if err := e.SavePlanMarkdown(th.ID, approvedBody); err != nil {
				t.Fatal(err)
			}
			if phase == "manager" {
				var fault atomic.Bool
				if err := e.store.DB().Callback().Query().After("gorm:query").Register("test:changed-body", func(db *gorm.DB) {
					if thread, ok := db.Statement.Dest.(*store.Thread); ok && thread.ID == th.ID && !fault.Load() && bytes.Contains(debug.Stack(), []byte("(*runtime).prepareManagerRun(")) && fault.CompareAndSwap(false, true) {
						thread.PlanMarkdown = laterBody
					}
				}); err != nil {
					t.Fatal(err)
				}
				turn, err := e.ImplementPlan(th.ID)
				if err != nil {
					t.Fatal(err)
				}
				done := waitForTurn(t, e, turn.ID)
				waitSettled(t, e, th.ID)
				if !fault.Load() || sent.Load() || done.Status != store.TurnError || done.Error != store.ErrPlanChanged.Error() {
					t.Fatal("manager used changed body", fault.Load(), sent.Load(), done.Status, done.Error)
				}
				return
			}
			turn := &store.Turn{ThreadID: th.ID, ProjectID: th.ProjectID, ProviderID: th.ProviderID, Model: th.Model, UserText: PlanImplementText(), PlanModeAtStart: new(false)}
			admission := store.TurnAdmission{
				Turn:         turn,
				Input:        store.Message{Role: "user", Content: turn.UserText, Source: store.MessageSourcePlan},
				Plan:         &store.PlanTurnAdmission{ExpectedMode: true, Implementation: &store.PlanImplementation{ExpectedMarkdown: approvedBody, Markdown: approvedBody}},
				InitialEvent: &store.Event{Kind: KindPlanImplemented, Text: planImplementedNotice},
			}
			if err := e.commitTurnAdmission(t.Context(), admission); err != nil {
				t.Fatal(err)
			}
			if phase == "resume" {
				if err := e.store.UpdateThread(th.ID, map[string]any{"plan_markdown": laterBody}); err != nil {
					t.Fatal(err)
				}
			} else {
				db := e.store.DB().Where("thread_id = ? AND turn_id = ? AND kind = ?", th.ID, turn.ID, KindPlanImplemented).Delete(&store.Event{})
				if db.Error != nil || db.RowsAffected != 1 {
					t.Fatal("fault injection", db.Error)
				}
			}
			if n, err := e.ResumeOrphanedTurns(); err == nil || n != 0 || sent.Load() || !strings.Contains(err.Error(), store.ErrPlanChanged.Error()) {
				t.Fatal("resumed with stale approval", n, err, sent.Load())
			}
		})
	}
}

func TestApprovedPlanLegacyWorkerCannotAdoptTheCurrentDraft(t *testing.T) {
	th := &store.Thread{PlanMarkdown: approvedBody}
	turn := &store.Turn{UserText: PlanImplementText()}
	if workerProjectQuery(th, turn) != turn.UserText {
		t.Fatal("legacy worker used another draft")
	}
	if q, err := activePlanQuery(th, turn, true); err != nil || q != approvedBody {
		t.Fatal("lost active legacy approval")
	}
	if q, err := activePlanQuery(th, turn, false); err != nil || q != turn.UserText {
		t.Fatal("invented approval from cue")
	}
}
