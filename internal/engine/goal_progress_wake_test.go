package engine

import (
	"net/http"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/schema"
)

func TestGoalRefreshesOnlyItsOwnUnchangedCheckAndRestoresProgress(t *testing.T) {
	const original = "Inspect the initial state."
	const next = "Compare the remaining inputs."
	const humanEdit = "Keep the manually revised wait."
	for _, mode := range []string{"manager", "human", "edited", "one-shot"} {
		t.Run(mode, func(t *testing.T) {
			var e *Engine
			var row *store.Schedule
			var err error
			var fixture *scheduleCompletionHTTP
			e, fixture = newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, n int, req scheduleCompletionRequest) {
				switch n {
				case 1:
					if mode == "edited" {
						if err := e.store.UpdateSchedule(row.ID, map[string]any{"prompt": humanEdit}); err != nil {
							t.Error(err)
						}
					}
					scriptedToolReply(w, req, "record-state", ToolGoalProgress, `{"items":[{"criterion":"Process the inputs","done":false,"expected":5,"observed":2,"evidence":"Two items returned."}],"next_step":"`+next+`"}`)
					return
				case 2:
					if mode == "one-shot" {
						scriptedToolReply(w, req, "continue-check", ToolReportSchedule, `{"keep":true,"next_in_s":120}`)
						return
					}
				}
				writeContextFlowReply(w, req.Stream, map[string]any{"content": "The current observations are available."}, "stop")
			})
			e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false
			th, err := e.CreateThread("Progress and a continuing wait", "", "")
			if err != nil {
				t.Fatal(err)
			}
			if err = e.SetThreadGoal(th.ID, "Process all agreed inputs."); err != nil {
				t.Fatal(err)
			}
			in := ScheduleInput{Kind: store.ScheduleThread, ThreadID: th.ID, OriginThreadID: th.ID, Title: "Ongoing inspection", Prompt: original, EveryS: 600, CreatedBy: store.ScheduleCreatedManager}
			want := next
			switch mode {
			case "human":
				in.CreatedBy = store.ScheduleCreatedHuman
				want = original
			case "edited":
				want = humanEdit
			case "one-shot":
				in.EveryS, in.DelayS = 0, 600
			}
			row, err = e.CreateSchedule(in)
			if err != nil {
				t.Fatal(err)
			}
			for round := 0; round < 2; round++ {
				tr, err := e.RunScheduleNow(row.ID)
				if err != nil {
					t.Fatal(err)
				}
				if end := waitForTurn(t, e, tr.ID); end.Status != store.TurnDone {
					t.Fatal(end.Error)
				}
				ordinaryEventually(t, func() bool {
					r, err := e.store.GetRun(tr.ScheduleRunID)
					return err == nil && r.Status != store.ScheduleRunRunning
				}, "run not finalized")
				saved, err := e.store.GetSchedule(row.ID)
				if err != nil || saved.Prompt != want || saved.Status != store.ScheduleActive || saved.Title != in.Title {
					t.Fatalf("expected active %q, got %+v, %v", want, saved, err)
				}
			}
			sent := fixture.snapshot()
			last := sent[len(sent)-1]
			var sys, user string
			for _, m := range last.Messages {
				if m.Role == schema.System {
					sys += m.Content
				}
				if m.Role == schema.User {
					user = m.Content
				}
			}
			if !strings.Contains(sys, next) || !strings.Contains(sys, `"observed":2`) || user != ScheduleContinueText(want) {
				t.Fatalf("missing saved progress or wrong latest wake input: checklist=%t user=%q", strings.Contains(sys, next), user)
			}
		})
	}
}
