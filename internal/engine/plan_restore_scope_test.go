package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

// A later check can still address an older worker. Reopening the workspace
// must not promote the original assignment, with or without the older tag.
func TestLaterCheckCannotPromoteARestoredPlanningWorker(t *testing.T) {
	for _, tagged := range []bool{true, false} {
		name := "legacy"
		if tagged {
			name = "tagged"
		}
		t.Run(name, func(t *testing.T) {
			var requests atomic.Int32
			attempted := make(chan struct{})
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req scheduleCompletionRequest
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
					http.Error(w, "invalid", 400)
					t.Error(err)
					return
				}
				if replyNoScheduleClaimsFixture(t, w, req.Messages[0].Content, req.Stream, len(req.Tools)) {
					return
				}
				if len(req.Tools) > 0 && !requestHasTool(req, "spawn_agent") {
					if !requestHasTool(req, "read") || !requestHasTool(req, "read_panel_state") || requestHasTool(req, "write") || requestHasTool(req, "edit") || requestHasTool(req, "exec") || requestHasTool(req, "open_task_panel") || requestHasTool(req, "publish_panel_update") {
						t.Errorf("restored worker gained authority: %v", ownershipToolNames(req))
					}
					if requests.Add(1) == 1 {
						graphToolCall(w, req, "attempt", "write", `{"file_path":"from-plan.txt","content":"unapproved"}`)
						close(attempted)
						return
					}
				}
				writeContextFlowReply(w, req.Stream, map[string]any{"content": "Observed."}, "stop")
			}))
			t.Cleanup(srv.Close)
			cfg := ownershipRecoveryConfig(t, srv.URL)
			cfg.Memory.AutoReview = false
			cfg.Memory.AutoDream = false
			cfg.Swarm.Graph = false
			e, closeOld := openOwnershipRecoveryEngine(t, cfg)
			th, err := e.CreateThread("Earlier mode", recoveryProjectProvider, "")
			if err != nil {
				t.Fatal(err)
			}
			if err = e.SetPlanMode(th.ID, true); err != nil {
				t.Fatal(err)
			}
			turn, err := e.StartTurn(th.ID, "Check the pending work.")
			if err != nil {
				t.Fatal(err)
			}
			if got := waitForTurn(t, e, turn.ID); got.Status != store.TurnDone || got.PlanModeAtStart == nil || !*got.PlanModeAtStart {
				t.Fatal("initial planning", got.Status, got.Error)
			}
			waitSettled(t, e, th.ID)
			if err = e.SetPlanMode(th.ID, false); err != nil {
				t.Fatal(err)
			}
			tag := ""
			if tagged {
				tag = turn.ID
			} else if err = e.Store().DB().Model(&store.Turn{}).Where("id = ?", turn.ID).Update("plan_mode_at_start", nil).Error; err != nil {
				t.Fatal(err)
			}
			parkOwnershipRecoveryWorker(t, e, turn, tag)
			closeOld()
			next, closeNext := openOwnershipRecoveryEngine(t, cfg)
			if err = next.Restore(t.Context(), nil); err != nil {
				t.Fatal(err)
			}
			ordinaryAwait(t, attempted, "missing worker attempt")
			rt := next.runtimeFor(th.ID)
			rt.mu.Lock()
			reg := rt.parked
			rt.mu.Unlock()
			if reg == nil {
				t.Fatal("missing owner")
			}
			if err = reg.WaitPendingCompletion(t.Context(), reg.PendingAgents()); err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(next.WorkspaceDir(th.ID), "from-plan.txt")
			if _, err = os.Stat(file); !os.IsNotExist(err) {
				t.Fatal("worker wrote after leaving planning", err)
			}
			if updated, err := next.Store().GetThread(th.ID); err != nil || updated.PlanMode {
				t.Fatal("restore changed live mode", err)
			}
			closeNext()
		})
	}
}

func TestLegacyPlanModeUsesFirstTransitionAndFailsOnMissingEvidenceStorage(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("Old planning information", "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		kinds             []string
		current, planning bool
	}{
		{nil, true, true}, {nil, false, false},
		{[]string{KindPlanCancelled, KindPlan, KindPlanCancelled}, false, true},
		{[]string{KindPlanUpdated, KindPlanCancelled}, false, true},
		{[]string{KindPlan, KindPlanCancelled}, false, false},
		{[]string{KindPlanImplemented, KindPlan}, true, false},
	} {
		turn := failedHumanTurn(t, e, th.ID, nil)
		for _, kind := range test.kinds {
			if err = e.Store().AppendEvent(&store.Event{ThreadID: th.ID, TurnID: turn.ID, Kind: kind}); err != nil {
				t.Fatal(err)
			}
		}
		if got, err := e.admittedPlanning(turn, test.current); err != nil || got != test.planning {
			t.Fatal(test.kinds, got, err)
		}
	}
	old := failedHumanTurn(t, e, th.ID, nil)
	if err = e.store.DB().Exec("DROP INDEX idx_evt_thread_turn_kind_seq").Error; err != nil {
		t.Fatal(err)
	}
	if e.checkTurnPlanMode(old, false) == nil {
		t.Fatal("unknown history allowed")
	}
	if _, err = e.workerScope(th, old); err == nil {
		t.Fatal("unknown history assigned worker")
	}
	if _, err = e.parkedRegistry(th, old); err == nil {
		t.Fatal("unknown history restored registry")
	}
	if _, err = e.workerConfigurationForTag(t.Context(), th.ID, old.ID); err == nil {
		t.Fatal("unknown history resolved tagged worker")
	}

}

