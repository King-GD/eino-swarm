package remote

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestEventViewComposerPredictionProjectsPlainFirstItemBeforeClipping(t *testing.T) {
	first := strings.Repeat("a", 191)
	second := strings.Repeat("b", 191)
	third := strings.Repeat("c", 191)
	raw, err := json.Marshal([]string{first, second, third})
	if err != nil {
		t.Fatalf("marshal suggestions: %v", err)
	}
	if len(raw) <= 400 {
		t.Fatalf("expected encoded array > 400 chars, got %d", len(raw))
	}

	ev := store.Event{
		ThreadID: "th-1",
		TurnID:   "tn-1",
		Seq:      9,
		Kind:     engine.KindComposerPrediction,
		AgentID:  engine.ComposerPredictionAgentID,
		Text:     string(raw),
	}
	view := eventView(ev, config.RemoteConfig{EventChars: 400})
	if view.Text != first {
		t.Fatalf("eventView truncated or kept raw JSON: got %q, want %q", view.Text, first)
	}

	pushed, ok := encodeEventPush("watch", "sess-1", "th-1", ev, config.RemoteConfig{EventChars: 400})
	if !ok {
		t.Fatal("encodeEventPush failed")
	}
	var resp Response
	if err := json.Unmarshal(pushed, &resp); err != nil {
		t.Fatalf("unmarshal pushed response: %v", err)
	}
	if resp.Event == nil || resp.Event.Text != first {
		t.Fatalf("pushed event text = %#v, want %q", resp.Event, first)
	}
}

func TestEventViewComposerPredictionHandlesLegacyAndEdgeCases(t *testing.T) {
	cases := []struct {
		name  string
		text  string
		limit int
		want  string
	}{
		{
			name:  "single item JSON array for legacy phones",
			text:  `["Check the latest status"]`,
			limit: 400,
			want:  "Check the latest status",
		},
		{
			name:  "skips leading blank entries",
			text:  `["   ", "Inspect the summary", "Another step"]`,
			limit: 400,
			want:  "Inspect the summary",
		},
		{
			name:  "empty JSON array produces empty text",
			text:  `[]`,
			limit: 400,
			want:  "",
		},
		{
			name:  "blank text stays empty",
			text:  "   ",
			limit: 400,
			want:  "",
		},
		{
			name:  "legacy plain text preserved",
			text:  "Continue from the latest reply",
			limit: 400,
			want:  "Continue from the latest reply",
		},
		{
			name:  "single long item clipped as plain text",
			text:  `["1234567890abcdef"]`,
			limit: 10,
			want:  "1234567890…",
		},
		{
			name:  "legacy text starting with bracket falls back safely",
			text:  "[draft] follow up on the open question",
			limit: 400,
			want:  "[draft] follow up on the open question",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ev := store.Event{
				ThreadID: "th-1",
				TurnID:   "tn-1",
				Seq:      3,
				Kind:     engine.KindComposerPrediction,
				AgentID:  engine.ComposerPredictionAgentID,
				Text:     tc.text,
			}
			if got := eventView(ev, config.RemoteConfig{EventChars: tc.limit}).Text; got != tc.want {
				t.Fatalf("eventView().Text = %q, want %q", got, tc.want)
			}
		})
	}
}
