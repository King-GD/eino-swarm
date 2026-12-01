package store

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestPeerDraftIsImmutableScopedAndDurable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "peer.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx := t.Context()
	p := &Project{ID: "project", Name: "Owner"}
	if err := s.CreateProject(p); err != nil {
		t.Fatal(err)
	}
	th := &Thread{ID: "source", ProjectID: p.ID}
	other := &Thread{ID: "other"}
	for _, row := range []*Thread{th, other} {
		if err := s.CreateThread(row); err != nil {
			t.Fatal(err)
		}
	}
	fake := time.Now().Add(-time.Hour)
	req := PeerDraft{
		ThreadID: th.ID, DeviceID: "id-from-device-roster", DeviceName: "Office PC",
		ProjectID: "project-on-office-pc", Title: "Inspect input", Text: "Summarize the input",
		CreatedAt: fake, SentAt: &fake,
	}
	first, err := s.PutPeerDraft(ctx, req)
	if err != nil || first.ID == "" || first.DeviceName != req.DeviceName ||
		first.SentAt != nil || !first.CreatedAt.After(fake) {
		t.Fatalf("unexpected new draft: %+v %v", first, err)
	}
	req.ID = first.ID
	dup, err := s.PutPeerDraft(ctx, req)
	if err != nil || !dup.CreatedAt.Equal(first.CreatedAt) {
		t.Fatalf("retry changed stored time: %+v %v", dup, err)
	}
	changed := req
	changed.Text = "new text"
	if _, err := s.PutPeerDraft(ctx, changed); !errors.Is(err, ErrPeerConflict) {
		t.Fatalf("existing proposal changed: %v", err)
	}
	if _, err := s.GetPeerDraft(ctx, other.ID, first.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign task could read draft: %v", err)
	}
	if err := s.MarkPeerDraftSent(ctx, other.ID, first.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign task could fake delivery: %v", err)
	}
	if err := s.MarkPeerDraftSent(ctx, th.ID, first.ID); err != nil {
		t.Fatal(err)
	}
	sent, err := s.GetPeerDraft(ctx, th.ID, first.ID)
	if err != nil || sent.SentAt == nil {
		t.Fatalf("missing receipt: %+v %v", sent, err)
	}
	if err := s.MarkPeerDraftSent(ctx, th.ID, first.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	list, err := reopened.ListPeerDrafts(ctx, th.ID)
	if err != nil || len(list) != 1 || list[0].SentAt == nil || !list[0].SentAt.Equal(*sent.SentAt) {
		t.Fatalf("missing or overwritten delivery after restart: %+v %v", list, err)
	}
	if err := reopened.DeleteProject(p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.GetPeerDraft(ctx, th.ID, first.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted owner left a downloadable draft: %v", err)
	}
	req.ID = ""
	if _, err := reopened.PutPeerDraft(ctx, req); !errors.Is(err, ErrNotFound) {
		t.Fatalf("late callback recreated a deleted owner's draft: %v", err)
	}
}

func TestPeerDraftLimitsPendingProposalsAndRejectsBlankInput(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "peer.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx := t.Context()
	owner := &Thread{ID: "task"}
	if err := s.CreateThread(owner); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PutPeerDraft(ctx, PeerDraft{ThreadID: owner.ID}); !errors.Is(err, ErrPeerDraftInvalid) {
		t.Fatalf("blank proposal persisted: %v", err)
	}
	draft := PeerDraft{ThreadID: owner.ID, DeviceID: "target-device", Title: "Review input", Text: "Review the selected file"}
	for range maxPendingPeerDrafts {
		if _, err := s.PutPeerDraft(ctx, draft); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.PutPeerDraft(ctx, draft); !errors.Is(err, ErrPeerDraftLimit) {
		t.Fatalf("pending proposal quota was ignored: %v", err)
	}
	rows, err := s.ListPeerDrafts(ctx, owner.ID)
	if err != nil || len(rows) != maxPendingPeerDrafts {
		t.Fatalf("unexpected pending proposals: %d %v", len(rows), err)
	}
	if err := s.MarkPeerDraftSent(ctx, owner.ID, rows[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PutPeerDraft(ctx, draft); err != nil {
		t.Fatalf("a sent proposal consumed pending capacity: %v", err)
	}
	if err := s.DeleteThread(owner.ID); err != nil {
		t.Fatal(err)
	}
	rows, err = s.ListPeerDrafts(ctx, owner.ID)
	if err != nil || len(rows) != 0 {
		t.Fatalf("deleted task still lists drafts: %+v %v", rows, err)
	}
}
