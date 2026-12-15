package engine

import (
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// A synthetic implementation instruction has no ordinary user event. The
// approval must not be reissued to a retry without the exact approved body.
func TestRetryOfImplementationCannotUseUndeliveredOrChangedDraft(t *testing.T) {
	for _, change := range []bool{false, true} {
		name := "same"
		if change {
			name = "edited"
		}
		t.Run(name, func(t *testing.T) {
			const old = "# First\nUse the first workspace."
			const other = "# Second\nUse the newer workspace."
			var managers atomic.Int32
			e, _ := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, _ int, req scheduleCompletionRequest) {
				if replyNoScheduleClaimsFixture(t, w, req.Messages[0].Content, req.Stream, len(req.Tools)) {
					return
				}
				if requestHasTool(req, "spawn_agent") {
					n := managers.Add(1)
					var approved, changed, synthetic bool
					for _, msg := range req.Messages {
						approved = approved || strings.Contains(msg.Content, old)
						changed = changed || strings.Contains(msg.Content, other)
						synthetic = synthetic || strings.Contains(msg.Content, PlanImplementText())
					}
					if n == 1 {
						if !approved || changed || !requestHasTool(req, "write") {
							t.Error("expected approved implementation")
						}
						http.Error(w, `{"error":{"message":"refused","type":"invalid_request_error"}}`, http.StatusUnauthorized)
						return
					}
					t.Errorf("implementation was reissued as a retry: approved=%v replacement=%v synthetic=%v write=%v", approved, changed, synthetic, requestHasTool(req, "write"))
				}
				writeContextFlowReply(w, req.Stream, map[string]any{"content": "Checked."}, "stop")
			})
			e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false
			e.cfg.Swarm.AutoTitle = false
			th, err := e.CreateThread("Implementation boundary", "", "")
			if err != nil {
				t.Fatal(err)
			}
			save := func(markdown string) {
				t.Helper()
				if err := e.SetPlanMode(th.ID, true); err != nil {
					t.Fatal(err)
				}
				if err := e.SavePlanMarkdown(th.ID, markdown); err != nil {
					t.Fatal(err)
				}
			}
			save(old)
			turn, err := e.ImplementPlan(th.ID)
			if err != nil {
				t.Fatal(err)
			}
			wait := func() *store.Turn {
				t.Helper()
				got := waitForTurn(t, e, turn.ID)
				waitSettled(t, e, th.ID)
				return got
			}
			if failed := wait(); failed.Status != store.TurnError || managers.Load() != 1 {
				t.Fatal("expected a failed implementation", failed.Status, failed.Error)
			}
			if change {
				save(other)
				if err := e.SetPlanMode(th.ID, false); err != nil {
					t.Fatal(err)
				}
			}
			if e.RetryableFailureID(th.ID, nil) != "" {
				t.Fatal("appeared in hint")
			}
			got, err := e.RetryFailedTurn(th.ID, turn.ID)
			if err == nil {
				wait()
			}
			if !errors.Is(err, ErrNoFailedTurn) || got != nil || managers.Load() != 1 {
				t.Fatalf("retry after an implementation: reopened=%v requests=%d err=%v", got != nil, managers.Load(), err)
			}
			if still, err := e.Store().GetTurn(turn.ID); err != nil || still.Status != store.TurnError {
				t.Fatal("lost prior failure", err)
			}
		})
	}
}

