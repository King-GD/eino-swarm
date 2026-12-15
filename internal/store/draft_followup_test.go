package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"gorm.io/gorm"
)

func TestDraftFromWaitingRequestKeepsItsScopeAndRevision(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "waiting.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	for _, tc := range []struct {
		name                     string
		queued, editing, clicked bool
	}{
		{"restricted source", true, false, false},
		{"planning at save", false, true, false},
		{"planning at click", false, false, true},
		{"ordinary request", false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			th := &Thread{Title: "Pending"}
			if err := s.CreateThread(th); err != nil {
				t.Fatal(err)
			}
			f, err := s.EnqueueFollowupInput(th.ID, "first version", nil, nil, tc.queued)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.UpdateThread(th.ID, map[string]any{"plan_mode": tc.editing}); err != nil {
				t.Fatal(err)
			}
			ref := &DraftFollowup{ID: f.ID, Seq: &f.Seq}
			d := ComposerDraft{Key: "thread:" + th.ID, Text: f.Text, FromFollowup: ref, PlanningOnly: tc.clicked}
			want := tc.queued || tc.editing || tc.clicked
			saved, err := s.SaveComposerDraft(ctx, d, nil)
			if err != nil || saved.PlanningOnly != want {
				t.Fatalf("save = %+v, %v", saved, err)
			}
			got, err := s.GetComposerDraft(ctx, d.Key)
			if err != nil || got.PlanningOnly != want || got.FromFollowup != nil {
				t.Fatalf("reopened = %+v, %v", got, err)
			}
			later, err := s.RequeueFollowup(th.ID, f.ID, "newer input")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.TakeFollowupRevision(th.ID, f.ID, ref.Seq); !errors.Is(err, ErrDraftFollowupChanged) {
				t.Fatalf("lost concurrent edit: %v", err)
			}
			if _, err := s.GetFollowup(th.ID, f.ID); err != nil {
				t.Fatal(err)
			}
			cleared, err := s.ClearComposerDraft(ctx, saved.Key, saved.Revision)
			if err != nil {
				t.Fatal(err)
			}
			d.Revision = cleared.Revision
			if _, err := s.SaveComposerDraft(ctx, d, nil); !errors.Is(err, ErrDraftFollowupChanged) {
				t.Fatalf("stale import = %v", err)
			}
			unmodified, err := s.GetComposerDraft(ctx, d.Key)
			if err != nil || unmodified.Revision != cleared.Revision || unmodified.Text != "" {
				t.Fatalf("stale import modified draft: %+v, %v", unmodified, err)
			}
			removed, err := s.TakeFollowupRevision(th.ID, f.ID, &later.Seq)
			if err != nil || removed.Text != later.Text {
				t.Fatalf("take current = %+v, %v", removed, err)
			}
		})
	}
}

func TestDraftFromASteerUsesTheOriginalTurnAndThread(t *testing.T) {
	yes, no := true, false
	for _, tc := range []struct {
		name                   string
		origin                 *bool
		editing, clicked, want bool
	}{
		{"planning", &yes, false, false, true},
		{"legacy", nil, false, false, true},
		{"current mode", &no, true, false, true},
		{"observed at click", &no, false, true, true},
		{"ordinary", &no, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, th, _ := claimQueue(t)
			turn := &Turn{ThreadID: th.ID, PlanModeAtStart: tc.origin}
			if err := s.CreateTurn(turn); err != nil {
				t.Fatal(err)
			}
			event := &Event{ThreadID: th.ID, TurnID: turn.ID, Kind: "steer", Text: "retained"}
			if err := s.AppendEvent(event); err != nil {
				t.Fatal(err)
			}
			if err := s.UpdateThread(th.ID, map[string]any{"plan_mode": tc.editing}); err != nil {
				t.Fatal(err)
			}
			in := ComposerDraft{Key: "thread:" + th.ID, FromSteerSeq: &event.Seq, Text: event.Text, PlanningOnly: tc.clicked}
			got, err := s.SaveComposerDraft(t.Context(), in, nil)
			if err != nil || got.FromSteerSeq != nil || got.PlanningOnly != tc.want {
				t.Fatalf("steer copy = %+v, %v", got, err)
			}
		})
	}
}

