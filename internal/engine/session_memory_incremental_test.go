package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"gorm.io/gorm"
)

func TestSessionMemoryFactTurnsKeepTheLatestFirstAppearances(t *testing.T) {
	got := sessionMemoryFactTurns(map[string]int64{"old": 4, "second": 21, "third": 23, "fourth": 35, "latest": 37})
	if !slices.Equal(got, []string{"second", "third", "fourth", "latest"}) {
		t.Fatalf("unexpected worker-evidence turns: %v", got)
	}
}

func TestSessionMemoryRefusesARefreshWithMissingEvidence(t *testing.T) {
	for _, tc := range []struct {
		name       string
		queryPart  string
		kind       string
		priorTools bool
	}{
		{name: "activity", queryPart: "SELECT `kind` FROM `events`", kind: KindUser},
		{name: "older tool count", queryPart: "SELECT count(*) FROM `events`", kind: KindReasoning, priorTools: true},
		{name: "worker boundary", queryPart: "MAX(seq) AS seq", kind: KindUser},
		{name: "last turn", queryPart: "SELECT `id` FROM `turns`", kind: KindUser},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newTestEngine(t)
			thread, err := e.CreateThread("", "", "")
			if err != nil {
				t.Fatal(err)
			}
			turn := &store.Turn{ThreadID: thread.ID, UserText: "input"}
			if err := e.Store().CreateTurn(turn); err != nil {
				t.Fatal(err)
			}
			var attempt int64
			if tc.priorTools {
				call := &store.Event{ThreadID: thread.ID, TurnID: turn.ID, Kind: "tool_call", Text: "exec({})"}
				if err := e.Store().AppendEvent(call); err != nil {
					t.Fatal(err)
				}
				attempt = call.Seq
				if err := e.Store().UpdateThread(thread.ID, map[string]any{
					"session_memory_attempt_seq": attempt, "session_memory_tokens": sessionMemoryInitTokens,
				}); err != nil {
					t.Fatal(err)
				}
			}
			if err := e.Store().AppendEvent(&store.Event{ThreadID: thread.ID, TurnID: turn.ID, Kind: tc.kind, Text: strings.Repeat("task evidence ", 3_500)}); err != nil {
				t.Fatal(err)
			}
			unreadable := errors.New("fixture evidence unavailable")
			if err := e.Store().DB().Callback().Query().After("gorm:query").Register("test:blocked_briefing_evidence", func(db *gorm.DB) {
				if strings.Contains(db.Statement.SQL.String(), tc.queryPart) {
					_ = db.AddError(unreadable)
				}
			}); err != nil {
				t.Fatal(err)
			}
			if err := e.syncSessionMemory(t.Context(), thread.ID, "", false); !errors.Is(err, unreadable) {
				t.Fatalf("briefing ignored failed evidence read: %v", err)
			}
			got, err := e.Store().GetThread(thread.ID)
			if err != nil || got.SessionMemoryAttemptSeq != attempt || got.SessionMemoryThroughSeq != 0 {
				t.Fatalf("failed evidence read advanced a model cursor, err=%v", err)
			}
		})
	}
}

