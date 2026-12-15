package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

// Losing the live mode at manager setup must not turn a read-only request
// into a regular one. Inject only that read after the turn is admitted.
func TestMissingPlanStateStopsBeforeSendingAnExecutionSurface(t *testing.T) {
	var sent atomic.Bool
	e, _ := distillWire(t, func(w http.ResponseWriter, req scheduleCompletionRequest, _ int) {
		if replyNoScheduleClaimsFixture(t, w, req.Messages[0].Content, req.Stream, len(req.Tools)) {
			return
		}
		sent.Store(true)
		t.Errorf("mode unavailable, manager got schedule=%t and propose_plan=%t", requestHasTool(req, ToolScheduleTask), requestHasTool(req, ToolProposePlan))
		writeContextFlowReply(w, req.Stream, map[string]any{"content": "Checked."}, "stop")
	})
	e.cfg.Memory.AutoReview = false
	e.cfg.Memory.AutoDream = false
	e.cfg.Swarm.AutoTitle = false
	th := distillFixtureThread(t, e, "", "plan state")
	if err := e.SetPlanMode(th.ID, true); err != nil {
		t.Fatal(err)
	}
	var fault atomic.Bool
	const incident = "plan state lookup failure"
	if err := e.store.DB().Callback().Query().Before("gorm:query").Register("test:mode-unavailable", func(db *gorm.DB) {
		if db.Statement.Table == "threads" && !fault.Load() && bytes.Contains(debug.Stack(), []byte("(*runtime).prepareManagerRun(")) && fault.CompareAndSwap(false, true) {
			db.AddError(errors.New(incident))
		}
	}); err != nil {
		t.Fatal(err)
	}
	turn, err := e.StartTurn(th.ID, "Review the draft.")
	if err != nil {
		t.Fatal(err)
	}
	done := waitForTurn(t, e, turn.ID)
	waitSettled(t, e, th.ID)
	if !fault.Load() || sent.Load() || done.Status != store.TurnError || !strings.Contains(done.Error, incident) {
		t.Fatalf("fault=%t sent=%t status=%s error=%s", fault.Load(), sent.Load(), done.Status, done.Error)
	}
}

// An independent schedule can start work in a different conversation
// without a user ever implementing the draft. A peer message and cancelling
// a human's wait also escape a planning turn. Test actual calls in private
// stores, including a provider returning an unadvertised mutation.
func TestPlanningCannotChangeSchedulesOrAnotherConversation(t *testing.T) {
	for _, name := range []string{ToolScheduleTask, ToolCancelSchedule, "send_task_message"} {
		for _, planning := range []bool{true, false} {
			mode := "planning"
			if !planning {
				mode = "working"
			}
			t.Run(mode+"/"+name, func(t *testing.T) {
				var calls atomic.Int32
				var args atomic.Value
				e, _ := distillWire(t, func(w http.ResponseWriter, req scheduleCompletionRequest, _ int) {
					system := req.Messages[0].Content
					if replyNoScheduleClaimsFixture(t, w, system, req.Stream, len(req.Tools)) {
						return
					}
					if requestHasTool(req, "spawn_agent") && calls.Add(1) == 1 {
						if requestHasTool(req, ToolProposePlan) != planning || !requestHasTool(req, "list_tasks") || !requestHasTool(req, "read_task_messages") {
							t.Error("lost planning or discovery surface")
						}
						for _, key := range []string{ToolScheduleTask, ToolScheduleWake, ToolCancelSchedule, ToolReportSchedule, "send_task_message"} {
							if requestHasTool(req, key) == planning {
								t.Errorf("wrong admission for %s", key)
							}
							if planning && strings.Contains(system, key) {
								t.Errorf("plan still instructs the manager to use %s", key)
							}
						}
						graphToolCall(w, req, "effect", name, args.Load().(string))
						return
					}
					writeContextFlowReply(w, req.Stream, map[string]any{"content": "Checked."}, "stop")
				})
				e.cfg.Memory.AutoReview = false
				e.cfg.Memory.AutoDream = false
				e.cfg.Swarm.AutoTitle = false
				th := distillFixtureThread(t, e, "", "origin")
				peer := distillFixtureThread(t, e, "", "neighbor")
				wait, err := e.CreateSchedule(ScheduleInput{
					Kind: store.ScheduleThread, ThreadID: th.ID, Title: "Existing wait", Prompt: scheduleWaitPrompt,
					DelayS: 7200, CreatedBy: store.ScheduleCreatedHuman,
				})
				if err != nil {
					t.Fatal(err)
				}
				fields := map[string]map[string]any{
					ToolScheduleTask:    {"title": "Later", "prompt": scheduleWaitPrompt, "delay_s": 7200},
					ToolCancelSchedule:  {"id": wait.ID},
					"send_task_message": {"thread_id": peer.ID, "text": "Coordination request."},
				}
				raw, _ := json.Marshal(fields[name])
				args.Store(string(raw))
				if planning {
					if err := e.SetPlanMode(th.ID, true); err != nil {
						t.Fatal(err)
					}
				}
				turn, err := e.StartTurn(th.ID, "Review the pending work.")
				if err != nil {
					t.Fatal(err)
				}
				final := waitForTurn(t, e, turn.ID)
				waitSettled(t, e, th.ID)
				if calls.Load() == 0 || (!planning && final.Status != store.TurnDone) {
					t.Fatalf("missing manager or unsuccessful control: %d %s %s", calls.Load(), final.Status, final.Error)
				}
				schedules, err := e.ListSchedules()
				if err != nil {
					t.Fatal(err)
				}
				saved, err := e.Store().GetSchedule(wait.ID)
				if err != nil {
					t.Fatal(err)
				}
				messages, err := e.Store().ReadTaskInbox(peer.ID, nil, 8)
				if err != nil {
					t.Fatal(err)
				}
				armed, cancelled, sent := len(schedules) > 1, saved.Status != store.ScheduleActive, len(messages.Events) != 0
				if armed != (!planning && name == ToolScheduleTask) || cancelled != (!planning && name == ToolCancelSchedule) || sent != (!planning && name == "send_task_message") {
					t.Fatalf("independent job=%v wait cancelled=%v peer message=%v", armed, cancelled, sent)
				}
			})
		}
	}
}
