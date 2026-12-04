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
		{"english", config.LocaleEn, "检查", "The system couldn’t publish the final answer after its scheduling check failed.", false},
		{"chinese", config.LocaleZh, "Inspect", "调度声明校验未能完成，本轮最终答复未发布。", false},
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

func TestRestoreHostScheduleFallbackFromBeforeCopyChange(t *testing.T) {
	for _, text := range []string{"I don’t have enough verified information to give a complete answer.", "目前能确认的信息不足以给出完整答复。"} {
		turn := &store.Turn{ID: "turn", ThreadID: "thread"}
		candidate := pendingScheduleAnswer{Version: 1, AnswerID: "candidate", Delivery: scheduleDeliveryFallback,
			Text: []string{text}, Final: text, Events: []store.Event{{
				ThreadID: turn.ThreadID, TurnID: turn.ID, AgentID: swarm.DefaultManagerID, Kind: swarm.NotifyAgentMessage.String(), Text: text,
			}}}
		body, err := json.Marshal(candidate)
		if err != nil {
			t.Fatal(err)
		}
		row := &store.PendingScheduleAnswer{ID: candidate.AnswerID, TurnID: turn.ID, ThreadID: turn.ThreadID, State: "pending", Kind: "answer", Payload: string(body)}
		if got, failure := decodeRestoredScheduleAnswer(turn, row); failure != nil || got == nil || got.Final != text {
			t.Fatalf("old host fallback no longer restores: %+v %v", got, failure)
		}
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

func TestScheduleAnswerRewriteDetachesPrivateIdentityFromCheckpointEvidence(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("Rewrite from checkpoint evidence", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := mustStoredTurn(t, e, th.ID, store.Turn{UserText: "Inspect the current state."})
	const callID, oldID = "checkpoint-call", "superseded-answer"
	const private = "Discarded candidate prose."
	const receipt = "The file is present."
	if err := e.store.AppendEvent(&store.Event{
		ThreadID: th.ID, TurnID: turn.ID, Kind: swarm.NotifyToolResult.String(),
		AgentID: swarm.DefaultManagerID, ToolCallID: callID, Text: receipt,
	}); err != nil {
		t.Fatal(err)
	}
	question := schema.UserMessage(turn.UserText)
	verified := schema.AssistantMessage("Previously admitted answer.", nil)
	evidence := markPendingAnswer(schema.AssistantMessage(private, []schema.ToolCall{{ID: callID}}), oldID)
	evidence.ReasoningContent = "Inspect the tool receipt."
	evidence.Extra["responses_output"] = json.RawMessage(`[
		{"type":"reasoning","id":"original-reasoning","encrypted_content":"opaque"},
		{"type":"message","id":"old-prose","content":[{"type":"output_text","text":"` + private + `"}]}
	]`)
	prose := markPendingAnswer(schema.AssistantMessage(private, nil), oldID)
	checkpoint := []*schema.Message{question, verified, evidence, schema.ToolMessage("Old provisional result.", callID), prose}
	before, err := json.Marshal(checkpoint)
	if err != nil {
		t.Fatal(err)
	}

	input := e.runtimeFor(th.ID).rewriteScheduleInput(turn, swarm.RunResult{}, checkpoint)
	if len(input) != 5 || input[0] != question || input[1] != verified ||
		input[3].Role != schema.Tool || input[3].ToolCallID != callID || input[3].Content != receipt ||
		!isRuntimeMessage(input[4]) || input[4].Content != scheduleAnswerRewriteCue {
		t.Fatalf("rewrite lost admitted history or its durable tool receipt: %+v", input)
	}
	retained := input[2]
	if retained == evidence || retained.Content != "" || retained.ReasoningContent != evidence.ReasoningContent ||
		len(retained.ToolCalls) != 1 || retained.ToolCalls[0].ID != callID || retained.Extra[pendingScheduleAnswerKey] != nil {
		t.Fatalf("rewrite retained the old candidate or lost its structured evidence: %+v", retained)
	}
	raw, err := json.Marshal(retained.Extra["responses_output"])
	if err != nil || !strings.Contains(string(raw), "original-reasoning") || strings.Contains(string(raw), private) {
		t.Fatalf("rewrite lost provider reasoning or retained private prose: %s, %v", raw, err)
	}
	after, err := json.Marshal(checkpoint)
	if err != nil || string(after) != string(before) {
		t.Fatalf("rewrite mutated the checkpoint: %s, %v", after, err)
	}
}
