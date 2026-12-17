package engine

import (
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/schema"
	"gorm.io/gorm"
)

func TestScheduledResultPromptUsesOneOutputShape(t *testing.T) {
	// Following a claims-only example on a tool-free scheduled answer
	// would exhaust the private retry budget even for a valid result.
	for _, example := range []string{`{"claims":[]}`, `{"claims":[...]}`} {
		if strings.Contains(scheduledResultPrompt, example) {
			t.Errorf("scheduled policy requests incompatible output %s", example)
		}
	}
	if strings.Contains(scheduleAnswerPrompt, `"scheduled_result"`) || !strings.Contains(scheduledResultPrompt, `"scheduled_result":"preamble_only"`) || !strings.Contains(scheduledResultPrompt, `"scheduled_result":"answer"`) {
		t.Fatal("the extra verdict belongs only to the scheduled result protocol")
	}
}

func TestScheduledResultRequiresOneUnambiguousVerdict(t *testing.T) {
	const claim = `{"stance":"affirmed","temporal":"current","attribution":"assistant","quote":"future check","scope":"unspecified","new":true,"every_s":90}`
	for _, tc := range []struct {
		name, body string
		ordinary   bool
		code       string
	}{
		{"non-object", `[]`, false, "classification_invalid"},
		{"incomplete object", `{"claims":[]`, false, "classification_invalid"},
		{"truncated verdict", `{"claims":[],"scheduled_result":"prea`, false, "classification_invalid"},
		{"wrong claims type", `{"claims":{},"scheduled_result":"answer"}`, false, "classification_invalid"},
		{"no claim", `{"claims":[],"scheduled_result":"answer"}`, false, ""},
		{"explicit", `{"claims":[],"scheduled_result":"preamble_only"}`, false, scheduledPreambleReason},
		{"ordinary", `{"claims":[],"scheduled_result":"preamble_only"}`, true, "classification_invalid"},
		{"ambiguous", `{"claims":[],"scheduled_result":"unknown"}`, false, "classification_invalid"},
		{"null", `{"claims":[],"scheduled_result":null}`, false, "classification_invalid"},
		{"missing", `{"claims":[]}`, false, "classification_invalid"},
		{"type", `{"claims":[],"scheduled_result":true}`, false, "classification_invalid"},
		{"duplicate", `{"claims":[],"scheduled_result":"answer","scheduled_result":"preamble_only"}`, false, "classification_invalid"},
		{"contradicts claim", `{"claims":[` + claim + `],"scheduled_result":"preamble_only"}`, false, "classification_invalid"},
		{"shadowed claim", `{"claims":[` + claim + `],"claims":[],"scheduled_result":"preamble_only"}`, false, "classification_invalid"},
		{"valid claim", `{"claims":[` + claim + `],"scheduled_result":"answer"}`, false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := decodeScheduleClassification(schema.AssistantMessage(tc.body, nil), []string{"future check"}, !tc.ordinary)
			var failure *scheduleAnswerError
			if tc.code == "" {
				if err != nil || (len(got) == 1) != (tc.name == "valid claim") {
					t.Fatalf("claims=%v err=%v", got, err)
				}
			} else if !errors.As(err, &failure) || failure.Code != tc.code || len(got) != 0 {
				t.Fatalf("claims=%v failure=%+v", got, failure)
			}
		})
	}
}

func TestScheduledResultReceiptQueryFailureIsNotAPreamble(t *testing.T) {
	const candidate = "The review is finished."
	e, f := newScheduledResultEngine(t, func(w http.ResponseWriter, _ int, req scheduleCompletionRequest) {
		writeContextFlowReply(w, req.Stream, map[string]any{"content": candidate}, "stop")
	}, func(_ int, _ scheduleCompletionRequest) string {
		return `{"claims":[],"scheduled_result":"preamble_only"}`
	})
	var refused atomic.Bool
	cause := errors.New("private evidence read failure")
	if err := e.Store().DB().Callback().Row().Before("gorm:row").Register("test:scheduled-result-missing-evidence", func(tx *gorm.DB) {
		if tx.Statement.Table == "events" && len(tx.Statement.Selects) == 1 && tx.Statement.Selects[0] == "1" && refused.CompareAndSwap(false, true) {
			_ = tx.AddError(cause)
		}
	}); err != nil {
		t.Fatal(err)
	}
	_, turn := startScheduleCompletionTurn(t, e, "automatic")
	got := waitForTurn(t, e, turn.ID)
	run := waitForScheduleRun(t, e, turn.ScheduleRunID)
	if !refused.Load() || got.Status != store.TurnError || got.Final != "" || !strings.Contains(got.Error, "scheduled_result_unavailable") ||
		strings.Contains(got.Error, cause.Error()) || run.PreambleStreak != 0 || run.Status != store.ScheduleRunError || len(f.checks()) != 0 ||
		strings.Contains(replayDump(t, e, turn.ThreadID), candidate) {
		t.Fatalf("refused=%t status=%s err=%q run=%+v reviews=%d", refused.Load(), got.Status, got.Error, run, len(f.checks()))
	}
	if got := e.noteScheduledPreamble(turn, errors.New(scheduledPreambleReason), "failure"); got != "failure" {
		t.Fatalf("untyped failure=%q", got)
	}
}

func TestScheduledResultDeferredEvidenceFailureCannotRenewManager(t *testing.T) {
	e, f := newScheduledResultEngine(t, func(w http.ResponseWriter, _ int, req scheduleCompletionRequest) {
		writeContextFlowReply(w, req.Stream, map[string]any{"content": "Current state recorded."}, "stop")
	}, func(_ int, _ scheduleCompletionRequest) string { return `{"claims":[]}` })
	useEngineBackoffClock(t, e)
	var refusals atomic.Int32
	if err := e.Store().DB().Callback().Row().Before("gorm:row").Register("test:deferred-check-missing-evidence", func(tx *gorm.DB) {
		if tx.Statement.Table == "events" && len(tx.Statement.Selects) == 1 && tx.Statement.Selects[0] == "1" && len(f.checks()) > 0 {
			refusals.Add(1)
			_ = tx.AddError(errors.New("execution records unavailable"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	_, turn := startScheduleCompletionTurn(t, e, "automatic")
	defer func() { _ = e.Interrupt(turn.ThreadID) }()
	waitRestartState(t, func() bool {
		s := e.Status(turn.ThreadID)
		return !s.Running || s.AwaitingContinue || len(f.snapshot()) > 1
	})
	if s := e.Status(turn.ThreadID); s.Running || s.AwaitingContinue {
		t.Fatalf("unexpected deferred action after evidence failure: waiting=%t", s.AwaitingContinue)
	}
	got := waitForTurn(t, e, turn.ID)
	run := waitForScheduleRun(t, e, turn.ScheduleRunID)
	if got.Status != store.TurnError || !strings.Contains(got.Error, "scheduled_result_unavailable") || run.PreambleStreak != 0 || refusals.Load() != 1 || len(f.snapshot()) != 1 || len(f.checks()) != config.DefaultScheduleAnswerInvalids {
		t.Fatalf("status=%q err=%q refusals=%d calls=%d reviews=%d", got.Status, got.Error, refusals.Load(), len(f.snapshot()), len(f.checks()))
	}
}
