package engine

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

// Keep an accepted plan in the same turn but never turn it into a
// standing authorization. Older records can lack a message source.
func TestPriorImplementationCannotBecomeAHumanInstructionAfterFailure(t *testing.T) {
	e, requests := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, _ int, req scheduleCompletionRequest) {
		writeContextFlowReply(w, req.Stream, map[string]any{"content": "The latest question was answered."}, "stop")
	})
	e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false
	e.cfg.Swarm.AutoTitle = false
	e.cfg.Swarm.CompactKeepMessages = 1
	th, err := e.CreateThread("Earlier plan", "", "")
	if err != nil {
		t.Fatal(err)
	}
	const result = "Saved verification record."
	cue := PlanImplementText()
	for _, source := range []string{"", "plan"} {
		past := &store.Turn{ThreadID: th.ID, UserText: cue}
		if err := e.store.CreateTurn(past); err != nil {
			t.Fatal(err)
		}
		if err := e.store.AppendMessages(th.ID, past.ID, []store.Message{
			{Role: "user", Content: cue, Source: source},
			{Role: "assistant", Content: result},
			{Role: "user", Content: cue, Source: store.MessageSourceHuman},
		}); err != nil {
			t.Fatal(err)
		}
		if err := e.store.AppendEvent(&store.Event{ThreadID: th.ID, TurnID: past.ID, Kind: KindPlanImplemented, Text: planImplementedNotice}); err != nil {
			t.Fatal(err)
		}
		current, err := e.thisTurnMessages(past)
		if err != nil || len(current) != 3 || current[0].Content != cue || messageSource(current[0]) != "plan" || messageSource(current[2]) != store.MessageSourceHuman {
			t.Errorf("current turn lost its own implementation identity for %q: %v", source, err)
		}
		if err := e.store.FinishTurn(past.ID, store.TurnError, "", "prior failure"); err != nil {
			t.Fatal(err)
		}
	}
	check := func(kind, body string) {
		t.Helper()
		if n, m := strings.Count(body, cue), strings.Count(body, result); n != 2 || m != 2 {
			t.Errorf("%s contains %d user quotes and %d answers, want 2 of each", kind, n, m)
		}
	}
	check("decision", decisionInput(e, th.ID))
	next, err := e.StartTurn(th.ID, "Check the remaining items.")
	if err != nil {
		t.Fatal(err)
	}
	if got := waitForTurn(t, e, next.ID); got.Status != store.TurnDone {
		t.Fatal(got.Status, got.Error)
	}
	waitSettled(t, e, th.ID)
	actual := requests.snapshot()
	if len(actual) != 1 {
		t.Fatalf("unexpected model requests %d", len(actual))
	}
	check("next request", joinedContent(actual[0].Messages))
	previous := compactGenerate
	t.Cleanup(func() { compactGenerate = previous })
	var summary string
	compactGenerate = func(_ context.Context, _ model.BaseChatModel, input []*schema.Message) (*schema.Message, error) {
		summary = input[len(input)-1].Content
		return schema.AssistantMessage("The earlier work was incomplete. Two follow-up questions were recorded.", nil), nil
	}
	if _, err := e.CompactThread(th.ID); err != nil {
		t.Fatal(err)
	}
	check("summary input", summary)
	rows, err := e.store.ListMessages(th.ID)
	if err != nil {
		t.Fatal(err)
	}
	stored := 0
	for _, m := range rows {
		if m.Content == cue {
			stored++
		}
	}
	if stored != 4 {
		t.Fatal("historical approvals changed", stored)
	}
}

func TestCompactionCannotDescribeAnImplementationAsHumanInput(t *testing.T) {
	cue := PlanImplementText()
	user := withMessageSource(schema.UserMessage(cue), store.MessageSourceHuman)
	plan := withMessageSource(schema.UserMessage(cue), "plan")
	got := compactInputFromADK("", []*schema.Message{plan, user})
	if strings.Count(got, cue) != 1 {
		t.Error("live compaction misattributed approval")
	}
	rows := []store.Message{{Role: "user", Content: cue, Source: "plan"}, {Role: "user", Content: cue, Source: store.MessageSourceHuman}}
	if strings.Count(compactInput("", rows), cue) != 1 {
		t.Error("stored compaction misattributed approval")
	}
	if texts, _ := keepHumanSteers([]*schema.Message{plan, user}); len(texts) != 1 || texts[0] != cue {
		t.Error("new task acquired approval")
	}
}

func TestFailureToInspectLegacyApprovalDoesNotAuthorizeOrSilentlyEraseInput(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("Earlier approval", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := failedHumanTurn(t, e, th.ID, func(t *store.Turn) { t.UserText = PlanImplementText() })
	if err := e.store.AppendMessages(th.ID, turn.ID, []store.Message{{Role: "user", Content: turn.UserText}}); err != nil {
		t.Fatal(err)
	}
	if err := e.store.DB().Exec("ALTER TABLE events RENAME TO hidden_events").Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := e.store.DB().Exec("ALTER TABLE hidden_events RENAME TO events").Error; err != nil {
			t.Error(err)
		}
	})
	rows, err := e.store.ListMessages(th.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.withoutRuntimeRows(rows); err == nil {
		t.Error("ignored source failure")
	}
	if _, err := e.thisTurnMessages(turn); err == nil {
		t.Error("resumed without verifying source")
	}
	if decisionInput(e, th.ID) != "" {
		t.Error("unverified request used for a decision")
	}
}
