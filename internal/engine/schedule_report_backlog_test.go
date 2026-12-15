package engine

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

// Persist the rows an older engine created before yielding to its verifier.
// The same check through two separate executables lives in cmd/zwai.
func legacyReportBacklog(t *testing.T, e *Engine, finding string, count int) (*store.Turn, *swarm.Registry) {
	t.Helper()
	th, err := e.CreateThread("recover pending reports", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := mustStoredTurn(t, e, th.ID, store.Turn{ScheduleContinue: true})
	reg := swarm.NewRegistry()
	t.Cleanup(reg.Close)
	_, release := ownManagerTestFixture(t.Context(), e.runtimeFor(th.ID), turn.ID, reg)
	t.Cleanup(release)
	for i := range count {
		call := fmt.Sprintf("original-%d", i)
		record := func(kind, text string) store.Event {
			return store.Event{ThreadID: th.ID, TurnID: turn.ID, AgentID: swarm.DefaultManagerID, Kind: kind, Text: text}
		}
		intent := record(KindScheduleReport, fmt.Sprintf(`{"findings":%q,"quiet":false}`, finding))
		request := record(swarm.NotifyToolCall.String(), fmt.Sprintf(`%s({"findings":%q})`, ToolReportSchedule, finding))
		result := record(swarm.NotifyToolResult.String(), `{"ok":true,"report_pending":true,"quiet":false,"armed_this_turn":false}`)
		request.ToolCallID, result.ToolCallID = call, call
		id := turn.ID + ":" + call
		if err := e.store.AppendEvent(&request); err != nil {
			t.Fatal(err)
		}
		if _, failure := e.savePendingScheduleAnswer(turn, "report", id, pendingScheduleAnswer{
			AnswerID: id, Events: []store.Event{intent}, ToolResult: result.Text, ToolCallID: call, Text: []string{finding},
		}); failure != nil {
			t.Fatal(failure)
		}
		if err := e.store.AppendEvent(&result); err != nil {
			t.Fatal(err)
		}
	}
	return turn, reg
}

func assertLegacyReportDecisions(t *testing.T, e *Engine, turn *store.Turn, published int, expected ...string) {
	t.Helper()
	rows, err := e.store.ListPendingScheduleAnswers(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	var states []string
	for _, row := range rows {
		states = append(states, row.State)
	}
	events, err := e.store.ListTurnEvents(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	reports, receipts := 0, 0
	for _, ev := range events {
		switch ev.Kind {
		case KindScheduleReport:
			reports++
		case swarm.NotifyToolResult.String():
			receipts++
		}
	}
	if reports != published || receipts != len(expected) || !slices.Equal(states, expected) {
		t.Fatalf("published=%d retained=%d decisions=%v, want %d/%d/%v", reports, receipts, states, published, len(expected), expected)
	}
}

func TestReportBacklogSharesOneVerdictAndRetainsAllOriginalDecisions(t *testing.T) {
	for _, mode := range []string{"accept", "supersede", "defer", "rollback", "independent recovery", "missing receipt"} {
		t.Run(mode, func(t *testing.T) {
			e, managers, checks := newScheduleAnswerTimingFixture(t, 40, 1, func(w http.ResponseWriter, _ *http.Request, _ int32) {
				if mode == "defer" {
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				writeContextFlowReply(w, false, map[string]any{"content": `{"claims":[]}`}, "stop")
			})
			turn, reg := legacyReportBacklog(t, e, timingFixtureAnswer, 3)
			wantChecks, wantPublished := int32(1), 1
			states := []string{"accepted", "accepted", "accepted"}
			var wantFailure string
			switch mode {
			case "supersede":
				reg.SteerManager("New guidance")
				states, wantPublished, wantFailure = []string{"rejected", "rejected", "rejected"}, 0, "answer_superseded"
			case "defer", "independent recovery":
				id := turn.ID + ":original-1"
				wantChecks, wantPublished = 2, 2
				if mode == "defer" {
					id = turn.ID + ":original-0"
					wantChecks, wantPublished, wantFailure = 1, 0, "classification_deferred"
					states = []string{"deferred", "rejected", "rejected"}
				}
				n := config.DefaultScheduleAnswerFailures - 1
				if err := e.store.SetScheduleAnswerRecovery(id, n, n, 0, time.Time{}, false); err != nil {
					t.Fatal(err)
				}
			case "rollback":
				if err := e.store.DB().Exec(`CREATE TRIGGER refuse_last_decision BEFORE UPDATE OF state ON pending_schedule_answers
					WHEN NEW.state='accepted' AND NEW.id LIKE '%:original-2' BEGIN SELECT RAISE(ABORT, 'refused'); END`).Error; err != nil {
					t.Fatal(err)
				}
				states, wantPublished, wantFailure = []string{"pending", "pending", "pending"}, 0, "answer_storage_failed"
			case "missing receipt":
				var fault atomic.Bool
				if err := e.store.DB().Callback().Query().Before("gorm:query").Register("unavailable_backlog_evidence", func(tx *gorm.DB) {
					if tx.Statement.Table == "events" && fault.CompareAndSwap(false, true) {
						tx.AddError(errors.New("events unavailable"))
					}
				}); err != nil {
					t.Fatal(err)
				}
				states = []string{"pending", "pending", "pending"}
				wantChecks, wantPublished, wantFailure = 0, 0, "answer_storage_failed"
			}
			rt := e.runtimeFor(turn.ThreadID)
			failure := rt.admitPendingScheduleReports(t.Context(), turn)
			if (failure != nil) != (wantFailure != "") || failure != nil && failure.Code != wantFailure {
				t.Fatalf("failure=%+v want=%q", failure, wantFailure)
			}
			if mode != "rollback" && mode != "missing receipt" {
				if again := rt.admitPendingScheduleReports(t.Context(), turn); again != nil {
					t.Fatalf("reopened completed report: %v", again)
				}
			}
			if managers.Load() != 0 || checks.Load() != wantChecks {
				t.Fatalf("managers=%d verifications=%d want 0/%d", managers.Load(), checks.Load(), wantChecks)
			}
			assertLegacyReportDecisions(t, e, turn, wantPublished, states...)
		})
	}
}

func TestUnsupportedReportBacklogCannotPublishOrConsumeAnotherBudget(t *testing.T) {
	e, managers, checks := newScheduleAnswerFixture(t, "no-call", false)
	turn, _ := legacyReportBacklog(t, e, fixtureScheduleClaim, 3)
	failure := e.runtimeFor(turn.ThreadID).admitPendingScheduleReports(t.Context(), turn)
	if failure == nil || failure.Code != "no_matching_schedule" || managers.Load() != 0 || checks.Load() != 1 {
		t.Fatalf("failure=%+v managers=%d verifications=%d", failure, managers.Load(), checks.Load())
	}
	assertLegacyReportDecisions(t, e, turn, 0, "rejected", "rejected", "rejected")
}

// Matching private ordinals and text alone cannot establish a sequence.
// A real action, an intervening observation or an incomplete trace splits it.
func TestReportBacklogDoesNotMergeAcrossWorkOrDifferentActions(t *testing.T) {
	call := func(id, args string) store.Event {
		return store.Event{Kind: swarm.NotifyToolCall.String(), ToolCallID: id, AgentID: swarm.DefaultManagerID, Text: ToolReportSchedule + "(" + args + ")"}
	}
	args := `{"findings":"A","next_in_s":120}`
	first, second := call("a", args), call("b", args)
	ok := store.Event{Kind: swarm.NotifyToolResult.String(), ToolCallID: "a", Text: `{"ok":true,"report_pending":true}`}
	next := ok
	next.ToolCallID = "b"
	bad := ok
	bad.Err = "interrupted"
	worker := first
	worker.AgentID = "worker"
	refusal := ok
	refusal.Text = `{"ok":false,"report_pending":true}`
	for _, tc := range []struct {
		name   string
		events []store.Event
		want   string
	}{
		{"consecutive", []store.Event{first, {Kind: KindSchedule}, ok, {Kind: swarm.NotifyGenerationCompleted.String()}, {Kind: swarm.NotifyGenerationStarted.String()}, {Kind: KindReasoning}, second, next}, "a"},
		{"parallel", []store.Event{first, second, ok, next}, ""},
		{"different interval", []store.Event{first, ok, call("b", `{"findings":"A","next_in_s":90}`), next}, ""},
		{"different cancellation", []store.Event{first, ok, call("b", `{"findings":"A","keep":false}`), next}, ""},
		{"steer", []store.Event{first, ok, {Kind: KindSteer}, second, next}, ""},
		{"outside schedule edit", []store.Event{first, ok, {Kind: KindSchedule}, second, next}, ""},
		{"another tool", []store.Event{first, ok, {Kind: swarm.NotifyToolCall.String(), ToolCallID: "work", Text: "read({})"}, second, next}, ""},
		{"worker", []store.Event{worker, ok, second, next}, ""},
		{"error", []store.Event{first, bad, second, next}, ""},
		{"refusal", []store.Event{first, refusal, second, next}, ""},
		{"truncated", []store.Event{call("a", "{"), ok, call("b", "{"), next}, ""},
		{"no receipt", []store.Event{first, ok, second}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := consecutiveReportCalls(tc.events)["b"].previous; got != tc.want {
				t.Fatalf("predecessor=%q want %q", got, tc.want)
			}
		})
	}
}
