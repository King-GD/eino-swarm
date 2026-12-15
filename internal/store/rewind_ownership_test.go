package store

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// A fast title request may finish before the turn publishes its user event.
// Removing that turn must remove its evidence even when the cut seq is later.
func TestRewindDeletesMetadataOwnedByTheRemovedTurnBeforeItsUserEvent(t *testing.T) {
	s := open(t)
	th := &Thread{Title: "rewind ownership"}
	if err := s.CreateThread(th); err != nil {
		t.Fatal(err)
	}
	kept := seedTurn(t, s, th.ID, "user_message", "earlier input")
	dropped := &Turn{ThreadID: th.ID, UserText: "later input"}
	if err := s.CreateTurn(dropped); err != nil {
		t.Fatal(err)
	}
	title := &Event{ThreadID: th.ID, TurnID: dropped.ID, Kind: "title", AgentID: "title-namer", Text: "early metadata"}
	interleaved := &Event{ThreadID: th.ID, TurnID: kept.ID, Kind: "notice", Text: "retained metadata"}
	cut := &Event{ThreadID: th.ID, TurnID: dropped.ID, Kind: "user_message", AgentID: "manager", Text: dropped.UserText}
	for _, event := range []*Event{title, interleaved, cut} {
		if err := s.AppendEvent(event); err != nil {
			t.Fatal(err)
		}
	}
	if title.Seq >= cut.Seq {
		t.Fatal("metadata did not precede the cut")
	}
	marker, _, err := s.TruncateFromEventSeq(th.ID, cut.Seq)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := s.GetEvent(th.ID, marker.Seq)
	if err != nil || marker.Seq <= cut.Seq || !reflect.DeepEqual(receipt.RewindTurns, []string{dropped.ID}) {
		t.Fatalf("replayed cut ownership = %+v, %v", receipt, err)
	}
	events, err := s.ListEvents(th.ID, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	keptEvidence := false
	for _, event := range events {
		if event.TurnID == dropped.ID {
			t.Fatalf("removed turn retained earlier evidence: %+v", event)
		}
		keptEvidence = keptEvidence || event.Seq == interleaved.Seq
	}
	if !keptEvidence {
		t.Fatal("rewind removed an earlier retained turn's evidence")
	}
}

func TestSkippedRewindInsertRollsBackTheEdit(t *testing.T) {
	for _, target := range []struct{ table, when string }{
		{"events", "NEW.kind = 'rewound'"},
		{"events", "NEW.kind = 'history_report_requested'"},
		{"events", "NEW.kind = 'user_message'"},
		{"turns", "1 = 1"},
		{"messages", "1 = 1"},
	} {
		t.Run(target.table+"/"+target.when, func(t *testing.T) {
			s := open(t)
			th := &Thread{Title: "original thread"}
			if err := s.CreateThread(th); err != nil {
				t.Fatal(err)
			}
			original := seedTurn(t, s, th.ID, "user_message", "original input")
			cut, err := firstUserEvent(s, original.ID)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.EnqueueFollowup(th.ID, "waiting input"); err != nil {
				t.Fatal(err)
			}
			if err := s.db.Exec("CREATE TRIGGER skip_edit_insert BEFORE INSERT ON " + target.table +
				" WHEN " + target.when + " BEGIN SELECT RAISE(IGNORE); END").Error; err != nil {
				t.Fatal(err)
			}
			turn := &Turn{ThreadID: th.ID, UserText: "edited input", PlanModeAtStart: &th.PlanMode}
			if _, _, err := s.ReplaceFromEventSeq(cut.Seq, &RewindReplacement{
				Turn: turn, Message: Message{Role: "user", Content: turn.UserText},
				BeforeUser: &Event{Kind: "history_report_requested"}, UserEvent: Event{Kind: "user_message", Text: turn.UserText},
			}); err == nil || !strings.Contains(err.Error(), "expected one rewind insert, got 0") {
				t.Fatalf("edit acknowledged a skipped insert: %v", err)
			}
			if rows, err := s.ListTurns(th.ID); err != nil || len(rows) != 1 || rows[0].ID != original.ID {
				t.Fatalf("original turn after edit refusal = %+v, %v", rows, err)
			}
			if input, err := s.GetEvent(th.ID, cut.Seq); err != nil || input.Text != "original input" {
				t.Fatalf("original input after edit refusal = %+v, %v", input, err)
			}
			if queue, err := s.ListFollowups(th.ID); err != nil || len(queue) != 1 || queue[0].Text != "waiting input" {
				t.Fatalf("queue after edit refusal = %+v, %v", queue, err)
			}
		})
	}
}

func TestReopenedStoreCommitsAnEditWithItsUploadAndTranscript(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rewind-upload.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	thread := &Thread{Title: "edit with evidence"}
	if err := s.CreateThread(thread); err != nil {
		t.Fatal(err)
	}
	seedTurn(t, s, thread.ID, "user_message", "keep this context")
	original := seedTurn(t, s, thread.ID, "user_message", "replace this input")
	cut, err := firstUserEvent(s, original.ID)
	if err != nil {
		t.Fatal(err)
	}
	upload := Attachment{ThreadID: thread.ID, RelPath: "uploads/evidence.txt"}
	if err := s.AddAttachment(&upload); err != nil {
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
	const edited = "replace this input with evidence"
	replace := func(attachment Attachment) (Event, *RewindReplacement, error) {
		edit := &RewindReplacement{
			Turn: &Turn{ThreadID: thread.ID, UserText: edited, PlanModeAtStart: &thread.PlanMode}, Message: Message{Role: "user", Content: edited},
			Attachments: []Attachment{attachment}, BeforeUser: &Event{Kind: "history_report_requested"},
			UserEvent: Event{Kind: "user_message", Text: edited},
		}
		marker, _, err := s.ReplaceFromEventSeq(cut.Seq, edit)
		return marker, edit, err
	}
	if _, _, err := replace(Attachment{RelPath: "uploads/missing"}); err == nil {
		t.Fatal("edit committed with a missing upload")
	}
	if err := s.db.Exec(`CREATE TRIGGER refuse_edit BEFORE INSERT ON events
		WHEN NEW.kind = 'rewound' BEGIN SELECT RAISE(ABORT, 'marker error'); END`).Error; err != nil {
		t.Fatal(err)
	}
	if _, _, err := replace(upload); err == nil || !strings.Contains(err.Error(), "marker error") {
		t.Fatalf("edit accepted an unsuccessful marker write: %v", err)
	}
	if err := s.db.Exec(`DROP TRIGGER refuse_edit`).Error; err != nil {
		t.Fatal(err)
	}
	marker, edit, err := replace(upload)
	if err != nil {
		t.Fatal(err)
	}
	if rows, err := s.ListEvents(thread.ID, marker.Seq, 0); err != nil || len(rows) != 2 ||
		rows[0].Kind != "history_report_requested" || rows[1].Text != edited || rows[1].TurnID != edit.Turn.ID {
		t.Fatalf("committed edit transcript = %+v, %v", rows, err)
	}
	if files, err := s.ListAttachments(thread.ID); err != nil || len(files) != 1 || files[0].TurnID != edit.Turn.ID {
		t.Fatalf("committed edit upload ownership = %+v, %v", files, err)
	}
	if messages, err := s.ListMessages(thread.ID); err != nil || len(messages) < 2 ||
		messages[len(messages)-1].Content != edited || messages[len(messages)-1].TurnID != edit.Turn.ID {
		t.Fatalf("reopened message order after edit = %+v, %v", messages, err)
	}
}

// A peer can reach a newly admitted turn before its user event is recorded.
// Deleting that earlier owned event must not hide a reused seq after restart.
func TestRewindOwnedPreCutMessageDoesNotHideTheRestartInbox(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rewind.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	th := &Thread{Title: "rewind early peer"}
	if err := s.CreateThread(th); err != nil {
		t.Fatal(err)
	}
	turn := &Turn{ThreadID: th.ID}
	if err := s.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	peer := &Event{ThreadID: th.ID, TurnID: turn.ID, Kind: "task_message", Text: "early peer"}
	cut := &Event{ThreadID: th.ID, TurnID: turn.ID, Kind: "user_message"}
	for _, event := range []*Event{peer, cut} {
		if err := s.AppendEvent(event); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.AdvanceTaskMessageCursor(th.ID, peer.Seq); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.TruncateFromEventSeq(th.ID, cut.Seq); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	next := &Event{ThreadID: th.ID, Kind: "task_message", Text: "new after restart"}
	if err := s.AppendEvent(next); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetThread(th.ID)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := s.ListEventsOfKind(th.ID, "task_message", got.TaskMessageThroughSeq, 20)
	if err != nil || len(rows) != 1 || rows[0].Text != next.Text || got.TaskMessageThroughSeq != 0 {
		t.Fatalf("new inbox hidden: cursor=%d newseq=%d rows=%+v err=%v", got.TaskMessageThroughSeq, next.Seq, rows, err)
	}
}

// Clamping a removed cursor may move it backwards, never past retained unread
// peers. Interleaved events can belong to different turns in one conversation.
func TestRewindCursorClampPreservesUnreadRetainedPeers(t *testing.T) {
	for _, read := range []string{"retained", "removed-before-unread", "removed-after-unread"} {
		t.Run(read, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "rewind.db")
			s, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = s.Close() })
			th := &Thread{Title: "rewind retained peers"}
			if err := s.CreateThread(th); err != nil {
				t.Fatal(err)
			}
			kept := seedTurn(t, s, th.ID, "user_message", "earlier input")
			dropped := &Turn{ThreadID: th.ID}
			if err := s.CreateTurn(dropped); err != nil {
				t.Fatal(err)
			}
			retained := &Event{ThreadID: th.ID, TurnID: kept.ID, Kind: "task_message", Text: "read retained peer"}
			early := &Event{ThreadID: th.ID, TurnID: dropped.ID, Kind: "task_message", Text: "removed before unread"}
			unread := &Event{ThreadID: th.ID, TurnID: kept.ID, Kind: "task_message", Text: "unread retained peer"}
			late := &Event{ThreadID: th.ID, TurnID: dropped.ID, Kind: "task_message", Text: "removed after unread"}
			cut := &Event{ThreadID: th.ID, TurnID: dropped.ID, Kind: "user_message"}
			for _, event := range []*Event{retained, early, unread, late, cut} {
				if err := s.AppendEvent(event); err != nil {
					t.Fatal(err)
				}
			}
			cursor := map[string]*Event{"retained": retained, "removed-before-unread": early, "removed-after-unread": late}[read].Seq
			if err := s.AdvanceTaskMessageCursor(th.ID, cursor); err != nil {
				t.Fatal(err)
			}
			if _, _, err := s.TruncateFromEventSeq(th.ID, cut.Seq); err != nil {
				t.Fatal(err)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			s, err = Open(path)
			if err != nil {
				t.Fatal(err)
			}
			next := &Event{ThreadID: th.ID, Kind: "task_message", Text: "new after restart"}
			if err := s.AppendEvent(next); err != nil {
				t.Fatal(err)
			}
			got, err := s.GetThread(th.ID)
			if err != nil {
				t.Fatal(err)
			}
			wantCursor, want := cursor, []string{unread.Text, next.Text}
			if read == "removed-after-unread" {
				wantCursor, want = unread.Seq, []string{next.Text}
			}
			rows, err := s.ListEventsOfKind(th.ID, "task_message", got.TaskMessageThroughSeq, 20)
			if err != nil || got.TaskMessageThroughSeq != wantCursor || len(rows) != len(want) {
				t.Fatalf("cursor=%d want=%d rows=%+v want=%v err=%v", got.TaskMessageThroughSeq, wantCursor, rows, want, err)
			}
			for i := range want {
				if rows[i].Text != want[i] {
					t.Fatalf("inbox[%d]=%q want=%q", i, rows[i].Text, want[i])
				}
			}
		})
	}
}
