package store

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// Catch-up and the phone projection read ClientEventColumns. A thinking
// segment that never leaves SQLite would collapse again after reload.
func TestClientEventsKeepReasoningSegmentIdentity(t *testing.T) {
	s := open(t)
	th := &Thread{}
	if err := s.CreateThread(th); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(&Event{ThreadID: th.ID, Kind: "reasoning", MessageID: "legacy", Text: "old thought"}); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(&Event{ThreadID: th.ID, Kind: "reasoning", MessageID: "output", ReasoningSegment: 2, Text: "later thought"}); err != nil {
		t.Fatal(err)
	}
	client, err := s.ListClientEvents(th.ID, 0, 0)
	if err != nil || len(client) != 2 {
		t.Fatalf("client=%+v err=%v", client, err)
	}
	legacy, err := json.Marshal(client[0])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(legacy), "reasoning_segment") {
		t.Fatalf("legacy row received a fabricated segment: %s", legacy)
	}
	if client[1].ReasoningSegment != 2 || client[1].MessageID != "output" || client[1].Text != "later thought" {
		t.Fatalf("client catch-up lost the segment: %+v", client[1])
	}
}

func TestReasoningSegmentSurvivesReopenWithoutChangingLegacyRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	withThreads(t, s, "thread")
	if err := s.AppendEvent(&Event{ThreadID: "thread", Kind: "reasoning", MessageID: "legacy", Text: "old thought"}); err != nil {
		t.Fatal(err)
	}
	if err := s.DB().Exec("DROP TRIGGER startup_recovery_event_added").Error; err != nil {
		t.Fatal(err)
	}
	if err := s.DB().Exec("ALTER TABLE events DROP COLUMN reasoning_segment").Error; err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(&Event{ThreadID: "thread", Kind: "reasoning", MessageID: "output", ReasoningSegment: 1, Text: "later thought"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	events, err := s.ListEvents("thread", 0, 0)
	if err != nil || len(events) != 2 {
		t.Fatalf("replay: %+v, %v", events, err)
	}
	legacy, err := json.Marshal(events[0])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(legacy), "reasoning_segment") {
		t.Fatalf("legacy row received a fabricated segment: %s", legacy)
	}
	if events[1].ReasoningSegment != 1 || events[1].Text != "later thought" {
		t.Fatalf("reopened store lost the thinking segment: %+v", events[1])
	}
}
