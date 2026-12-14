package engine

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/cloudwego/eino/schema"
)

func TestGoalTriesAnotherApproachBeforePausingOnUnchangedResults(t *testing.T) {
	for _, advance := range []bool{false, true} {
		t.Run(fmt.Sprint("changed=", advance), func(t *testing.T) {
			e, fixture := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, n int, r scheduleCompletionRequest) {
				if n == 1 || n%2 == 1 {
					writeContextFlowReply(w, r.Stream, map[string]any{"content": "The current inspection was recorded."}, "stop")
					return
				}
				// Same check. Only a changed result should break the repetition streak.
				cmd := "printf 'fixed'"
				if advance {
					cmd = "echo x >> series && wc -l < series"
				}
				scriptedToolReply(w, r, fmt.Sprint("inspect-", n), "exec", fmt.Sprintf(`{"command":%q}`, cmd))
			})
			e.cfg.Swarm.GoalMaxAutoTurns = 4
			e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false
			th, err := e.CreateThread("Ongoing observation", "", "")
			if err != nil {
				t.Fatal(err)
			}
			if _, err = e.StartTurn(th.ID, "/goal Inspect all outstanding inputs."); err != nil {
				t.Fatal(err)
			}
			waitForGoalDecision(t, e, th.ID)
			current, err := e.store.GetThread(th.ID)
			if err != nil || current.GoalIdle == advance || current.GoalCapped != advance || current.GoalBlocked || current.GoalComplete {
				t.Fatalf("decision: %+v %v", current, err)
			}
			reqs := fixture.snapshot()
			if len(reqs) != 1+2*current.GoalAutoTurns || (!advance && current.GoalAutoTurns != 3) || (advance && current.GoalAutoTurns != 4) {
				t.Fatalf("requests=%d continuations=%d", len(reqs), current.GoalAutoTurns)
			}
			var last string
			for _, msg := range reqs[5].Messages {
				if msg.Role == schema.User {
					last = msg.Content
				}
			}
			if (last == GoalContinueText()) != advance {
				t.Errorf("wrong correction cue: %q", last)
			}
			if !advance {
				rows, err := e.store.ListEventsOfKind(th.ID, KindGoalIdle, 0, -1)
				if err != nil || len(rows) != 1 || !strings.Contains(rows[0].Text, "unchanged_results") {
					t.Fatalf("pause: %+v %v", rows, err)
				}
			}
		})
	}
}

func waitForGoalDecision(t *testing.T, e *Engine, id string) {
	t.Helper()
	ordinaryEventually(t, func() bool {
		for _, kind := range []string{KindGoalIdle, KindGoalCapped, KindGoalComplete, KindGoalBlocked} {
			rows, err := e.store.ListEventsOfKind(id, kind, 0, 1)
			if err == nil && len(rows) > 0 {
				return true
			}
		}
		return false
	}, "missing durable goal decision")
	waitSettled(t, e, id)
}
