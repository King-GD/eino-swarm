package engine

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"
)

func failedHumanTurn(t *testing.T, e *Engine, threadID string, patch func(*store.Turn)) *store.Turn {
	t.Helper()
	turn := &store.Turn{ThreadID: threadID, UserText: "Inspect the assigned work.", Status: store.TurnRunning}
	if patch != nil {
		patch(turn)
	}
	if err := e.Store().CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	if err := e.Store().FinishTurn(turn.ID, store.TurnError, "", "the service refused"); err != nil {
		t.Fatal(err)
	}
	return turn
}

func TestRetryFailedTurnRefusesAnythingButTheLatestHumanFailure(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("retry refusal", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.RetryFailedTurn(th.ID, "tn_missing"); !errors.Is(err, ErrNoFailedTurn) {
		t.Fatalf("empty conversation: %v", err)
	}
	if _, err := e.RetryFailedTurn("missing", "tn_missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing conversation: %v", err)
	}

	failed := failedHumanTurn(t, e, th.ID, nil)
	if _, err := e.RetryFailedTurn(th.ID, "tn_other"); !errors.Is(err, ErrNoFailedTurn) {
		t.Fatalf("wrong turn: %v", err)
	}
	blank := failedHumanTurn(t, e, th.ID, func(turn *store.Turn) { turn.UserText = "   " })
	if _, err := e.RetryFailedTurn(th.ID, blank.ID); !errors.Is(err, ErrNoFailedTurn) {
		t.Fatalf("failure without stored input: %v", err)
	}
	if got, err := e.Store().GetTurn(blank.ID); err != nil || got.Status != store.TurnError {
		t.Fatalf("refusal reopened the turn: %+v, %v", got, err)
	}

	for _, patch := range []func(*store.Turn){
		func(turn *store.Turn) { turn.GoalContinue = true },
		func(turn *store.Turn) { turn.ScheduleContinue = true },
		func(turn *store.Turn) { turn.ScheduleRunID = "run" },
	} {
		automatic := failedHumanTurn(t, e, th.ID, patch)
		if _, err := e.RetryFailedTurn(th.ID, automatic.ID); !errors.Is(err, ErrNoFailedTurn) {
			t.Fatalf("automatic failure was continuable: %v", err)
		}
	}

	cancelled := &store.Turn{ThreadID: th.ID, UserText: "Inspect the assigned work.", Status: store.TurnRunning}
	if err := e.Store().CreateTurn(cancelled); err != nil {
		t.Fatal(err)
	}
	if err := e.Store().FinishTurn(cancelled.ID, store.TurnCancelled, "", "interrupted"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.RetryFailedTurn(th.ID, cancelled.ID); !errors.Is(err, ErrNoFailedTurn) {
		t.Fatalf("cancelled turn: %v", err)
	}

	done := &store.Turn{ThreadID: th.ID, UserText: "A later request.", Status: store.TurnRunning}
	if err := e.Store().CreateTurn(done); err != nil {
		t.Fatal(err)
	}
	if err := e.Store().FinishTurn(done.ID, store.TurnDone, "answered", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := e.RetryFailedTurn(th.ID, failed.ID); !errors.Is(err, ErrNoFailedTurn) {
		t.Fatalf("older failure after a later turn: %v", err)
	}
	if got, err := e.Store().GetTurn(failed.ID); err != nil || got.Status != store.TurnError {
		t.Fatalf("older failure changed: %+v, %v", got, err)
	}
}

func TestRetryFailedTurnStaysFailedWhileTheConversationIsBusy(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("retry busy", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := failedHumanTurn(t, e, th.ID, nil)
	if err := e.Store().AppendMessages(th.ID, turn.ID, []store.Message{
		{Role: string(schema.User), Content: turn.UserText},
	}); err != nil {
		t.Fatal(err)
	}
	rt := e.runtimeFor(th.ID)
	rt.mu.Lock()
	rt.running = true
	rt.mu.Unlock()

	if _, err := e.RetryFailedTurn(th.ID, turn.ID); !errors.Is(err, ErrBusy) {
		t.Fatalf("busy conversation: %v", err)
	}
	got, err := e.Store().GetTurn(turn.ID)
	if err != nil || got.Status != store.TurnError || got.EndedAt == nil {
		t.Fatalf("busy retry reopened the failure: %+v, %v", got, err)
	}
}

// A retry is recoverable only when its marker and the reopened row commit
// together. A skipped insert must not reach a subscriber or start a model.
func TestRetryFailedTurnWaitsForADurableContinuation(t *testing.T) {
	e, wire := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, req scheduleCompletionRequest) {
		if step == 1 {
			http.Error(w, `{"error":{"message":"refused","type":"invalid_request_error"}}`, http.StatusUnauthorized)
			return
		}
		writeContextFlowReply(w, req.Stream, map[string]any{"content": "Recovered."}, "stop")
	})
	e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false
	e.cfg.Swarm.ComposerPredictions = false
	th, err := e.CreateThread("Retry admission", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := e.StartTurn(th.ID, "Inspect the current state.")
	if err != nil {
		t.Fatal(err)
	}
	failed := waitForTurn(t, e, turn.ID)
	waitSettled(t, e, th.ID)
	if failed.Status != store.TurnError || failed.EndedAt == nil || len(wire.snapshot()) != 1 {
		t.Fatalf("initial turn status=%s manager requests=%d", failed.Status, len(wire.snapshot()))
	}
	sub := e.Subscribe(th.ID)
	defer sub.Close()
	for _, trigger := range []string{
		"BEFORE INSERT ON events WHEN NEW.kind='failure_continued' BEGIN SELECT RAISE(IGNORE); END",
		"BEFORE INSERT ON events WHEN NEW.kind='failure_continued' BEGIN SELECT RAISE(ABORT, 'retry failed'); END",
		"BEFORE UPDATE ON turns WHEN NEW.status='running' BEGIN SELECT RAISE(IGNORE); END",
	} {
		if err := e.Store().DB().Exec("CREATE TRIGGER refuse_retry " + trigger).Error; err != nil {
			t.Fatal(err)
		}
		if got, err := e.RetryFailedTurn(th.ID, turn.ID); err == nil || got != nil {
			t.Fatalf("admitted a retry without its receipt: turn=%v err=%v", got != nil, err)
		}
		saved, err := e.Store().GetTurn(turn.ID)
		if err != nil || saved.Status != store.TurnError || saved.Error != failed.Error || saved.EndedAt == nil || !saved.EndedAt.Equal(*failed.EndedAt) ||
			e.Status(th.ID).Running || len(wire.snapshot()) != 1 {
			t.Fatalf("refused retry changed the failed turn: %+v err=%v manager requests=%d", saved, err, len(wire.snapshot()))
		}
		select {
		case ev := <-sub.C:
			t.Fatalf("refused retry announced %q", ev.Kind)
		default:
		}
		if err := e.Store().DB().Exec("DROP TRIGGER refuse_retry").Error; err != nil {
			t.Fatal(err)
		}
	}
	if got, err := e.RetryFailedTurn(th.ID, turn.ID); err != nil || got.ID != turn.ID || got.Status != store.TurnRunning {
		t.Fatalf("retry after storage recovery: %+v %v", got, err)
	}
	select {
	case ev := <-sub.C:
		if ev.Kind != KindFailureContinued || ev.Seq <= 0 || ev.TurnID != turn.ID {
			t.Fatalf("first event on retry: %+v", ev)
		}
		row, err := e.Store().GetEvent(th.ID, ev.Seq)
		if err != nil || row.Kind != ev.Kind || row.TurnID != turn.ID || row.Text != failureContinuedNotice {
			t.Fatalf("retry receipt did not survive: %+v %v", row, err)
		}
	default:
		t.Fatal("retry returned before publishing its durable receipt")
	}
	if got := waitForTurn(t, e, turn.ID); got.Status != store.TurnDone || len(wire.snapshot()) != 2 {
		t.Fatalf("successful retry status=%s manager requests=%d", got.Status, len(wire.snapshot()))
	}
	events, err := e.Store().ListTurnEvents(turn.ID)
	if err != nil || countKind(events, KindFailureContinued) != 1 || countKind(events, KindUser) != 1 {
		t.Fatalf("retry duplicated its marker or original input: %v %v", events, err)
	}
}

func TestFailureRetryKeepsStoredToolProgressAndDropsAnUnpairedCall(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("retry context", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := failedHumanTurn(t, e, th.ID, nil)
	done := toolCallJSON(t, "done-call", "exec", `{"command":"printf ok"}`)
	orphan := toolCallJSON(t, "orphan-call", "exec", `{"command":"printf again"}`)
	if err := e.Store().AppendMessages(th.ID, turn.ID, []store.Message{
		{Role: string(schema.User), Content: turn.UserText},
		{Role: string(schema.Assistant), ToolCalls: done},
		{Role: string(schema.Tool), Content: "committed receipt", ToolCallID: "done-call"},
		{Role: string(schema.Assistant), ToolCalls: orphan},
	}); err != nil {
		t.Fatal(err)
	}
	messages, err := e.failureRetryMessages(turn)
	if err != nil {
		t.Fatal(err)
	}
	if got := userContents(messages); len(got) != 1 || got[0] != turn.UserText {
		t.Fatalf("user text = %#v", got)
	}
	if !failureRetryHasResult(messages, "done-call", "committed receipt") || hasToolID(messages, "orphan-call") {
		t.Fatalf("tool progress was not preserved: %#v", describeMessages(messages))
	}
	for _, message := range messages {
		if message != nil && message.Role == schema.User && (message.Content == resumeCue || message.Content == failureContinuedNotice) {
			t.Fatalf("continuation invented a user cue: %q", message.Content)
		}
	}

	fallback := failedHumanTurn(t, e, th.ID, func(row *store.Turn) { row.UserText = "Stored only on the turn." })
	messages, err = e.failureRetryMessages(fallback)
	if err != nil {
		t.Fatal(err)
	}
	if got := userContents(messages); len(got) != 2 || got[0] != turn.UserText || got[1] != "Stored only on the turn." {
		t.Fatalf("missing user row was not restored once: %#v", got)
	}
}

func toolCallJSON(t *testing.T, id, name, args string) string {
	t.Helper()
	raw, err := json.Marshal([]schema.ToolCall{{
		ID: id, Type: "function", Function: schema.FunctionCall{Name: name, Arguments: args},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func userContents(messages []adk.Message) []string {
	var out []string
	for _, message := range messages {
		if message != nil && message.Role == schema.User {
			out = append(out, message.Content)
		}
	}
	return out
}

func failureRetryHasResult(messages []adk.Message, id, text string) bool {
	for _, message := range messages {
		if message != nil && message.Role == schema.Tool && message.ToolCallID == id && strings.Contains(message.Content, text) {
			return true
		}
	}
	return false
}

func hasToolID(messages []adk.Message, id string) bool {
	for _, message := range messages {
		if message == nil {
			continue
		}
		if message.ToolCallID == id {
			return true
		}
		for _, call := range message.ToolCalls {
			if call.ID == id {
				return true
			}
		}
	}
	return false
}

func describeMessages(messages []adk.Message) []string {
	out := make([]string, 0, len(messages))
	for _, message := range messages {
		if message == nil {
			out = append(out, "<nil>")
			continue
		}
		out = append(out, string(message.Role)+":"+message.Content+":"+message.ToolCallID)
	}
	return out
}

func TestPhoneFailureRetryHintUsesTheLatestHumanTurn(t *testing.T) {
	tests := []struct {
		name               string
		status             string
		failure            string
		text               string
		images             bool
		turnFlags          func(*store.Turn)
		suppressCompletion bool
		want               bool
	}{
		{name: "published failure before the turn row finishes", status: store.TurnRunning, text: "Inspect the saved evidence.", want: true},
		{name: "persisted image-only input", status: store.TurnError, images: true, want: true},
		{name: "missing input", status: store.TurnError},
		{name: "blank input", status: store.TurnError, text: "  "},
		{name: "human stop pending finalization", status: store.TurnRunning, text: "Inspect the saved evidence.", suppressCompletion: true},
		{name: "human stop", status: store.TurnCancelled, text: "Inspect the saved evidence.", suppressCompletion: true},
		{name: "historical filtered error", status: store.TurnError, text: "Review.", failure: "model API request failed: the model response was stopped by content filtering"},
		{name: "historical incomplete", status: store.TurnError, text: "Review.", failure: "the model service stopped the response because of content filtering"},
		{name: "ordinary error", status: store.TurnError, text: "Review.", failure: "model API request failed: content filtering service unavailable", want: true},
		{name: "gateway refusal", status: store.TurnError, text: "Inspect the saved evidence.", failure: modelRequestBlocked},
		{name: "goal continuation", status: store.TurnError, text: "Inspect the saved evidence.", turnFlags: func(t *store.Turn) { t.GoalContinue = true }},
		{name: "schedule continuation", status: store.TurnError, text: "Inspect the saved evidence.", turnFlags: func(t *store.Turn) { t.ScheduleContinue = true }},
		{name: "completed", status: store.TurnDone, text: "Inspect the saved evidence."},
	}
	e := newTestEngine(t)
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			th, err := e.CreateThread("Phone failure visibility", "", "")
			if err != nil {
				t.Fatal(err)
			}
			turn := store.Turn{ThreadID: th.ID, UserText: tc.text, Status: store.TurnRunning}
			if tc.turnFlags != nil {
				tc.turnFlags(&turn)
			}
			if err := e.Store().CreateTurn(&turn); err != nil {
				t.Fatal(err)
			}
			if tc.text != "" || tc.images {
				input := store.Event{ThreadID: th.ID, TurnID: turn.ID, Kind: KindUser, Text: tc.text}
				if tc.images {
					input.Images = []store.ImageRef{{ID: "saved-image"}}
				}
				if err := e.Store().AppendEvent(&input); err != nil {
					t.Fatal(err)
				}
			}
			failure := tc.failure
			if failure == "" {
				failure = "fixture model failure"
			}
			terminal := store.Event{ThreadID: th.ID, TurnID: turn.ID, Kind: "error", Err: failure, SuppressCompletion: tc.suppressCompletion}
			if err := e.Store().AppendEvent(&terminal); err != nil {
				t.Fatal(err)
			}
			if tc.status != store.TurnRunning {
				if err := e.Store().FinishTurn(turn.ID, tc.status, "", failure); err != nil {
					t.Fatal(err)
				}
			}
			want := ""
			if tc.want {
				want = turn.ID
			}
			for _, ev := range []*store.Event{nil, &terminal} {
				if got := e.RetryableFailureID(th.ID, ev); got != want {
					t.Fatalf("retry hint for terminal %t = %q, want %q", ev != nil, got, want)
				}
			}
			later := store.Turn{ThreadID: th.ID, Status: store.TurnRunning}
			if err := e.Store().CreateTurn(&later); err != nil {
				t.Fatal(err)
			}
			if got := e.RetryableFailureID(th.ID, &terminal); got != "" {
				t.Fatalf("an older failure displaced the newer turn: %q", got)
			}
		})
	}
}
