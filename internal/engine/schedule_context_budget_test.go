package engine

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/schema"
)

func seedLongScheduledHistory(t *testing.T, e *Engine, id, marker, recent string) []store.Message {
	t.Helper()
	rows := []store.Message{
		{Role: string(schema.User), Content: "Keep the original task available."},
		{Role: string(schema.Assistant), Content: marker + strings.Repeat("abcd界", 250_000)},
	}
	for i := range 96 {
		rows = append(rows,
			store.Message{Role: string(schema.User), Source: "schedule", Content: "Review the current state."},
			store.Message{Role: string(schema.Assistant), Content: fmt.Sprintf("Starting inspection %d.", i)})
	}
	rows[len(rows)-1].Content = recent
	if err := e.Store().AppendMessages(id, "previous", rows); err != nil {
		t.Fatal(err)
	}
	if err := e.Store().UpdateThread(id, map[string]any{"session_memory": "The older observations have been archived."}); err != nil {
		t.Fatal(err)
	}
	return rows
}

// Seed the unbilled replay, including a long tail of earlier scheduled pairs.
// The account's advertised window must stay intact for ordinary conversation.
func TestScheduleBudgetBoundsAccountReplayBeforeTheFirstHTTPRequest(t *testing.T) {
	for _, trigger := range []string{"run now", "automatic", "ordinary"} {
		t.Run(trigger, func(t *testing.T) {
			const model = "fixture-large-window"
			const window = 1 << 20
			const marker = "retired-evidence"
			const recent = "tail-observation"
			const completion = 8192
			const withheld = "I will begin the next inspection."
			url, fixture := scheduledResultEndpoint(t, func(w http.ResponseWriter, step int, req scheduleCompletionRequest) {
				text := "No change."
				if trigger == "automatic" && step == 1 {
					text = withheld
				}
				writeContextFlowReply(w, req.Stream, map[string]any{"content": text}, "stop")
			}, func(n int, req scheduleCompletionRequest) string {
				if strings.Contains(req.Messages[1].Content, marker) || strings.Contains(req.Messages[1].Content, recent) {
					t.Error("policy received the long replay")
				}
				if trigger == "automatic" && n == 1 {
					if !strings.Contains(req.Messages[1].Content, withheld) {
						t.Error("missing private preamble")
					}
					return `{"claims":[],"scheduled_result":"preamble_only"}`
				}
				return `{"claims":[],"scheduled_result":"answer"}`
			})
			e := newAccountEngine(t, url, model)
			src, err := provider.NewAccountSource(accountCatalogID, "Fixture", url, "fixture", provider.Catalog{Names: []string{model}, Windows: map[string]int{model: window}})
			if err != nil {
				t.Fatal(err)
			}
			e.pool.SetAccountSource(src)
			if err := e.cfg.Update(func(cfg *config.Config) error {
				cfg.Swarm.MaxCompletionTokens = completion
				cfg.Swarm.AutoCompactTokens = 80_000
				cfg.Swarm.GoalAutoCompactPercent = 80
				cfg.Swarm.CompactKeepMessages = 5
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			clk := newScheduleClock()
			e.now = clk.Now
			th, err := e.CreateThread("Large replay", "", "")
			if err != nil {
				t.Fatal(err)
			}
			if got := e.pool.WindowFor(th.ProviderID, th.Model); got != window {
				t.Fatalf("account window=%d", got)
			}
			rows := seedLongScheduledHistory(t, e, th.ID, marker, recent)
			var turn *store.Turn
			var sch *store.Schedule
			if trigger == "ordinary" {
				turn, err = e.StartTurn(th.ID, "Continue the discussion.")
			} else {
				sch = armDueWake(t, e, clk, th.ID, 60)
				if trigger == "automatic" {
					e.fireDueSchedules()
					turn = onlyContextFlowTurn(t, e, th.ID)
				} else {
					turn, err = e.RunScheduleNow(sch.ID)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			got := waitForTurn(t, e, turn.ID)
			if trigger == "automatic" {
				run := waitForScheduleRun(t, e, turn.ScheduleRunID)
				if got.Status != store.TurnError || got.Final != "" || !strings.Contains(got.Error, scheduledPreambleReason) || run.PreambleStreak != 1 || !run.Unread {
					t.Fatalf("automatic result=%q err=%q run=%+v", got.Status, got.Error, run)
				}
			} else if got.Status != store.TurnDone {
				t.Fatalf("turn=%+v", got)
			}
			reqs := fixture.snapshot()
			if len(reqs) != 1 || reqs[0].Model != model || reqs[0].MaxTokens != completion {
				t.Fatalf("unexpected manager requests: %d", len(reqs))
			}
			wire := reqs[0].Messages
			for _, message := range wire {
				if _, present := message.Extra[replayPositionKey]; present {
					t.Fatal("internal replay position leaked to provider")
				}
			}
			compacted := trigger != "ordinary"
			contains := func(s string) bool {
				for _, m := range wire {
					if strings.Contains(m.Content, s) {
						return true
					}
				}
				return false
			}
			if contains(marker) == compacted || !contains(recent) || compacted && promptTokenCount(wire) >= e.cfg.SwarmSnapshot().AutoCompactLimit() {
				t.Fatalf("compaction=%v, old=%v, tail=%v, actual HTTP input=%d messages / %d tokens", compacted, contains(marker), contains(recent), len(wire), promptTokenCount(wire))
			}
			stored, err := e.Store().ListMessages(th.ID)
			if err != nil || len(stored) < len(rows) || stored[1].Content != rows[1].Content {
				t.Fatal("compaction changed the stored conversation")
			}
			fresh, err := e.Store().GetThread(th.ID)
			if err != nil || (fresh.CompactThroughSeq > 0) != compacted || e.pool.WindowFor(th.ProviderID, th.Model) != window {
				t.Fatalf("wrong compact watermark or account window: %v", err)
			}
			if compacted && fresh.CompactThroughSeq != rows[len(rows)-5].Seq {
				t.Fatalf("retained replay crossed the watermark: got=%d expected=%d", fresh.CompactThroughSeq, rows[len(rows)-5].Seq)
			}
			for _, item := range stored[len(rows):] {
				if item.Content == recent || item.Content == "Review the current state." {
					t.Fatal("old replay was copied into the new turn")
				}
			}
			events, err := e.Store().ListTurnEvents(turn.ID)
			if err != nil {
				t.Fatal(err)
			}
			n := 0
			for _, event := range events {
				if event.Kind != KindCompacted {
					continue
				}
				var body compactPayload
				if err := json.Unmarshal([]byte(event.Text), &body); err != nil || !body.Auto || body.TokensBefore < 400_000 || body.TokensBefore >= e.compactThreshold(th.ID, false) || body.TokensAfter <= 0 || body.TokensAfter >= e.cfg.Swarm.AutoCompactTokens {
					t.Fatalf("invalid reduction: event=%+v", event)
				}
				t.Logf("compact %d -> %d tokens, %d messages in actual request", body.TokensBefore, body.TokensAfter, len(wire))
				n++
			}
			if compacted != (n == 1) {
				t.Fatalf("compacted events=%d", n)
			}
			if trigger == "automatic" {
				next, err := e.RunScheduleNow(sch.ID)
				if err != nil {
					t.Fatal(err)
				}
				completed := waitForTurn(t, e, next.ID)
				run := waitForScheduleRun(t, e, next.ScheduleRunID)
				reqs := fixture.snapshot()
				if completed.Status != store.TurnDone || completed.Final != "No change." || run.PreambleStreak != 0 || len(reqs) != 2 || len(fixture.checks()) != 2 {
					t.Fatalf("next status=%s err=%q run=%+v calls=%d", completed.Status, completed.Error, run, len(reqs))
				}
				for _, m := range reqs[1].Messages {
					if strings.Contains(m.Content, marker) || strings.Contains(m.Content, withheld) {
						t.Fatal("next manager received folded history or rejected candidate")
					}
				}
				if promptTokenCount(reqs[1].Messages) >= e.cfg.SwarmSnapshot().AutoCompactLimit() {
					t.Fatal("next check replayed the entire long history")
				}
			}
		})
	}
}

// Repeated cues and identical valid answers are separate observations. The
// next replay must still have the tail retained by the first folded request.
func TestAutoCompactWatermarkTracksRepeatedScheduledRows(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("Repeated observations", "", "")
	if err != nil {
		t.Fatal(err)
	}
	var rows []store.Message
	for range 6 {
		rows = append(rows, store.Message{Role: "user", Source: "schedule", Content: "Review state."}, store.Message{Role: "assistant", Content: "No changes."})
	}
	if err := e.Store().AppendMessages(th.ID, "previous", rows); err != nil {
		t.Fatal(err)
	}
	replay, err := e.replayHistory(th.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, older, tail := splitCompactable(replay, 4)
	through := e.foldedReplayThrough(th.ID, older)
	if len(tail) != 4 || through != rows[7].Seq {
		t.Fatalf("through=%d want %d, retained tail=%d", through, rows[7].Seq, len(tail))
	}
	if err := e.Store().UpdateThread(th.ID, map[string]any{"compact_summary": "Briefing.", "compact_through_seq": through}); err != nil {
		t.Fatal(err)
	}
	again, err := e.replayHistory(th.ID)
	if err != nil || len(again) != len(tail) {
		t.Fatalf("replay after compaction lost retained occurrences: tail=%d replay=%d err=%v", len(tail), len(again), err)
	}
}

func TestAutoCompactDoesNotCopyPreviousResultsIntoCurrentTurn(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("Repeated observations", "", "")
	if err != nil {
		t.Fatal(err)
	}
	var rows []store.Message
	for range 6 {
		rows = append(rows, store.Message{Role: "user", Source: "schedule", Content: "Review state."}, store.Message{Role: "assistant", Content: "No changes."})
	}
	if err := e.Store().AppendMessages(th.ID, "previous", rows); err != nil {
		t.Fatal(err)
	}
	replay, err := e.replayHistory(th.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, older, tail := splitCompactable(replay, 4)
	folded := assembleCompacted(nil, "Briefing.", older, tail, nil)
	folded = append(folded, schema.AssistantMessage("Current observation.", nil))
	e.persistTranscript(th.ID, "current", folded, len(replay))
	got, err := e.Store().ListMessages(th.ID)
	if err != nil || len(got) != len(rows)+1 || got[len(rows)].Content != "Current observation." {
		t.Fatalf("stored %d rows instead of %d after retaining the tail, err=%v", len(got), len(rows)+1, err)
	}
}

func TestReplayDoesNotAssignPositionsToSkippedRepairs(t *testing.T) {
	e := newTestEngine(t)
	th, err := e.CreateThread("Skipped repairs", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := &store.Turn{ThreadID: th.ID, Status: store.TurnDone}
	if err := e.Store().CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	if seq := e.persistManagerAnswer(th.ID, turn.ID, "  \n"); seq != 0 {
		t.Fatal("empty answer gained a replay position")
	}
	if seq := e.persistManagerAnswer(th.ID, "removed", "Former response."); seq != 0 {
		t.Fatal("removed turn gained a replay position")
	}
	if rows, err := e.Store().ListMessages(th.ID); err != nil || len(rows) != 0 {
		t.Fatalf("unexpected replay rows=%d err=%v", len(rows), err)
	}
}

func TestReplayMessageSeqStaysPrivateAndBoundToItsThread(t *testing.T) {
	const seq int64 = 1<<55 + 7
	row := store.Message{ThreadID: "owner", Seq: seq}
	m := replayedMessage(schema.UserMessage("task"), row)
	body, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var restored schema.Message
	if err := json.Unmarshal(body, &restored); err != nil {
		t.Fatal(err)
	}
	if replayMessageSeq("owner", &restored) != seq || replayMessageSeq("other", &restored) != 0 || replayMessageSeq("owner", nil) != 0 {
		t.Fatal("lost replay position identity")
	}
	for _, invalid := range []any{nil, "owner/0", "owner/-3", "owner/9223372036854775809", "owner/x", "owner/1/2", 42} {
		restored.Extra[replayPositionKey] = invalid
		if replayMessageSeq("owner", &restored) != 0 {
			t.Fatalf("accepted invalid marker %v", invalid)
		}
	}
}