func TestSteerDraftRequiresOneMatchingSourceAndReadableMode(t *testing.T) {
	s, th, item := claimQueue(t)
	_, other := completionEvent(t, s, th.ID, "agent_message")
	_, event := completionEvent(t, s, th.ID, "steer")
	zero := int64(0)
	key := "thread:" + th.ID
	for _, bad := range []ComposerDraft{
		{Key: key, FromSteerSeq: &zero},
		{Key: "new:home", FromSteerSeq: &event.Seq},
		{Key: key, FromSteerSeq: &event.Seq, FromFollowup: &DraftFollowup{ID: item.ID, Seq: &item.Seq}},
		{Key: key, FromSteerSeq: &event.Seq, State: "sending"},
	} {
		if _, err := s.SaveComposerDraft(t.Context(), bad, nil); !errors.Is(err, ErrInvalidDraft) {
			t.Fatalf("bad draft = %v", err)
		}
	}
	in := ComposerDraft{Key: key, FromSteerSeq: &other.Seq, Text: "edited"}
	if _, err := s.SaveComposerDraft(t.Context(), in, nil); !errors.Is(err, ErrDraftFollowupChanged) {
		t.Fatalf("different event = %v", err)
	}
	failure := errors.New("steer origin unreadable")
	if err := s.db.Callback().Query().Before("gorm:query").Register("test:fail_steer_source", func(tx *gorm.DB) {
		if tx.Statement.Table == "events" {
			_ = tx.AddError(failure)
		}
	}); err != nil {
		t.Fatal(err)
	}
	in.FromSteerSeq = &event.Seq
	if _, err := s.SaveComposerDraft(t.Context(), in, nil); !errors.Is(err, failure) {
		t.Fatalf("source error = %v", err)
	}
	if got, err := s.GetComposerDraft(t.Context(), key); err != nil || got.Revision != 0 {
		t.Fatalf("failed copy changed draft = %+v, %v", got, err)
	}
}

func TestInvalidQueueSourceCannotReplaceDraft(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "waiting.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	th := &Thread{Title: "Other"}
	if err := s.CreateThread(th); err != nil {
		t.Fatal(err)
	}
	foreign := &Thread{Title: "Foreign"}
	if err := s.CreateThread(foreign); err != nil {
		t.Fatal(err)
	}
	row, err := s.EnqueueFollowupInput(th.ID, "file", []string{"input.bin"}, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	source := &DraftFollowup{ID: row.ID, Seq: &row.Seq}
	for _, tc := range []struct {
		key  string
		ref  *DraftFollowup
		want error
	}{
		{"new:home", source, ErrInvalidDraft},
		{"thread:" + th.ID, &DraftFollowup{ID: row.ID}, ErrInvalidDraft},
		{"thread:" + th.ID, &DraftFollowup{Seq: &row.Seq}, ErrInvalidDraft},
		{"thread:" + foreign.ID, source, ErrDraftFollowupChanged},
		{"thread:" + th.ID, source, ErrDraftFollowupChanged},
	} {
		in := ComposerDraft{Key: tc.key, Text: "copy", FromFollowup: tc.ref}
		if _, err := s.SaveComposerDraft(context.Background(), in, nil); !errors.Is(err, tc.want) {
			t.Fatalf("source %+v, key %q: %v", tc.ref, tc.key, err)
		}
	}
	if _, err := s.GetFollowup(th.ID, row.ID); err != nil {
		t.Fatal(err)
	}
}

// A missing permission read cannot be interpreted as an execution grant.
// Keep the callback on this test's private store for its entire lifetime.
func TestQueueDraftDoesNotGuessAfterAFailedScopeRead(t *testing.T) {
	for _, table := range []string{"followups", "threads"} {
		t.Run(table, func(t *testing.T) {
			s, th, row := claimQueue(t)
			failure := errors.New("cannot read planning scope")
			if err := s.db.Callback().Query().Before("gorm:query").Register("test:fail_draft_source_scope", func(tx *gorm.DB) {
				if tx.Statement.Table == table && (table != "threads" || len(tx.Statement.Selects) == 1 && tx.Statement.Selects[0] == "plan_mode") {
					_ = tx.AddError(failure)
				}
			}); err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			d := ComposerDraft{Key: "thread:" + th.ID, Text: row.Text, FromFollowup: &DraftFollowup{ID: row.ID, Seq: &row.Seq}}
			if _, err := s.SaveComposerDraft(ctx, d, nil); !errors.Is(err, failure) {
				t.Fatalf("failure = %v", err)
			}
			current, err := s.GetComposerDraft(ctx, d.Key)
			if err != nil || current.Revision != 0 || current.Text != "" {
				t.Fatalf("saved a draft on failed scope read: %+v, %v", current, err)
			}
		})
	}
}
