package engine

import (
	"bytes"
	"errors"
	"image/png"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"gorm.io/gorm"
)

// rewindableThread stores two finished turns directly, so applyRewind can cut
// the second without a running turn or a background title task touching the
// store.
func rewindableThread(t *testing.T, e *Engine) (threadID string, cut, highest int64) {
	t.Helper()
	th, err := e.CreateThread("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		turn := &store.Turn{ThreadID: th.ID, UserText: "request"}
		if err := e.Store().CreateTurn(turn); err != nil {
			t.Fatal(err)
		}
		e.record(store.Event{ThreadID: th.ID, TurnID: turn.ID, Kind: KindUser, Text: "request"})
		e.record(store.Event{ThreadID: th.ID, TurnID: turn.ID, Kind: KindReasoning, Text: "thinking"})
		if err := e.Store().FinishTurn(turn.ID, store.TurnDone, "answer", ""); err != nil {
			t.Fatal(err)
		}
	}
	events, err := e.Store().ListEvents(th.ID, 0, 0)
	if err != nil || len(events) != 4 {
		t.Fatalf("seed events=%d err=%v", len(events), err)
	}
	return th.ID, events[2].Seq, events[3].Seq
}

// A desktop that lagged or reconnected resumes with Replay(since=highest).
// When the cut was only broadcast, that reader kept the removed rows on
// screen until a full reload.
func TestALaggedReaderStillFindsTheRewind(t *testing.T) {
	e := newTestEngine(t)
	threadID, cut, highest := rewindableThread(t, e)
	if err := e.applyRewind(threadID, cut); err != nil {
		t.Fatal(err)
	}
	rows, err := e.Replay(threadID, highest)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Kind != KindRewound || rows[0].Text != strconv.FormatInt(cut, 10) || rows[0].Seq <= highest {
		t.Fatalf("catch-up after the cut=%+v, want one stored rewound row above seq %d", rows, highest)
	}
	kept, err := e.Replay(threadID, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range kept {
		if row.Seq >= cut && row.Kind != KindRewound {
			t.Fatalf("a removed row survived the cut: %+v", row)
		}
	}
}

func TestARefusedTimelineWriteDoesNotAdvanceTheLiveCursor(t *testing.T) {
	e := newTestEngine(t)
	threadID, _, cursor := rewindableThread(t, e)
	if err := e.store.DB().Exec(`CREATE TRIGGER reject_timeline_test_event BEFORE INSERT ON events
		WHEN NEW.text = 'temporary output' BEGIN SELECT RAISE(IGNORE); END`).Error; err != nil {
		t.Fatal(err)
	}
	sub := e.Subscribe(threadID)
	defer sub.Close()
	e.record(store.Event{ThreadID: threadID, Kind: KindReasoning, Text: "temporary output"})
	if ev := waitForKind(t, sub.C, KindReasoning, time.Second); ev.Seq != 0 {
		t.Fatalf("a missing row advanced the live replay cursor from %d to %d", cursor, ev.Seq)
	}
	e.record(store.Event{ThreadID: threadID, Kind: KindReasoning, Text: "stored output"})
	stored := waitForKind(t, sub.C, KindReasoning, time.Second)
	if rows, err := e.Replay(threadID, cursor); err != nil || len(rows) != 1 || rows[0].Seq != stored.Seq || rows[0].Text != "stored output" {
		t.Fatalf("reconnect from the unchanged cursor = %+v, %v", rows, err)
	}
}

// A reader's resume cursor is the highest seq it saw, which can be a row
// the rewind removed. If a restarted store numbered new rows from what
// remained, the reader's `since` would skip the replacement turn.
func TestNumberingAfterRewindAndRestartStaysAboveReaderCursors(t *testing.T) {
	e := newTestEngine(t)
	threadID, cut, highest := rewindableThread(t, e)
	if err := e.applyRewind(threadID, cut); err != nil {
		t.Fatal(err)
	}
	restarted, err := store.Open(e.Config().DBPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = restarted.Close() })
	next := store.Event{ThreadID: threadID, Kind: KindUser, Text: "after restart"}
	if err := restarted.AppendEvent(&next); err != nil {
		t.Fatal(err)
	}
	if next.Seq <= highest {
		t.Fatalf("restarted numbering reused seq %d at or below a reader cursor %d", next.Seq, highest)
	}
}

