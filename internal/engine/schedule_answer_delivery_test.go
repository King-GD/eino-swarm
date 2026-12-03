package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/schema"
)

// Cold recovery must work even after the exhausted candidate's private
// transcript ceases to own execution. It has no reason to retry that prose.
func TestInvalidScheduleDeliverySurvivesColdRecovery(t *testing.T) {
	for _, mode := range []struct {
		name     string
		delivery scheduleAnswerDelivery
		final    string
		calls    int32
	}{
		{"ordinary", scheduleDeliveryNormal, timingFixtureAnswer, 1},
		{"already-rewritten", scheduleDeliveryRewrite, scheduleAnswerFallbackEN, 0},
	} {
		t.Run(mode.name, func(t *testing.T) {
			e, managers, checks := newScheduleAnswerTimingFixture(t, 1, 1, func(w http.ResponseWriter, _ *http.Request, _ int32) {
				writeContextFlowReply(w, false, map[string]any{"content": `{"claims":[]}`}, "stop")
			})
			th, err := e.CreateThread("Recover the verified result", "", "")
			if err != nil {
				t.Fatal(err)
			}
			turn := mustStoredTurn(t, e, th.ID, store.Turn{UserText: "Inspect the current state."})
			reg := swarm.NewRegistry()
			_, release := ownManagerTestFixture(context.Background(), e.runtimeFor(th.ID), turn.ID, reg)
			const private = "The deferred claim was private."
			const id = "invalid-before-recovery"
			row, failure := e.savePendingScheduleAnswer(turn, "answer", id, pendingScheduleAnswer{
				AnswerID: id, Text: []string{private}, Final: private, Delivery: mode.delivery,
				Transcript: []*schema.Message{schema.UserMessage(turn.UserText), markPendingAnswer(schema.AssistantMessage(private, nil), id)},
			})
			release()
			reg.Close()
			if failure != nil {
				t.Fatal(failure)
			}
			if err := e.store.SetScheduleAnswerRecovery(row.ID, 3, 0, 3, time.Now().Add(time.Hour), true); err != nil {
				t.Fatal(err)
			}
			e.Shutdown()
			if err := e.store.Close(); err != nil {
				t.Fatal(err)
			}
			next := openRestartReplayEngine(t, e.cfg)
			next.sessions.stop() // This fixture counts model calls during turn recovery.
			if count, err := next.ResumeOrphanedTurns(); count != 1 || err != nil {
				t.Fatalf("resume=%d error=%v", count, err)
			}
			defer func() { _ = next.Interrupt(th.ID) }()
			got := waitForTurn(t, next, turn.ID)
			if got.Status != store.TurnDone || got.Final != mode.final || managers.Load() != mode.calls || checks.Load() != mode.calls {
				t.Fatalf("recovery produced %+v, %d manager and %d policy calls", got, managers.Load(), checks.Load())
			}
			events, err := next.store.ListTurnEvents(turn.ID)
			if err != nil {
				t.Fatal(err)
			}
			for _, event := range events {
				if event.Kind == KindMaxIterations || strings.Contains(event.Text, private) {
					t.Fatalf("cold recovery published old prose or a pause: %+v", event)
				}
			}
		})
	}
}

func TestScheduleDeliveryFallbackUsesOnlyFixedHostText(t *testing.T) {
	for _, tc := range []struct {
		name, locale, input, want string
		history                   bool
	}{
		{"english", config.LocaleEn, "检查", scheduleAnswerFallbackEN, false},
		{"chinese", config.LocaleZh, "Inspect", scheduleAnswerFallbackZH, false},
		{"system", config.LocaleSystem, "检查", scheduleAnswerFallbackZH, false},
		{"history", config.LocaleSystem, "Inspect", config.LocaleEn, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newTestEngine(t)
			e.cfg.UI.Locale = tc.locale
			b := newManagerAnswerBuffer(&accumulator{engine: e})
			result := b.scheduleFallback(&store.Turn{UserText: tc.input}, nil, tc.history)
			if tc.history {
				var report historyReportRequest
				if err := json.Unmarshal([]byte(result.Final), &report); err != nil || report.Version != 1 || report.Language != tc.want || len(report.Sources)+len(report.Proposals)+len(report.Questions) != 0 {
					t.Fatalf("fallback supplied unsupported history: %+v, %v", report, err)
				}
			} else if result.Final != tc.want {
				t.Fatalf("unexpected fallback %q", result.Final)
			}
			if len(result.Transcript) != 1 || len(b.complete) != 1 || result.Transcript[0].Content != result.Final || b.complete[0].Text != result.Final || b.complete[0].MessageID != b.id {
				t.Fatalf("fallback does not have a single consistent publication identity: %+v", result)
			}
		})
	}
}

func TestRestorationRejectsUntrustedScheduleFallback(t *testing.T) {
	for _, tc := range []struct {
		name, kind, text string
		delivery         scheduleAnswerDelivery
		max              bool
		history          *pendingHistoryReport
	}{
		{"model text posing as fallback", "answer", fixtureScheduleClaim, scheduleDeliveryFallback, false, nil},
		{"fallback marked as cap", "answer", scheduleAnswerFallbackEN, scheduleDeliveryFallback, true, nil},
		{"fallback claiming historical evidence", "answer", scheduleAnswerFallbackEN, scheduleDeliveryFallback, false, &pendingHistoryReport{Request: historyReportRequest{Questions: []string{fixtureScheduleClaim}}}},
		{"report posing as rewrite", "report", scheduleAnswerFallbackEN, scheduleDeliveryRewrite, false, nil},
		{"unknown delivery", "answer", scheduleAnswerFallbackEN, scheduleAnswerDelivery(3), false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			turn := &store.Turn{ID: "turn", ThreadID: "thread"}
			candidate := pendingScheduleAnswer{Version: 1, AnswerID: "candidate", Delivery: tc.delivery, MaxIterations: tc.max,
				Text: []string{tc.text}, Final: tc.text, Events: []store.Event{{Text: tc.text}}, HistoryReport: tc.history}
			body, err := json.Marshal(candidate)
			if err != nil {
				t.Fatal(err)
			}
			row := &store.PendingScheduleAnswer{ID: candidate.AnswerID, TurnID: turn.ID, ThreadID: turn.ThreadID, State: "pending", Kind: tc.kind, Payload: string(body)}
			if got, failure := decodeRestoredScheduleAnswer(turn, row); got != nil || failure == nil || failure.Cause == nil || failure.Cause.Error() != "invalid private answer delivery" {
				t.Fatalf("unsupported fallback restored: %+v %v", got, failure)
			}
		})
	}
}

func TestScheduleAnswerRewriteSupersessionKeepsHumanInput(t *testing.T) {
	human := withMessageSource(schema.UserMessage(scheduleAnswerRewriteCue), store.MessageSourceHuman)
	tool := schema.ToolMessage("Original result", "original-tool")
	input := []*schema.Message{tool, runtimeUserMessage(scheduleAnswerRewriteCue), human}
	got := withoutScheduleAnswerRewriteCue(input)
	if len(got) != 2 || got[0] != tool || got[1] != human || input[1] == human {
		t.Fatalf("superseding the fallback changed human or tool evidence: %+v", got)
	}
}