// A mode change can win while the tools are being prepared. The final
// check under the runtime lock must refuse before the failed row reopens.
func TestPlanningSwitchWhilePreparingRetryInvalidatesOldTools(t *testing.T) {
	e, _ := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, _ int, req scheduleCompletionRequest) {
		t.Error("stale retry reached the model")
		writeContextFlowReply(w, req.Stream, map[string]any{"content": "Checked."}, "stop")
	})
	e.cfg.Swarm.AutoTitle = false
	th, err := e.CreateThread("Retry race", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := failedHumanTurn(t, e, th.ID, func(turn *store.Turn) { turn.PlanModeAtStart = new(false) })
	var switched atomic.Bool
	if err = e.Store().DB().Callback().Query().Before("gorm:query").Register("test:retry-mode-switch", func(db *gorm.DB) {
		if db.Statement.Table == "threads" && !switched.Load() && bytes.Contains(debug.Stack(), []byte("(*Engine).wireTaskPanelRegistry(")) && switched.CompareAndSwap(false, true) {
			if err := e.SetPlanMode(th.ID, true); err != nil {
				t.Error(err)
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	if _, err = e.RetryFailedTurn(th.ID, turn.ID); !errors.Is(err, store.ErrPlanChanged) || !switched.Load() {
		t.Fatal("stale workspace permission", switched.Load(), err)
	}
	if got, err := e.Store().GetTurn(turn.ID); err != nil || got.Status != store.TurnError {
		t.Fatal("original failure lost", err)
	}
}

// The admission check and the later manager lookup both protect model input.
// A stale worker configuration must not be launched before the manager refuses.
func TestOriginalModeRequiredBeforeRecoveryAndFirstManagerRequest(t *testing.T) {
	for _, recovering := range []bool{true, false} {
		name := "start"
		if recovering {
			name = "recovery"
		}
		t.Run(name, func(t *testing.T) {
			var sent atomic.Bool
			e, _ := distillWire(t, func(w http.ResponseWriter, req scheduleCompletionRequest, _ int) {
				sent.Store(true)
				writeContextFlowReply(w, req.Stream, map[string]any{"content": "Checked."}, "stop")
			})
			e.cfg.Memory.AutoReview = false
			e.cfg.Memory.AutoDream = false
			e.cfg.Swarm.AutoTitle = false
			th := distillFixtureThread(t, e, "", "Changed mode")
			if recovering {
				turn := &store.Turn{ThreadID: th.ID, ProviderID: th.ProviderID, Model: th.Model, UserText: "Review.", PlanModeAtStart: new(true)}
				if err := e.Store().CreateTurn(turn); err != nil {
					t.Fatal(err)
				}
				if n, err := e.ResumeOrphanedTurns(); err == nil || n != 0 || sent.Load() {
					t.Fatal("unexpected restored request", n, err, sent.Load())
				}
				return
			}
			if err := e.SetPlanMode(th.ID, true); err != nil {
				t.Fatal(err)
			}
			var fault atomic.Bool
			if err := e.store.DB().Callback().Query().After("gorm:query").Register("test:stale-mode", func(db *gorm.DB) {
				if thread, ok := db.Statement.Dest.(*store.Thread); ok && db.Statement.Table == "threads" && !fault.Load() && bytes.Contains(debug.Stack(), []byte("(*runtime).prepareManagerRun(")) && fault.CompareAndSwap(false, true) {
					thread.PlanMode = false
				}
			}); err != nil {
				t.Fatal(err)
			}
			turn, err := e.StartTurn(th.ID, "Review the proposed work.")
			if err != nil {
				t.Fatal(err)
			}
			done := waitForTurn(t, e, turn.ID)
			waitSettled(t, e, th.ID)
			if !fault.Load() || sent.Load() || done.Status != store.TurnError || done.Error != store.ErrPlanChanged.Error() {
				t.Fatal("stale mode reached model", sent.Load(), done.Status, done.Error)
			}
		})
	}
}

// The graph had a separate automatic recording switch. Releases with that
// switch could set GraphReadOnly on an ordinary execution. It cannot decide
// whether the workspace is writable.
func TestLegacyGraphRecordingSettingDoesNotDeterminePlanning(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("Legacy workspace", "", "")
	if err != nil {
		t.Fatal(err)
	}
	old := failedHumanTurn(t, e, th.ID, func(turn *store.Turn) { turn.GraphTools, turn.GraphReadOnly = true, true })
	if err = e.checkTurnPlanMode(old, false); err != nil {
		t.Errorf("graph-only restriction disabled normal retry: %v", err)
	}
	if err = e.Store().AppendEvent(&store.Event{ThreadID: th.ID, TurnID: old.ID, Kind: KindPlanCancelled}); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(e.checkTurnPlanMode(old, false), store.ErrPlanChanged) {
		t.Fatal("prior planning transition ignored")
	}
	if !old.GraphReadOnly {
		t.Fatal("loss of graph authority boundary")
	}
}
