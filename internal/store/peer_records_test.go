package store

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestDeletingProjectErasesPeerPayloadWithoutRevivingAConfirmedRequest(t *testing.T) {
	ctx := t.Context()
	db, err := Open(filepath.Join(t.TempDir(), "peer.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	removed := &Project{ID: "removed-project", Name: "Removed"}
	kept := &Project{ID: "kept-project", Name: "Kept"}
	for _, project := range []*Project{removed, kept} {
		if err := db.CreateProject(project); err != nil {
			t.Fatal(err)
		}
	}
	thread := &Thread{ID: "deleted-thread", ProjectID: removed.ID}
	if err := db.CreateThread(thread); err != nil {
		t.Fatal(err)
	}
	pending := PeerRecord{
		SourceDevice: "source-desktop", ID: "pending", Op: PeerDelegation,
		ProjectID: removed.ID, Title: "private title", Text: "private pending task",
		SourceThreadID: "private-source", Attachments: []PeerAttachment{{Name: "private file"}},
	}
	message := PeerRecord{
		SourceDevice: "source-desktop", ID: "message", Op: PeerMessage,
		TargetThreadID: thread.ID, Text: "private task message",
	}
	moved := PeerRecord{
		SourceDevice: "source-desktop", ID: "moved", Op: PeerDelegation,
		ProjectID: removed.ID, Title: "moved title", Text: "kept task after reassign",
	}
	for _, record := range []PeerRecord{pending, message, moved} {
		if _, err := db.SavePeerRecord(ctx, record); err != nil {
			t.Fatal(err)
		}
	}
	movedThread := &Thread{ID: "moved-thread", Title: moved.Title, ProjectID: removed.ID}
	if err := db.CreatePeerThread(ctx, moved, movedThread); err != nil {
		t.Fatal(err)
	}
	if err := db.SetThreadProject(movedThread.ID, kept.ID); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteProject(removed.ID); err != nil {
		t.Fatal(err)
	}

	for _, rec := range []PeerRecord{pending, message} {
		if _, err := db.GetPeerRecord(ctx, rec.SourceDevice, rec.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("deleted record still readable: %v", err)
		}
		if _, err := db.SavePeerRecord(ctx, rec); !errors.Is(err, ErrNotFound) {
			t.Fatalf("old request was admitted after owner deletion: %v", err)
		}
		rec.ProjectID, rec.TargetThreadID = kept.ID, ""
		if _, err := db.SavePeerRecord(ctx, rec); !errors.Is(err, ErrNotFound) {
			t.Fatalf("new target revived old request identity: %v", err)
		}
		var row PeerRecord
		err := db.DB().Where("source_device = ? AND id = ?", rec.SourceDevice, rec.ID).Take(&row).Error
		if err != nil || row.DeletedAt == nil || row.Title != "" || row.Text != "" ||
			row.SourceThreadID != "" || len(row.Attachments) != 0 {
			t.Fatalf("peer tombstone still has private content or lost its key: %+v %v", row, err)
		}
	}
	inbox, err := db.ListPeerRecords(ctx, 10)
	if err != nil || len(inbox) != 1 || inbox[0].ID != moved.ID || inbox[0].ThreadID != movedThread.ID {
		t.Fatalf("deleting the old project removed the moved task or leaked a tombstone: %+v %v", inbox, err)
	}
}
