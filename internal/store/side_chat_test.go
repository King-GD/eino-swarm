package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"unicode/utf8"

	"gorm.io/gorm"
)

func TestSideChatHistorySurvivesReloadAndThreadDeletion(t *testing.T) {
	s := open(t)
	th := mustThread(t, s)
	other := mustThread(t, s)
	if err := s.AppendSideChatExchange(t.Context(), th.ID, SideChatExchange{Question: "What remains?", Answer: "The recorded finding."}); err != nil {
		t.Fatal(err)
	}
	got, err := s.SideChatHistory(th.ID)
	if err != nil || len(got) != 1 || got[0].Answer != "The recorded finding." {
		t.Fatalf("saved history=%v err=%v", got, err)
	}
	empty, err := s.SideChatHistory(other.ID)
	if err != nil || len(empty) != 0 {
		t.Fatalf("other thread history=%v err=%v", empty, err)
	}
	if err := s.DeleteThread(th.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SideChatHistory(th.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted thread still exposed side chat: %v", err)
	}
	if err := s.AppendSideChatExchange(t.Context(), th.ID, SideChatExchange{Question: "late", Answer: "late"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("append after delete: %v", err)
	}
	var leftover int64
	if err := s.db.Table("side_chats").Where("thread_id = ?", th.ID).Count(&leftover).Error; err != nil {
		t.Fatal(err)
	}
	if leftover != 0 {
		t.Fatalf("%d side chat rows outlived the deleted conversation", leftover)
	}
}

func TestAppendSideChatDoesNotRecreateADeletedConversation(t *testing.T) {
	s := open(t)
	th := mustThread(t, s)
	if err := s.AppendSideChatExchange(t.Context(), th.ID, SideChatExchange{Question: "What remains?", Answer: "The recorded finding."}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteThread(th.ID); err != nil {
		t.Fatal(err)
	}
	err := s.db.Create(&SideChatRow{ThreadID: th.ID, Exchanges: `[{"question":"late","answer":"late"}]`}).Error
	if !errors.Is(s.threadWriteErr(th.ID, err), ErrNotFound) {
		t.Fatalf("insert after delete: %v", err)
	}
	var leftover int64
	if err := s.db.Table("side_chats").Where("thread_id = ?", th.ID).Count(&leftover).Error; err != nil {
		t.Fatal(err)
	}
	if leftover != 0 {
		t.Fatalf("%d side chat rows were recreated after deletion", leftover)
	}
}

func TestAppendSideChatChecksOwnershipInsideTheWrite(t *testing.T) {
	s := open(t)
	th := mustThread(t, s)
	var deleting atomic.Bool
	callback := "sidechat:delete-after-thread-read"
	if err := s.db.Callback().Query().After("gorm:query").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Schema == nil || tx.Statement.Schema.Table != "threads" {
			return
		}
		if !deleting.CompareAndSwap(false, true) {
			return
		}
		if err := s.DeleteThread(th.ID); err != nil {
			t.Errorf("delete during append: %v", err)
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.db.Callback().Query().Remove(callback) })
	if err := s.AppendSideChatExchange(t.Context(), th.ID, SideChatExchange{Question: "late", Answer: "late"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("append raced with delete: %v", err)
	}
	var leftover int64
	if err := s.db.Table("side_chats").Where("thread_id = ?", th.ID).Count(&leftover).Error; err != nil {
		t.Fatal(err)
	}
	if leftover != 0 {
		t.Fatalf("%d side chat rows were written after the conversation was deleted", leftover)
	}
}

func TestAppendSideChatReportsAThreadReadFailure(t *testing.T) {
	s := open(t)
	th := mustThread(t, s)
	var broken atomic.Bool
	callback := "sidechat:break-thread-read"
	if err := s.db.Callback().Query().After("gorm:query").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Schema == nil || tx.Statement.Schema.Table != "threads" {
			return
		}
		if !broken.CompareAndSwap(false, true) {
			return
		}
		if err := s.db.Exec("ALTER TABLE threads RENAME TO threads_gone").Error; err != nil {
			t.Errorf("break threads table: %v", err)
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.db.Callback().Query().Remove(callback) })
	if err := s.AppendSideChatExchange(t.Context(), th.ID, SideChatExchange{Question: "q", Answer: "a"}); err == nil {
		t.Fatal("append treated a missing threads table as a saved side chat")
	}
}

func TestSideChatHistoryKeepsTheNewestSavedExchanges(t *testing.T) {
	s := open(t)
	th := mustThread(t, s)
	for i := 0; i < sideChatStoredExchanges+2; i++ {
		if err := s.AppendSideChatExchange(t.Context(), th.ID, SideChatExchange{
			Question: fmt.Sprintf("q-%d", i), Answer: fmt.Sprintf("a-%d", i),
		}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.SideChatHistory(th.ID)
	if err != nil || len(got) != sideChatStoredExchanges || got[0].Question != "q-2" || got[len(got)-1].Question != fmt.Sprintf("q-%d", sideChatStoredExchanges+1) {
		t.Fatalf("capped history=%v err=%v", got, err)
	}
	if err := s.AppendSideChatExchange(t.Context(), "missing", SideChatExchange{Question: "q", Answer: "a"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing thread accepted a side chat: %v", err)
	}
	if err := s.db.Model(&SideChatRow{}).Where("thread_id = ?", th.ID).Update("exchanges", "{").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.SideChatHistory(th.ID); err == nil {
		t.Fatal("corrupt side chat JSON was treated as empty history")
	}
	if err := s.AppendSideChatExchange(t.Context(), th.ID, SideChatExchange{Question: "q", Answer: "a"}); err == nil {
		t.Fatal("append treated corrupt side chat JSON as empty history")
	}
	if err := s.db.Model(&SideChatRow{}).Where("thread_id = ?", th.ID).Update("exchanges", "").Error; err != nil {
		t.Fatal(err)
	}
	empty, err := s.SideChatHistory(th.ID)
	if err != nil || len(empty) != 0 {
		t.Fatalf("blank stored history=%v err=%v", empty, err)
	}
	if err := s.db.Model(&SideChatRow{}).Where("thread_id = ?", th.ID).Update("exchanges", "null").Error; err != nil {
		t.Fatal(err)
	}
	nullHistory, err := s.SideChatHistory(th.ID)
	if err != nil || len(nullHistory) != 0 {
		t.Fatalf("null stored history=%v err=%v", nullHistory, err)
	}
	if err := s.db.Migrator().DropTable(&SideChatRow{}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SideChatHistory(th.ID); err == nil {
		t.Fatal("missing side chat table was treated as empty history")
	}
	if err := s.AppendSideChatExchange(t.Context(), th.ID, SideChatExchange{Question: "q", Answer: "a"}); err == nil {
		t.Fatal("append ignored a missing side chat table")
	}
}

func TestSideChatPreviewStartsAtTheRequestWithoutAnOrphanedCloser(t *testing.T) {
	storage := open(t)
	quote := "<selected_text>\n" + strings.Repeat("界", sideChatTaskCharacters+1) + "\n</selected_text>"
	request := "<user_request>\nactual\n</user_request>"
	for input, want := range map[string]string{
		quote + "\n\n" + request: request,
		quote:                    string([]rune(quote)[:sideChatTaskCharacters]),
		"prefix " + request:      "prefix " + request,
	} {
		thread := mustThread(t, storage)
		if err := storage.CreateTurn(&Turn{ThreadID: thread.ID, Status: TurnDone, UserText: input}); err != nil {
			t.Fatal(err)
		}
		got, err := storage.ReadSideChatContext(t.Context(), thread.ID, nil)
		if err != nil || got.Latest.UserText != want {
			t.Fatalf("side preview: got %.80q, want %.80q, err=%v", got.Latest.UserText, want, err)
		}
	}
}

func TestSideChatReadSnapshotBoundsRowsAndSkipsPrivateContent(t *testing.T) {
	s := open(t)
	th := &Thread{ProviderID: "thread-provider", Model: "future-model", Goal: strings.Repeat("界", 10000)}
	if err := s.CreateThread(th); err != nil {
		t.Fatal(err)
	}
	other := mustThread(t, s)
	quiet := &Turn{ThreadID: th.ID, Status: TurnDone, Quiet: true}
	if err := s.CreateTurn(quiet); err != nil {
		t.Fatal(err)
	}
	active := &Turn{ThreadID: th.ID, Status: TurnRunning, Model: "active-model", UserText: strings.Repeat("界", 10000), Error: "private turn error"}
	if err := s.CreateTurn(active); err != nil {
		t.Fatal(err)
	}
	events := []Event{{ThreadID: th.ID, TurnID: active.ID, Kind: "user_message", Text: "past the bounded window"}}
	for range sideChatTailRows {
		events = append(events, Event{ThreadID: th.ID, TurnID: active.ID, Kind: "tool_result", Text: "tool result omitted"})
	}
	for i := range 15 {
		events = append(events, Event{ThreadID: th.ID, TurnID: active.ID, Kind: "agent_message", AgentID: "manager",
			Text: fmt.Sprintf("%d-", i) + strings.Repeat("界", 2000), Err: "hidden diagnostics"})
	}
	events = append(events,
		Event{ThreadID: th.ID, TurnID: quiet.ID, Kind: "agent_message", AgentID: "manager", Text: "quiet result"},
		Event{ThreadID: th.ID, TurnID: active.ID, Kind: "agent_message", AgentID: "worker", Text: "worker result"},
		Event{ThreadID: other.ID, Kind: "agent_message", AgentID: "manager", Text: "other conversation"},
	)
	for i := range events {
		if err := s.AppendEvent(&events[i]); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.ReadSideChatContext(t.Context(), th.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got.Thread.ProviderID != th.ProviderID || got.Thread.Model != th.Model || utf8.RuneCountInString(got.Thread.Goal) != sideChatTaskCharacters {
		t.Fatalf("thread preview metadata or goal cap differs")
	}
	if got.Latest.Status != TurnRunning || got.Latest.Model != active.Model || got.Latest.Error != "" || utf8.RuneCountInString(got.Latest.UserText) != sideChatTaskCharacters {
		t.Fatalf("active turn metadata or task cap differs")
	}
	if len(got.Events) != sideChatContextRows {
		t.Fatalf("events=%d", len(got.Events))
	}
	for i, event := range got.Events {
		if !strings.HasPrefix(event.Text, fmt.Sprintf("%d-", i+3)) || utf8.RuneCountInString(event.Text) != sideChatEventCharacters || event.Err != "" {
			t.Fatalf("event %d order, cap or projection differs", i)
		}
	}

	// A thread tail dominated by tool activity does not page the whole log
	// to fill the prose quota.
	for range sideChatTailRows {
		if err := s.AppendEvent(&Event{ThreadID: th.ID, TurnID: active.ID, Kind: "tool_result", Text: "tool output"}); err != nil {
			t.Fatal(err)
		}
	}
	got, err = s.ReadSideChatContext(t.Context(), th.ID, nil)
	if err != nil || len(got.Events) != 0 || got.Latest.Status != TurnRunning {
		t.Fatalf("bounded tool-only window: events=%d latest=%q err=%v", len(got.Events), got.Latest.Status, err)
	}
}

func TestSideChatReadSnapshotPreservesMissingAndStorageErrors(t *testing.T) {
	s := open(t)
	th := mustThread(t, s)
	if _, err := s.ReadSideChatContext(t.Context(), "absent", nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing thread error = %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.ReadSideChatContext(ctx, th.ID, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled snapshot error = %v", err)
	}
	if _, err := s.SearchSideChatEvidence(ctx, th.ID, "term"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled evidence search error = %v", err)
	}
	if _, err := s.RecentSideChatEvidence(ctx, th.ID); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled recent evidence error = %v", err)
	}
	for _, table := range []string{"events", "turns", "threads"} {
		if err := s.db.Exec("DROP TABLE " + table).Error; err != nil {
			t.Fatal(err)
		}
		if got, err := s.ReadSideChatContext(t.Context(), th.ID, &SideChatMessageRef{TurnID: "turn", Seq: 1}); err == nil || !strings.Contains(err.Error(), "no such table: "+table) || got.Thread.ProviderID != "" {
			t.Fatalf("snapshot with %s missing: got=%+v err=%v", table, got, err)
		}
	}
}

func TestSideChatSelectedMessageReadsOnlyVisibleTextFromTheExactTask(t *testing.T) {
	s := open(t)
	thread, other := mustThread(t, s), mustThread(t, s)
	active := &Turn{ThreadID: thread.ID, Status: TurnDone}
	quiet := &Turn{ThreadID: thread.ID, Status: TurnDone, Quiet: true}
	foreign := &Turn{ThreadID: other.ID, Status: TurnDone}
	for _, turn := range []*Turn{active, quiet, foreign} {
		if err := s.CreateTurn(turn); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name string
		row  Event
		want bool
	}{
		{"saved message", Event{ThreadID: thread.ID, TurnID: active.ID, Kind: "agent_message"}, true},
		{"quiet turn", Event{ThreadID: thread.ID, TurnID: quiet.ID, Kind: "user_message"}, false},
		{"foreign thread", Event{ThreadID: other.ID, TurnID: foreign.ID, Kind: "user_message"}, false},
		{"reasoning", Event{ThreadID: thread.ID, TurnID: active.ID, Kind: "reasoning"}, false},
		{"diagnostic", Event{ThreadID: thread.ID, TurnID: active.ID, Kind: "agent_message", Err: "private"}, false},
		{"work record", Event{ThreadID: thread.ID, TurnID: active.ID, Kind: "agent_message", WorkRecordPayload: true}, false},
		{"foreign provenance", Event{ThreadID: thread.ID, TurnID: active.ID, Kind: "agent_message", SourceThreadID: other.ID}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := tc.row
			row.Text = strings.Repeat("界", sideChatTaskCharacters+1)
			if err := s.AppendEvent(&row); err != nil {
				t.Fatal(err)
			}
			got, err := s.ReadSideChatContext(t.Context(), thread.ID, &SideChatMessageRef{TurnID: row.TurnID, Seq: row.Seq})
			if err != nil {
				t.Fatal(err)
			}
			if tc.want && (got.Selected.Kind != row.Kind || utf8.RuneCountInString(got.Selected.Text) != sideChatTaskCharacters) {
				t.Fatal("selected source lost its kind or text limit")
			}
			if !tc.want && got.Selected.Text != "" {
				t.Fatal("excluded source reached the selected message")
			}
			stale, err := s.ReadSideChatContext(t.Context(), thread.ID, &SideChatMessageRef{TurnID: "rewound-turn", Seq: row.Seq})
			if err != nil || stale.Selected.Text != "" {
				t.Fatalf("stale source with a mismatched turn: %v", err)
			}
		})
	}
}

func TestSideChatEvidenceKeepsTaskRecordsAndDropsPrivateText(t *testing.T) {
	s := open(t)
	th := mustThread(t, s)
	other := mustThread(t, s)
	quiet := &Turn{ThreadID: th.ID, Status: TurnDone, Quiet: true}
	active := &Turn{ThreadID: th.ID, Status: TurnDone}
	if err := s.CreateTurn(quiet); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateTurn(active); err != nil {
		t.Fatal(err)
	}
	events := []Event{
		{ThreadID: th.ID, TurnID: active.ID, Kind: "tool_result", Text: "100% recorded"},
		{ThreadID: th.ID, TurnID: active.ID, Kind: "tool_result", Text: "1000 recorded"},
		{ThreadID: th.ID, TurnID: active.ID, Kind: "tool_result", Text: "a_b recorded"},
		{ThreadID: th.ID, TurnID: active.ID, Kind: "tool_result", Text: "axb recorded"},
		{ThreadID: th.ID, TurnID: active.ID, Kind: "reasoning", Text: "100% recorded"},
		{ThreadID: th.ID, TurnID: quiet.ID, Kind: "tool_result", Text: "100% recorded"},
		{ThreadID: other.ID, Kind: "tool_result", Text: "100% recorded"},
		{ThreadID: th.ID, TurnID: active.ID, Kind: "tool_result", Text: "   "},
	}
	for i := range sideChatEvidenceRows + 1 {
		events = append(events, Event{ThreadID: th.ID, TurnID: active.ID, Kind: "tool_result", AgentID: "worker", Text: fmt.Sprintf("later-record-%d", i)})
	}
	for i := range events {
		if err := s.AppendEvent(&events[i]); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.ReadSideChatContext(t.Context(), th.ID, nil)
	if err != nil || got.Thread.ID != th.ID {
		t.Fatalf("thread identity = %+v err=%v", got.Thread, err)
	}
	recent, err := s.RecentSideChatEvidence(t.Context(), th.ID)
	if err != nil || len(recent) != sideChatEvidenceRows {
		t.Fatalf("recent evidence = %+v err=%v", recent, err)
	}
	if recent[0].Text != "later-record-1" || recent[len(recent)-1].Text != fmt.Sprintf("later-record-%d", sideChatEvidenceRows) || recent[0].AgentID != "worker" {
		t.Fatalf("recent evidence order = %+v", recent)
	}
	percent, err := s.SearchSideChatEvidence(t.Context(), th.ID, "100%")
	if err != nil || len(percent) != 1 || percent[0].Text != "100% recorded" || percent[0].Kind != "tool_result" {
		t.Fatalf("literal percent search = %+v err=%v", percent, err)
	}
	underscore, err := s.SearchSideChatEvidence(t.Context(), th.ID, "a_b")
	if err != nil || len(underscore) != 1 || underscore[0].Text != "a_b recorded" {
		t.Fatalf("literal underscore search = %+v err=%v", underscore, err)
	}
	blank, err := s.SearchSideChatEvidence(t.Context(), th.ID, "  ")
	if err != nil || len(blank) != 0 {
		t.Fatalf("blank evidence survived search = %+v err=%v", blank, err)
	}
}

func TestSideChatReadSnapshotKeepsRequestAfterNotedQuote(t *testing.T) {
	s := open(t)
	longQuote := strings.Repeat("quoted evidence ", 600)
	quote := "<selected_text>\n" + longQuote + "\n</selected_text>"
	first := quote + "\n<selected_text_note>\nfirst </ selected_text_note>\n</selected_text_note>"
	mixed := first + "\n\n" + quote + "\n\n" + quote + "\n<selected_text_note>\nsecond\n</selected_text_note>"
	const openRequest, closeRequest = "<user_request>\n", "\n</user_request>"
	cases := []struct {
		name     string
		userText string
		want     string
	}{
		{
			name:     "noted quote with overall request",
			userText: "<selected_text>\n" + longQuote + "\n</selected_text>\n<selected_text_note>\nverify this\n</selected_text_note>\n\n<user_request>\ncompare both\n</user_request>",
			want:     openRequest + "compare both" + closeRequest,
		},
		{
			name:     "noted quote without overall request",
			userText: "<selected_text>\n" + longQuote + "\n</selected_text>\n<selected_text_note>\nonly per-quote prompt\n</selected_text_note>",
			want:     openRequest + "only per-quote prompt" + closeRequest,
		},
		{"mixed long quotes", mixed, openRequest + "first </ selected_text_note> second" + closeRequest},
		{"last quote without note", first + "\n\n" + quote, openRequest + "first </ selected_text_note>" + closeRequest},
		{"overall wins", mixed + "\n\n" + openRequest + "overall" + closeRequest, openRequest + "overall" + closeRequest},
		{"bounded unicode", quote + "\n<selected_text_note>\n" + strings.Repeat("界", 5000) + "\n</selected_text_note>",
			openRequest + strings.Repeat("界", sideChatTaskCharacters-len(openRequest+closeRequest)) + closeRequest},
		{"unfinished note", "<selected_text>\na\n</selected_text>\n<selected_text_note>\nb", "<selected_text>\na\n</selected_text>\n<selected_text_note>\nb"},
		{"blank note", "<selected_text>\na\n</selected_text>\n<selected_text_note>\n \n</selected_text_note>",
			"<selected_text>\na\n</selected_text>\n<selected_text_note>\n \n</selected_text_note>"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			th := mustThread(t, s)
			turn := &Turn{ThreadID: th.ID, Status: TurnRunning, UserText: tc.userText}
			if err := s.CreateTurn(turn); err != nil {
				t.Fatal(err)
			}
			got, err := s.ReadSideChatContext(t.Context(), th.ID, nil)
			if err != nil {
				t.Fatal(err)
			}
			if got.Latest.UserText != tc.want {
				t.Fatalf("side chat user_text = %.80q, want %.80q", got.Latest.UserText, tc.want)
			}
		})
	}
}
