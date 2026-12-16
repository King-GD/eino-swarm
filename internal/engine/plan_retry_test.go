package engine

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// Retrying a failed plan after leaving planning would otherwise reinterpret
// the same user input as a writable request. The approval path is separate.
func TestRetryOfFailedPlanningCannotPromoteTheOriginalRequest(t *testing.T) {
	for _, graph := range []bool{false, true} {
		name := "without_graph"
		if graph {
			name = "with_graph"
		}
		t.Run(name, func(t *testing.T) {
			var managers atomic.Int32
			e, _ := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, _ int, req scheduleCompletionRequest) {
				if replyNoScheduleClaimsFixture(t, w, req.Messages[0].Content, req.Stream, len(req.Tools)) {
					return
				}
				if !requestHasTool(req, "spawn_agent") {
					writeContextFlowReply(w, req.Stream, map[string]any{"content": "Checked."}, "stop")
					return
				}
				step := managers.Add(1)
				if !requestHasTool(req, ToolProposePlan) || requestHasTool(req, "write") {
					t.Errorf("request %d turned planning into execution", step)
					if step == 2 {
						graphToolCall(w, req, "attempt", "write", `{"file_path":"retry.txt","content":"unapproved"}`)
						return
					}
				}
				if step == 1 {
					http.Error(w, `{"error":{"message":"refused","type":"invalid_request_error"}}`, http.StatusUnauthorized)
					return
				}
				writeContextFlowReply(w, req.Stream, map[string]any{"content": "Checked."}, "stop")
			})
			e.cfg.Swarm.Graph = graph
			e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false
			e.cfg.Swarm.AutoTitle = false
			th, err := e.CreateThread("Plan continuation", "", "")
			if err != nil {
				t.Fatal(err)
			}
			set := func(on bool) {
				t.Helper()
				if err := e.SetPlanMode(th.ID, on); err != nil {
					t.Fatal(err)
				}
			}
			set(true)
			turn, err := e.StartTurn(th.ID, "Review the pending changes.")
			if err != nil {
				t.Fatal(err)
			}
			wait := func() *store.Turn {
				t.Helper()
				got := waitForTurn(t, e, turn.ID)
				waitSettled(t, e, th.ID)
				return got
			}
			if failed := wait(); failed.Status != store.TurnError || managers.Load() != 1 || e.RetryableFailureID(th.ID, nil) != turn.ID {
				t.Fatal("missing initial failed plan", failed.Status, failed.Error)
			}
			set(false)
			if e.RetryableFailureID(th.ID, nil) != "" {
				t.Error("phone advertised planning retry in execution mode")
			}
			reopened, err := e.RetryFailedTurn(th.ID, turn.ID)
			if !errors.Is(err, store.ErrPlanChanged) || reopened != nil {
				if err == nil {
					wait()
				}
				body, readErr := os.ReadFile(filepath.Join(e.WorkspaceDir(th.ID), "retry.txt"))
				t.Fatalf("retry escaped planning, manager requests=%d file=%q read=%v admission=%v", managers.Load(), body, readErr, err)
			}
			if still, err := e.Store().GetTurn(turn.ID); err != nil || still.Status != store.TurnError || managers.Load() != 1 {
				t.Fatal("refusal changed failed turn", err)
			}
			set(true)
			if hint := e.RetryableFailureID(th.ID, nil); hint != turn.ID {
				t.Fatalf("no safe retry: %q", hint)
			}
			if again, err := e.RetryFailedTurn(th.ID, turn.ID); err != nil || again.ID != turn.ID {
				t.Fatal("could not recover original plan", err)
			}
			if got := wait(); got.Status != store.TurnDone || managers.Load() != 2 {
				t.Fatal("planning continuation", got.Status, got.Error)
			}
		})
	}
}