// A later user event cannot turn a machine-generated initial request into
// one from the user. The words may be identical in a genuine user message.
func TestFailureRetryUsesInputIdentityEvenWithALaterUserEvent(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("Initial source", "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, source       string
		approved, eligible bool
	}{
		{"ordinary", store.MessageSourceHuman, false, true},
		{"legacy human", "", false, true},
		{"legacy implementation", "", true, false},
		{"approval with conflicting source", store.MessageSourceHuman, true, false},
		{"plan source only", inputMessageSource(UserInput{ImplementPlan: true}), false, false},
		{"automatic", store.MessageSourceRuntime, false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			turn := failedHumanTurn(t, e, th.ID, func(turn *store.Turn) { turn.UserText = PlanImplementText() })
			if err := e.store.AppendMessages(th.ID, turn.ID, []store.Message{
				{Role: "user", Content: turn.UserText, Source: test.source},
				{Role: "user", Content: "Additional information.", Source: store.MessageSourceHuman},
			}); err != nil {
				t.Fatal(err)
			}
			if test.approved {
				if err := e.store.AppendEvent(&store.Event{ThreadID: th.ID, TurnID: turn.ID, Kind: KindPlanImplemented, Text: planImplementedNotice}); err != nil {
					t.Fatal(err)
				}
			}
			if err := e.store.AppendEvent(&store.Event{ThreadID: th.ID, TurnID: turn.ID, Kind: KindUser, Text: turn.UserText}); err != nil {
				t.Fatal(err)
			}
			got, err := e.retryableFailure(th.ID, turn.ID)
			hint := e.RetryableFailureID(th.ID, nil)
			if test.eligible {
				if err != nil || got == nil || got.ID != turn.ID || hint != turn.ID {
					t.Fatalf("missing human retry: %v hint=%q", err, hint)
				}
			} else if !errors.Is(err, ErrNoFailedTurn) || got != nil || hint != "" {
				t.Fatalf("synthetic input retryable: %v hint=%q", err, hint)
			}
		})
	}
}

// If the legacy evidence has disappeared, a persisted implementation
// binding still contradicts an ordinary request. It cannot approve work.
func TestFailureRetryCannotIgnoreAnImplementationBinding(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("Bound input", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := failedHumanTurn(t, e, th.ID, func(turn *store.Turn) {
		turn.ImplementationDigest = strings.Repeat("f", 64)
	})
	if err := e.store.AppendEvent(&store.Event{ThreadID: th.ID, TurnID: turn.ID, Kind: KindUser, Text: turn.UserText}); err != nil {
		t.Fatal(err)
	}
	if retry, err := e.retryableFailure(th.ID, turn.ID); retry != nil || !errors.Is(err, ErrNoFailedTurn) || e.RetryableFailureID(th.ID, nil) != "" {
		t.Fatal("conflicting receipt offered as a human retry", err)
	}
}

// Both pieces of evidence are needed before promotion to an ordinary
// retry. A storage failure is not proof of a missing approval.
func TestUnreadableFailureOriginCannotExposeAnOrdinaryRetry(t *testing.T) {
	for _, ddl := range []string{"DROP INDEX idx_evt_thread_turn_kind_seq", "ALTER TABLE messages RENAME TO unavailable_messages"} {
		e := newTestEngine(t)
		th, err := e.CreateThread("Missing approval evidence", "", "")
		if err != nil {
			t.Fatal(err)
		}
		turn := failedHumanTurn(t, e, th.ID, func(turn *store.Turn) { mode := false; turn.PlanModeAtStart = &mode })
		if err := e.store.AppendEvent(&store.Event{ThreadID: th.ID, TurnID: turn.ID, Kind: KindUser, Text: turn.UserText}); err != nil {
			t.Fatal(err)
		}
		if hint := e.RetryableFailureID(th.ID, nil); hint != turn.ID {
			t.Fatal("control was not eligible", hint)
		}
		restore := "ALTER TABLE unavailable_messages RENAME TO messages"
		if strings.HasPrefix(ddl, "DROP INDEX") {
			if err := e.store.DB().Raw("SELECT sql FROM sqlite_master WHERE name = 'idx_evt_thread_turn_kind_seq'").Scan(&restore).Error; err != nil {
				t.Fatal(err)
			}
		}
		if err := e.store.DB().Exec(ddl).Error; err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := e.store.DB().Exec(restore).Error; err != nil {
				t.Error(err)
			}
		})
		if got, err := e.retryableFailure(th.ID, turn.ID); err == nil || errors.Is(err, ErrNoFailedTurn) || got != nil || e.RetryableFailureID(th.ID, nil) != "" {
			t.Errorf("unverified input allowed or error lost for %s: %v", ddl, err)
		}
	}
}