func TestSessionMemoryGateIgnoresLargeRecoveryPayloads(t *testing.T) {
	e := newTestEngine(t)
	thread, err := e.CreateThread("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := &store.Turn{ThreadID: thread.ID, UserText: "original input"}
	if err := e.Store().CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	previous := compactGenerate
	t.Cleanup(func() { compactGenerate = previous })
	var inputs []string
	compactGenerate = func(_ context.Context, _ model.BaseChatModel, messages []*schema.Message) (*schema.Message, error) {
		inputs = append(inputs, messages[len(messages)-1].Content)
		return schema.AssistantMessage("Validated the pending result and recorded the next decision.", nil), nil
	}
	appendEvent := func(kind, text string) *store.Event {
		t.Helper()
		event := &store.Event{ThreadID: thread.ID, TurnID: turn.ID, Kind: kind, Text: text}
		if err := e.Store().AppendEvent(event); err != nil {
			t.Fatal(err)
		}
		return event
	}
	appendEvent(KindUser, "original input")
	const privateMarker = "recovery-only-body"
	checkpoint := appendEvent(KindRestartCheckpoint, `{"version":1,"workers":[{"id":"worker-1","generation":2,"finished":true,"collected":true,"history":[{"role":"user","content":"`+privateMarker+strings.Repeat("x", 100_000)+`"}]}]}`)
	if err := e.syncSessionMemory(t.Context(), thread.ID, turn.ID, false); err != nil || len(inputs) != 0 {
		t.Fatalf("checkpoint alone crossed the briefing gate: calls=%d err=%v", len(inputs), err)
	}
	last := appendEvent(KindUser, "new decision "+strings.Repeat("ample input ", 4_000))
	if err := e.syncSessionMemory(t.Context(), thread.ID, turn.ID, false); err != nil {
		t.Fatal(err)
	}
	if len(inputs) != 1 || !strings.Contains(inputs[0], "new decision") || strings.Contains(inputs[0], privateMarker) || !strings.Contains(inputs[0], `"collection":"collected"`) {
		t.Fatalf("briefing input failed checkpoint privacy, eligible text, or collection checks, calls=%d", len(inputs))
	}
	got, err := e.Store().GetThread(thread.ID)
	if err != nil || got.SessionMemoryThroughSeq != last.Seq || got.SessionMemoryAttemptSeq != last.Seq {
		t.Fatalf("briefing did not commit its read boundary %d, err=%v", last.Seq, err)
	}
	if stored, err := e.Store().GetEvent(thread.ID, checkpoint.Seq); err != nil || stored.Text != checkpoint.Text {
		t.Fatalf("recovery payload changed, err=%v", err)
	}
}

func TestSessionMemoryStillUsesUpdateFloorAfterRewindingAFailedAttempt(t *testing.T) {
	e := newTestEngine(t)
	thread, err := e.CreateThread("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	const rejected = "original model failure"
	calls := 0
	previous := compactGenerate
	t.Cleanup(func() { compactGenerate = previous })
	compactGenerate = func(context.Context, model.BaseChatModel, []*schema.Message) (*schema.Message, error) {
		calls++
		if calls == 2 {
			return nil, errors.New(rejected)
		}
		return schema.AssistantMessage("A usable briefing from the accepted turn.", nil), nil
	}
	addTurn := func(body string) *store.Event {
		t.Helper()
		turn := &store.Turn{ThreadID: thread.ID, UserText: body}
		if err := e.Store().CreateTurn(turn); err != nil {
			t.Fatal(err)
		}
		event := &store.Event{ThreadID: thread.ID, TurnID: turn.ID, Kind: KindUser, Text: body}
		if err := e.Store().AppendEvent(event); err != nil {
			t.Fatal(err)
		}
		return event
	}
	sync := func(event *store.Event) error {
		return e.syncSessionMemory(t.Context(), thread.ID, event.TurnID, false)
	}
	first := addTurn(strings.Repeat("prior input ", 4_000))
	if err := sync(first); err != nil || calls != 1 {
		t.Fatalf("first refresh calls=%d err=%v", calls, err)
	}
	failure := addTurn(strings.Repeat("rejected input ", 1_600))
	if err := sync(failure); err == nil || err.Error() != rejected || calls != 2 {
		t.Fatalf("expected the second attempt to fail, calls=%d err=%v", calls, err)
	}
	if err := sync(failure); err != nil || calls != 2 {
		t.Fatalf("same window was retried, calls=%d err=%v", calls, err)
	}
	if err := e.applyRewind(thread.ID, failure.Seq); err != nil {
		t.Fatal(err)
	}
	last := addTurn(strings.Repeat("replacement work ", 1_500))
	if err := sync(last); err != nil || calls != 3 {
		t.Fatalf("replacement between update and init floors should refresh, calls=%d err=%v", calls, err)
	}
}

func TestSessionMemoryLaterEligibleAttemptKeepsEarlierUnsummarizedTools(t *testing.T) {
	e := newTestEngine(t)
	thread, err := e.CreateThread("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := &store.Turn{ThreadID: thread.ID, UserText: "initial work"}
	if err := e.Store().CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	previous := compactGenerate
	t.Cleanup(func() { compactGenerate = previous })
	refused := errors.New("model declined")
	var inputs []string
	compactGenerate = func(_ context.Context, _ model.BaseChatModel, messages []*schema.Message) (*schema.Message, error) {
		inputs = append(inputs, messages[len(messages)-1].Content)
		if len(inputs) == 2 {
			return nil, refused
		}
		return schema.AssistantMessage("The task resumed from the tool outcome.", nil), nil
	}
	appendEvent := func(kind, text string) {
		t.Helper()
		if err := e.Store().AppendEvent(&store.Event{ThreadID: thread.ID, TurnID: turn.ID, Kind: kind, Text: text}); err != nil {
			t.Fatal(err)
		}
	}
	refresh := func() error { return e.syncSessionMemory(t.Context(), thread.ID, turn.ID, false) }
	appendEvent(KindUser, strings.Repeat("initial task ", 3_500))
	if err := refresh(); err != nil || len(inputs) != 1 {
		t.Fatalf("initial refresh calls=%d err=%v", len(inputs), err)
	}
	const earlier = "unbriefed-tool-call"
	for range sessionMemoryMinToolCalls {
		appendEvent("tool_call", earlier+"("+strings.Repeat("data", 2_000)+")")
	}
	if err := refresh(); !errors.Is(err, refused) || len(inputs) != 2 {
		t.Fatalf("second refresh calls=%d err=%v", len(inputs), err)
	}
	appendEvent(KindReasoning, strings.Repeat("reasoning ", 2_300))
	if err := refresh(); err != nil || len(inputs) != 3 || !strings.Contains(inputs[2], earlier) {
		t.Fatalf("later refresh dropped unsummarized tools, calls=%d err=%v", len(inputs), err)
	}
}

func TestSessionMemoryReportsWritebackFailureWithCapturedInput(t *testing.T) {
	e := newTestEngine(t)
	thread, err := e.CreateThread("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := &store.Turn{ThreadID: thread.ID, UserText: "input"}
	if err := e.Store().CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	e.record(store.Event{ThreadID: thread.ID, TurnID: turn.ID, Kind: KindUser, Text: "input"})
	if err := e.Store().DB().Exec(`CREATE TRIGGER block_briefing BEFORE UPDATE OF session_memory_attempt_seq ON threads
		BEGIN SELECT RAISE(ABORT,'briefing storage unavailable'); END`).Error; err != nil {
		t.Fatal(err)
	}
	if err := e.syncSessionMemory(t.Context(), thread.ID, turn.ID, true); err == nil || !strings.Contains(err.Error(), "briefing storage unavailable") {
		t.Fatalf("expected the write failure, got %v", err)
	}
	if got, err := e.Store().GetThread(thread.ID); err != nil || got.SessionMemoryAttemptSeq != 0 || got.SessionMemory != "" {
		t.Fatalf("failed write advanced the briefing, err=%v", err)
	}
	event, err := e.Store().LatestEventOfKind(t.Context(), thread.ID, KindSessionMemory)
	if err != nil || event == nil || event.Err == "" || event.Text != "" {
		t.Fatalf("write failure did not produce an error-only receipt, err=%v", err)
	}
}

func TestSessionMemoryCommitUsesTheModelInputBoundary(t *testing.T) {
	for _, rewind := range []bool{false, true} {
		name := "append while summarizing"
		if rewind {
			name = "rewind while summarizing"
		}
		t.Run(name, func(t *testing.T) {
			e := newTestEngine(t)
			thread, err := e.CreateThread("", "", "")
			if err != nil {
				t.Fatal(err)
			}
			turn := &store.Turn{ThreadID: thread.ID, UserText: "before snapshot"}
			if err := e.Store().CreateTurn(turn); err != nil {
				t.Fatal(err)
			}
			first := &store.Event{ThreadID: thread.ID, TurnID: turn.ID, Kind: KindUser, Text: "before snapshot"}
			if err := e.Store().AppendEvent(first); err != nil {
				t.Fatal(err)
			}
			entered := make(chan struct{})
			proceed := make(chan struct{})
			result := make(chan error, 1)
			previous := compactGenerate
			compactGenerate = func(ctx context.Context, _ model.BaseChatModel, _ []*schema.Message) (*schema.Message, error) {
				close(entered)
				select {
				case <-proceed:
					return schema.AssistantMessage("The saved decision describes only work in the snapshot.", nil), nil
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}
			go func() {
				defer close(result)
				result <- e.syncSessionMemory(t.Context(), thread.ID, turn.ID, true)
			}()
			t.Cleanup(func() {
				select {
				case <-proceed:
				default:
					close(proceed)
				}
				for range result {
				}
				compactGenerate = previous
			})
			select {
			case <-entered:
			case err := <-result:
				t.Fatalf("model not reached: %v", err)
			case <-t.Context().Done():
				t.Fatal(t.Context().Err())
			}
			wantThrough := first.Seq
			if rewind {
				if err := e.applyRewind(thread.ID, first.Seq); err != nil {
					t.Fatal(err)
				}
				wantThrough = 0
			} else if err := e.Store().AppendEvent(&store.Event{ThreadID: thread.ID, TurnID: turn.ID, Kind: KindUser, Text: "after snapshot"}); err != nil {
				t.Fatal(err)
			}
			close(proceed)
			if err := <-result; err != nil {
				t.Fatal(err)
			}
			got, err := e.Store().GetThread(thread.ID)
			if err != nil || got.SessionMemoryThroughSeq != wantThrough || got.SessionMemoryAttemptSeq != wantThrough {
				t.Fatalf("wrong writeback boundary, want %d, err=%v", wantThrough, err)
			}
			if hasKind(t, e, thread.ID, KindSessionMemory) == rewind {
				t.Fatal("briefing receipt did not follow snapshot validity")
			}
		})
	}
}