// Readers apply a cut to everything they hold. A row recorded between the
// truncation and the marker's broadcast would reach them first and then be
// erased by it, so subscribers must see stored seqs strictly increasing.
func TestRewindIsBroadcastInSeqOrderWithConcurrentRows(t *testing.T) {
	e := newTestEngine(t)
	threadID, cut, _ := rewindableThread(t, e)
	sub := e.Subscribe(threadID)
	defer sub.Close()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 40; i++ {
			e.record(store.Event{ThreadID: threadID, Kind: KindTitle, Text: "concurrent"})
		}
	}()
	if err := e.applyRewind(threadID, cut); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	var last int64
	sawMarker := false
	for done := false; !done; {
		select {
		case ev := <-sub.C:
			if ev.Seq <= last {
				t.Fatalf("stored seq %d (%s) arrived after %d", ev.Seq, ev.Kind, last)
			}
			last, sawMarker = ev.Seq, sawMarker || ev.Kind == KindRewound
		case <-time.After(200 * time.Millisecond):
			done = true
		}
	}
	if !sawMarker {
		t.Fatal("the subscriber never saw the rewind")
	}
}

// A refused marker write preserves the original history for live readers,
// reconnects and the next engine process. None should see half of a rewind.
func TestRewindMarkerFailurePreservesHistoryAndAllowsRetry(t *testing.T) {
	e := newTestEngine(t)
	threadID, cut, highest := rewindableThread(t, e)
	refused := errors.New("marker refused")
	var attempts int
	if err := e.store.DB().Callback().Create().Before("gorm:create").Register("refuse_rewind_marker", func(tx *gorm.DB) {
		if ev, ok := tx.Statement.Dest.(*store.Event); ok && ev.Kind == KindRewound {
			attempts++
			if attempts == 1 {
				_ = tx.AddError(refused)
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	sub := e.Subscribe(threadID)
	defer sub.Close()
	pixels := generatedPNG(t)
	input := UserInput{Text: "replacement", FromEventSeq: cut, Images: []ImageInput{{Name: "paste.png", MIME: "image/png", Data: pixels}}}
	if _, err := e.StartTurnInput(threadID, input); !errors.Is(err, refused) {
		t.Fatalf("edit error = %v, want refused marker", err)
	}
	if files, err := os.ReadDir(e.Config().ThreadInputsDir(threadID)); len(files) != 0 || err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the refused edit left an unpublished image: %v, %v", files, err)
	}
	select {
	case ev := <-sub.C:
		t.Fatalf("refused edit published %+v", ev)
	default:
	}
	restarted, err := store.Open(e.Config().DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	if events, err := restarted.ListEvents(threadID, 0, 0); err != nil || len(events) != 4 || events[3].Seq != highest {
		t.Fatalf("durable history after refusal = %+v, %v", events, err)
	}
	if turns, err := restarted.ListTurns(threadID); err != nil || len(turns) != 2 {
		t.Fatalf("durable turns after refusal = %+v, %v", turns, err)
	}
	turn, err := e.StartTurnInput(threadID, input)
	if err != nil {
		t.Fatalf("retry original edit: %v", err)
	}
	waitForTurn(t, e, turn.ID)
	saw := waitForKind(t, sub.C, KindRewound, 5*time.Second)
	if saw.Seq <= highest || saw.Text != strconv.FormatInt(cut, 10) {
		t.Fatalf("retry cut = %+v, want seq above %d", saw, highest)
	}
	refs := userImages(t, e, turn.ID)
	if len(refs) != 1 {
		t.Fatalf("retried edit lost its image: %+v", refs)
	}
	saved, mime, err := e.ReadInputImage(threadID, refs[0].ID)
	if err != nil || mime != "image/png" || !bytes.Equal(saved, pixels) {
		t.Fatalf("retried edit image = %d bytes %q, %v", len(saved), mime, err)
	}
	image, err := png.DecodeConfig(bytes.NewReader(saved))
	if err != nil || image.Width != 3 || image.Height != 2 {
		t.Fatalf("retried edit image dimensions = %+v, %v", image, err)
	}
}

func TestUnavailableModelKeepsTheOriginalEditTarget(t *testing.T) {
	e := newTestEngine(t)
	threadID, cut, highest := rewindableThread(t, e)
	thread, err := e.Store().GetThread(threadID)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Store().UpdateThread(threadID, map[string]any{"provider_id": "removed-edit-provider"}); err != nil {
		t.Fatal(err)
	}
	input := UserInput{Text: "edited input", FromEventSeq: cut}
	if _, err := e.StartTurnInput(threadID, input); err == nil {
		t.Fatal("the removed provider accepted an edit")
	}
	assertUnchangedEditTarget(t, e, threadID, cut, highest)
	if err := e.Store().UpdateThread(threadID, map[string]any{"provider_id": thread.ProviderID}); err != nil {
		t.Fatal(err)
	}
	turn, err := e.StartTurnInput(threadID, input)
	if err != nil {
		t.Fatalf("retry with the restored provider: %v", err)
	}
	waitForTurn(t, e, turn.ID)
}

func TestReplacementInputWriteFailureLeavesOriginalHistory(t *testing.T) {
	e := newTestEngine(t)
	threadID, cut, highest := rewindableThread(t, e)
	refused := errors.New("replacement message insert refused")
	if err := e.store.DB().Callback().Create().Before("gorm:create").Register("refuse_replacement_message", func(tx *gorm.DB) {
		if tx.Statement.Table == "messages" {
			_ = tx.AddError(refused)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.StartTurnInput(threadID, UserInput{Text: "replacement", FromEventSeq: cut}); !errors.Is(err, refused) {
		t.Fatalf("edit error = %v, want refused replacement input", err)
	}
	assertUnchangedEditTarget(t, e, threadID, cut, highest)
}

func TestRestartRecoversACommittedEditThatNeverReachedTheModel(t *testing.T) {
	e := newTestEngine(t)
	threadID, cut, cursor := rewindableThread(t, e)
	thread, err := e.Store().GetThread(threadID)
	if err != nil {
		t.Fatal(err)
	}
	text := "continue with the replacement input"
	turn := &store.Turn{ThreadID: threadID, ProviderID: thread.ProviderID, UserText: text, PlanModeAtStart: &thread.PlanMode}
	if err := e.commitRewind(threadID, cut, &store.RewindReplacement{
		Turn: turn, Message: store.Message{Role: "user", Content: text, Source: store.MessageSourceHuman},
	}); err != nil {
		t.Fatal(err)
	}
	// Simulate the process exiting after SQLite commits, before occupying
	// the replacement, with a fresh Store and engine that have no caches.
	st, err := store.Open(e.Config().DBPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	replacement := buildTestEngine(t, e.Config(), st)
	n, err := replacement.ResumeOrphanedTurns()
	if err != nil || n != 1 {
		t.Fatalf("restored edited input: accepted = %d, error = %v", n, err)
	}
	if got := waitForTurn(t, replacement, turn.ID); got.Status != store.TurnDone {
		t.Fatalf("replacement did not finish: %+v", got)
	}
	rows, err := replacement.Replay(threadID, cursor)
	if err != nil || len(rows) < 2 || rows[0].Kind != KindRewound || countKind(rows, KindUser) != 1 {
		t.Fatalf("restart catch-up = %+v, %v", rows, err)
	}
	for _, row := range rows {
		if row.Kind == KindUser && (row.TurnID != turn.ID || row.Text != text) {
			t.Fatalf("recovered a different input: %+v", row)
		}
	}
}

func TestCommittedEditRemainsVisibleIfLoadingModelHistoryFails(t *testing.T) {
	e := newTestEngine(t)
	threadID, cut, cursor := rewindableThread(t, e)
	refused := errors.New("model history unavailable")
	if err := e.store.DB().Callback().Query().Before("gorm:query").Register("refuse_replacement_replay", func(tx *gorm.DB) {
		if tx.Statement.Table == "messages" && strings.Contains(strings.Join(tx.Statement.Selects, ","), "event_seq") {
			_ = tx.AddError(refused)
		}
	}); err != nil {
		t.Fatal(err)
	}
	turn, err := e.StartTurnInput(threadID, UserInput{Text: "the replacement", FromEventSeq: cut})
	if err != nil {
		t.Fatalf("the replacement already committed and must be acknowledged: %v", err)
	}
	if turn.Status != store.TurnError || !strings.Contains(turn.Error, refused.Error()) {
		t.Fatalf("accepted turn did not report the execution failure: %+v", turn)
	}
	rows, err := e.Replay(threadID, cursor)
	if err != nil || len(rows) != 3 || rows[0].Kind != KindRewound || rows[1].Kind != KindUser || rows[1].Text != turn.UserText || rows[2].Kind != "error" {
		t.Fatalf("after the committed edit, reconnect got %+v, %v", rows, err)
	}
}

func TestCommittedEditStaysRecoverableWhenFailureSettlementIsUnavailable(t *testing.T) {
	e := newTestEngine(t)
	threadID, cut, cursor := rewindableThread(t, e)
	refused := errors.New("storage unavailable after the edit")
	if err := e.store.DB().Callback().Query().Before("gorm:query").Register("refuse_edit_history_read", func(tx *gorm.DB) {
		if tx.Statement.Table == "messages" && strings.Contains(strings.Join(tx.Statement.Selects, ","), "event_seq") {
			_ = tx.AddError(refused)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := e.store.DB().Callback().Update().Before("gorm:update").Register("refuse_edit_failure_update", func(tx *gorm.DB) {
		if tx.Statement.Table == "turns" {
			_ = tx.AddError(refused)
		}
	}); err != nil {
		t.Fatal(err)
	}
	turn, err := e.StartTurnInput(threadID, UserInput{Text: "a recoverable edit", FromEventSeq: cut})
	if err != nil || turn.Status != store.TurnRunning {
		t.Fatalf("the committed input is still pending recovery: %+v, %v", turn, err)
	}
	if pending, err := e.Store().ListRunningTurns(); err != nil || len(pending) != 1 || pending[0].ID != turn.ID {
		t.Fatalf("pending recovery after failure settlement was refused: %+v, %v", pending, err)
	}
	if rows, err := e.Replay(threadID, cursor); err != nil || len(rows) != 2 || rows[1].Kind != KindUser || rows[1].TurnID != turn.ID {
		t.Fatalf("the pending edit is missing from its durable timeline: %+v, %v", rows, err)
	}
}

func TestEditingAnOldMessageCannotRunAComposerCommand(t *testing.T) {
	e := newTestEngine(t)
	threadID, cut, highest := rewindableThread(t, e)
	for _, text := range []string{"/plan", "/goal a different task", "/image a landscape"} {
		if _, err := e.StartTurnInput(threadID, UserInput{Text: text, FromEventSeq: cut}); err == nil {
			t.Fatalf("edit dispatched command %q", text)
		}
	}
	assertUnchangedEditTarget(t, e, threadID, cut, highest)
	thread, err := e.Store().GetThread(threadID)
	if err != nil || thread.PlanMode || thread.Goal != "" {
		t.Fatalf("edit changed task controls: thread = %+v, error = %v", thread, err)
	}
}

func assertUnchangedEditTarget(t *testing.T, e *Engine, threadID string, cut, highest int64) {
	t.Helper()
	original, err := e.Store().GetEvent(threadID, cut)
	if err != nil || original.Kind != KindUser || original.Text != "request" {
		t.Fatalf("original input after rejected edit = %+v, %v", original, err)
	}
	if events, err := e.Replay(threadID, 0); err != nil || len(events) != 4 || events[3].Seq != highest {
		t.Fatalf("history after rejected edit = %+v, %v", events, err)
	}
	if turns, err := e.Store().ListTurns(threadID); err != nil || len(turns) != 2 {
		t.Fatalf("turns after rejected edit = %+v, %v", turns, err)
	}
}

// A post-turn review keeps running after its turn closes, so a rewind can
// remove the turn while the reviewer's model call is in flight. Truncation
// deletes a dropped turn's model-call rows; the late record must not put one
// back under a turn that no longer exists.
func TestAModelCallFinishingAfterARewindLeavesNoRow(t *testing.T) {
	e := newTestEngine(t)
	threadID, cut, _ := rewindableThread(t, e)
	cutEvent, err := e.Store().GetEvent(threadID, cut)
	if err != nil {
		t.Fatal(err)
	}
	record := e.callRecorder(threadID, cutEvent.TurnID)
	if err := e.applyRewind(threadID, cut); err != nil {
		t.Fatal(err)
	}
	record(provider.CallRecord{AgentID: "memory-reviewer", ProviderID: "p", Model: "m"})
	calls, err := e.Store().ListLLMCalls(cutEvent.TurnID)
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 0 {
		t.Fatalf("late model call stored under the rewound turn: %+v", calls)
	}
}
