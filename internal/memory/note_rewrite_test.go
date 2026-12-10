package memory

import (
	"errors"
	"testing"
)

func TestRewriteNotesKeepsTheIdentityAndActivityOfEveryReviewedNote(t *testing.T) {
	s := New(t.TempDir(), 1000)
	first := addActivityNote(t, s, "Published report: approved drafts only.")
	addActivityNote(t, s, "Draft: keep the approval record.")
	if _, err := s.ReadNote(first.ID); err != nil {
		t.Fatal(err)
	}
	current := readActivitySnapshot(t, s)
	if err := s.ActivateNotes(current.Records); err != nil {
		t.Fatal(err)
	}
	current = readActivitySnapshot(t, s)
	const replacement = "Publish only approved drafts.\n\nKeep the approval record for each draft."
	if _, err := s.RewriteNotesIf("", replacement); !errors.Is(err, ErrNoteRewrite) {
		t.Fatalf("rewrite without a revision returned %v", err)
	}
	if _, err := s.RewriteNotesIf(current.Rev, "One note."); !errors.Is(err, ErrNoteRewrite) {
		t.Fatalf("rewrite changed note count: %v", err)
	}
	saved, err := s.RewriteNotesIf(current.Rev, replacement)
	if err != nil || saved.Text != replacement {
		t.Fatalf("saved %+v, err: %v", saved, err)
	}
	loaded := readActivitySnapshot(t, s)
	for i, before := range current.Records {
		after := loaded.Records[i]
		if after.ID != before.ID || after.Views != before.Views || after.Activations != before.Activations ||
			!after.CreatedAt.Equal(before.CreatedAt) || !after.LastViewedAt.Equal(before.LastViewedAt) ||
			!after.LastActivatedAt.Equal(before.LastActivatedAt) || after.Generated ||
			after.Text != saved.Entries[i] || after.Text == before.Text {
			t.Fatalf("note %d lost its history after wording change: before %+v, after %+v", i, before, after)
		}
	}
}
