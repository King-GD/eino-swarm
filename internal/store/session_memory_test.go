package store

import (
	"context"
	"errors"
	"strings"
	"testing"

	"gorm.io/gorm"
)

func TestSessionMemorySnapshotWalksPagesWithoutRecoveryBodies(t *testing.T) {
	s := open(t)
	thread := &Thread{}
	if err := s.CreateThread(thread); err != nil {
		t.Fatal(err)
	}
	const ordinaryCount = 160
	for index := 0; index < ordinaryCount; index++ {
		if err := s.AppendEvent(&Event{ThreadID: thread.ID, Kind: "user_message", Text: "readable"}); err != nil {
			t.Fatal(err)
		}
	}
	checkpoint := &Event{ThreadID: thread.ID, Kind: "engine_restart_checkpoint", Text: strings.Repeat("private", 1<<18)}
	if err := s.AppendEvent(checkpoint); err != nil {
		t.Fatal(err)
	}
	last := &Event{ThreadID: thread.ID, Kind: "tool_call", Text: "call"}
	if err := s.AppendEvent(last); err != nil {
		t.Fatal(err)
	}
	if err := s.ReadSessionMemorySnapshot(t.Context(), thread.ID, func(read *Store, th *Thread, snapshot SessionMemorySnapshot) error {
		if th.ID != thread.ID || snapshot.EventID != last.ID || snapshot.ThroughSeq != last.Seq {
			t.Errorf("wrong snapshot: %+v", snapshot)
		}
		previous := snapshot.ThroughSeq + 1
		count := 0
		if err := read.ScanSessionMemoryEvents(thread.ID, 3, snapshot.ThroughSeq, func(event Event) {
			if event.Seq >= previous || event.Seq <= 3 || event.Kind == checkpoint.Kind || event.Text == "" {
				t.Errorf("unexpected scanned event kind=%s seq=%d", event.Kind, event.Seq)
			}
			previous = event.Seq
			count++
		}); err != nil {
			return err
		}
		if count != ordinaryCount-3+1 {
			t.Errorf("read %d events across pages", count)
		}
		if ended, err := read.SessionMemoryEndsWithTool(thread.ID, snapshot.ThroughSeq); err != nil || !ended {
			t.Errorf("briefing boundary ended=%v err=%v", ended, err)
		}
		if count, err := read.SessionMemoryToolCalls(thread.ID, 0, snapshot.ThroughSeq); err != nil || count != 1 {
			t.Errorf("briefing tool count=%d err=%v", count, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// The model-facing omission is a projection. The recovery record still
	// has its original stored identity and payload.
	got, err := s.GetEvent(thread.ID, checkpoint.Seq)
	if err != nil || got.Text != checkpoint.Text {
		t.Fatalf("checkpoint read bytes=%d err=%v", len(got.Text), err)
	}
}

func TestSessionMemoryUserRequestEndsAPriorHostedToolTail(t *testing.T) {
	s := open(t)
	th := &Thread{}
	if err := s.CreateThread(th); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"builtin_tool", "user_message"} {
		event := &Event{ThreadID: th.ID, Kind: kind}
		if err := s.AppendEvent(event); err != nil {
			t.Fatal(err)
		}
		ended, err := s.SessionMemoryEndsWithTool(th.ID, event.Seq)
		if err != nil || ended != (kind == "builtin_tool") {
			t.Fatalf("after %s: ended with tool=%v, err=%v", kind, ended, err)
		}
	}
}

func TestSessionGatewayEventsRespectTheSnapshotAndExcludePrivateBodies(t *testing.T) {
	s := open(t)
	th, other := &Thread{}, &Thread{}
	for _, thread := range []*Thread{th, other} {
		if err := s.CreateThread(thread); err != nil {
			t.Fatal(err)
		}
	}
	const output = `{"type":"aigateway.tool","agent":true,"schema":"agent_output.v2","status":"running","text":"public"}`
	const started = `{"type":"aigateway.tool","status":"started","arguments":"secret"}`
	const completed = `{"type":"aigateway.tool","agent":true,"status":"completed","message":"secret"}`
	add := func(ev Event) int64 {
		t.Helper()
		if ev.Kind == "" {
			ev.Kind = "builtin_tool"
		}
		if ev.ThreadID == "" {
			ev.ThreadID = th.ID
		}
		ev.TurnID, ev.AgentID = "turn", "owner"
		if err := s.AppendEvent(&ev); err != nil {
			t.Fatal(err)
		}
		return ev.Seq
	}
	add(Event{ThreadID: other.ID, Text: output})
	first := add(Event{Text: started})
	add(Event{Kind: "engine_restart_checkpoint", Text: output})
	add(Event{Text: `{"type":"aigateway.tool","status":"completed","result":"secret"}`})
	add(Event{Text: strings.Replace(output, "agent_output", "agent_reasoning", 1)})
	add(Event{Text: output, Err: "failed"})
	add(Event{Text: output, WorkRecordPayload: true})
	add(Event{Text: strings.Repeat(" ", 120000) + output})
	add(Event{Text: "{"})
	answer := add(Event{Text: output})
	end := add(Event{Text: completed})
	add(Event{Text: output})
	rows, err := s.ListSessionGatewayEvents(t.Context(), th.ID, end)
	if err != nil || len(rows) != 3 {
		t.Fatalf("projected %d events: %v", len(rows), err)
	}
	for i, seq := range []int64{first, answer, end} {
		row := rows[i]
		if row.Seq != seq || row.Kind != "builtin_tool" || row.TurnID != "turn" || row.AgentID != "owner" || strings.Contains(row.Text, "secret") || strings.Contains(row.Text, "public") != (seq == answer) {
			t.Fatalf("unexpected projection at %d: %+v", seq, row)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ListSessionGatewayEvents(t.Context(), th.ID, end); err == nil {
		t.Error("closed database was accepted")
	}
}

func TestSessionGatewayWindowBoundsStatusOnlyHistory(t *testing.T) {
	s := open(t)
	th := &Thread{}
	if err := s.CreateThread(th); err != nil {
		t.Fatal(err)
	}
	const count = 1050
	events := make([]Event, count)
	for i := range events {
		events[i] = Event{ThreadID: th.ID, TurnID: "same", Seq: int64(i + 1), Kind: "builtin_tool", Text: `{"type":"aigateway.tool","status":"started"}`}
	}
	if err := s.db.CreateInBatches(&events, 50).Error; err != nil {
		t.Fatal(err)
	}
	rows, err := s.ListSessionGatewayEvents(t.Context(), th.ID, count)
	if err != nil || len(rows) != 1024 || rows[0].Seq != count-1024+1 || rows[len(rows)-1].Seq != count {
		t.Fatalf("unexpected bounded window: %d rows, err=%v", len(rows), err)
	}
}

func TestSessionMemoryQueriesExposeStorageFailures(t *testing.T) {
	s := open(t)
	thread := &Thread{}
	if err := s.CreateThread(thread); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendEvent(&Event{ThreadID: thread.ID, Kind: "user_message", Text: "seen"}); err != nil {
		t.Fatal(err)
	}
	read := func(*Store, *Thread, SessionMemorySnapshot) error { return nil }
	if err := s.ReadSessionMemorySnapshot(t.Context(), "missing", read); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing conversation returned %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err := s.ReadSessionMemorySnapshot(ctx, thread.ID, func(reader *Store, _ *Thread, snapshot SessionMemorySnapshot) error {
		return reader.ScanSessionMemoryEvents(thread.ID, 0, snapshot.ThroughSeq, func(Event) { cancel() })
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation while reading a briefing page returned %v", err)
	}
	if err := s.db.Exec("UPDATE events SET work_record_payload = ? WHERE thread_id = ?", "invalid boolean", thread.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.ScanSessionMemoryEvents(thread.ID, 0, 1, func(Event) {}); err == nil || !strings.Contains(err.Error(), "decode briefing row") {
		t.Fatalf("a malformed briefing event must fail decoding, got %v", err)
	}
	broken := errors.New("briefing source read failed")
	if err := s.db.Callback().Query().Before("gorm:query").Register("test:blocked_briefing_boundary", func(db *gorm.DB) {
		if _, boundary := db.Statement.Dest.(*SessionMemorySnapshot); boundary {
			_ = db.AddError(broken)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.ReadSessionMemorySnapshot(t.Context(), thread.ID, read); !errors.Is(err, broken) {
		t.Fatalf("failed source boundary returned %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.ScanSessionMemoryEvents(thread.ID, 0, 1, func(Event) {}); err == nil {
		t.Fatal("a closed briefing page read must fail")
	}
	if _, err := s.SessionMemoryEndsWithTool(thread.ID, 1); err == nil {
		t.Fatal("a closed activity query must fail")
	}
	if _, err := s.SessionMemoryToolCalls(thread.ID, 0, 1); err == nil {
		t.Fatal("a closed call count must fail")
	}
	if _, err := s.SaveSessionMemory(thread, SessionMemorySnapshot{}, map[string]any{"session_memory": "unwritten"}); err == nil {
		t.Fatal("a closed writeback must fail")
	}
}

func TestSessionMemorySaveRefusesAnOldSnapshotAfterRewind(t *testing.T) {
	s := open(t)
	thread := &Thread{}
	if err := s.CreateThread(thread); err != nil {
		t.Fatal(err)
	}
	first := &Turn{ThreadID: thread.ID, UserText: "first"}
	later := &Turn{ThreadID: thread.ID, UserText: "later"}
	for _, turn := range []*Turn{first, later} {
		if err := s.CreateTurn(turn); err != nil {
			t.Fatal(err)
		}
	}
	kept := &Event{ThreadID: thread.ID, TurnID: first.ID, Kind: "user_message"}
	removed := &Event{ThreadID: thread.ID, TurnID: later.ID, Kind: "user_message"}
	for _, event := range []*Event{kept, removed} {
		if err := s.AppendEvent(event); err != nil {
			t.Fatal(err)
		}
	}
	var previous *Thread
	var snapshot SessionMemorySnapshot
	read := func(_ *Store, thread *Thread, captured SessionMemorySnapshot) error {
		previous, snapshot = thread, captured
		return nil
	}
	if err := s.ReadSessionMemorySnapshot(t.Context(), thread.ID, read); err != nil {
		t.Fatal(err)
	}
	if applied, err := s.SaveSessionMemory(previous, snapshot, map[string]any{
		"session_memory": "accepted from first turn", "session_memory_through_seq": kept.Seq,
		"session_memory_tokens": 10, "session_memory_attempt_seq": removed.Seq,
	}); err != nil || !applied {
		t.Fatalf("initial commit applied=%v err=%v", applied, err)
	}
	if err := s.ReadSessionMemorySnapshot(t.Context(), thread.ID, read); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.TruncateFromEventSeq(thread.ID, removed.Seq); err != nil {
		t.Fatal(err)
	}
	if applied, err := s.SaveSessionMemory(previous, snapshot, map[string]any{"session_memory": "discarded future"}); err != nil || applied {
		t.Fatalf("old snapshot applied=%v err=%v", applied, err)
	}
	got, err := s.GetThread(thread.ID)
	if err != nil || got.SessionMemory != "accepted from first turn" || got.SessionMemoryThroughSeq != kept.Seq || got.SessionMemoryAttemptSeq != 0 || got.SessionMemoryTokens != 0 {
		t.Fatalf("rewound summary or failed-attempt cursor lost its scope: %+v err=%v", got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := s.ReadSessionMemorySnapshot(ctx, thread.ID, read); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled snapshot returned %v", err)
	}
}
