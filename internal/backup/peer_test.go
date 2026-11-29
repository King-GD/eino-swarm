package backup

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestPeerBackupKeepsReceiptsInScopeAndErasesOmittedTasks(t *testing.T) {
	src := seed(t)
	ctx := t.Context()
	const sourceDevice = "authenticated-remote-desktop"
	addMessage := func(threadID, id, text string) store.PeerRecord {
		t.Helper()
		row, err := src.st.SavePeerRecord(ctx, store.PeerRecord{
			SourceDevice: sourceDevice, ID: id, Op: store.PeerMessage, TargetThreadID: threadID, Text: text,
		})
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	addDelegation := func(id, text string, hasThread bool) store.PeerRecord {
		t.Helper()
		row, err := src.st.SavePeerRecord(ctx, store.PeerRecord{
			SourceDevice: sourceDevice, ID: id, Op: store.PeerDelegation, ProjectID: src.project.ID, Title: "Delegated task", Text: text,
		})
		if err != nil {
			t.Fatal(err)
		}
		if hasThread {
			th := &store.Thread{ID: store.NewID("th_"), ProjectID: row.ProjectID, Title: row.Title}
			if err := src.st.CreatePeerThread(ctx, row, th); err != nil {
				t.Fatal(err)
			}
			row, err = src.st.GetPeerRecord(ctx, sourceDevice, id)
			if err != nil || row.ThreadID != th.ID {
				t.Fatalf("delegate not bound: %+v %v", row, err)
			}
		}
		return row
	}
	addDraft := func(threadID, text string) store.PeerDraft {
		t.Helper()
		row, err := src.st.PutPeerDraft(ctx, store.PeerDraft{
			ThreadID: threadID, DeviceID: "verified-target", DeviceName: "Work desktop", Title: "Local draft", Text: text,
		})
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	keep := &store.Thread{ProjectID: src.project.ID, Title: "Kept in project"}
	if err := src.st.CreateThread(keep); err != nil {
		t.Fatal(err)
	}
	keptDraft := addDraft(keep.ID, "kept-peer-draft-text-92ab")
	omittedDraft := addDraft(src.thread.ID, "omitted-peer-draft-private-text-508c")
	keptMessage := addMessage(keep.ID, "message-kept", "kept-peer-message-text-2a5a")
	omittedMessage := addMessage(src.thread.ID, "message-omitted", "omitted-peer-message-private-text-204f")
	unrelatedMessage := addMessage(src.standalone.ID, "message-unrelated", "unrelated-peer-message-private-text-335e")
	omittedDelegation := addDelegation("delegate-omitted", "omitted-delegate-private-text-7ec9", true)
	moved := addDelegation("delegate-moved", "moved-delegate-private-text-9c94", true)
	pending := addDelegation("delegate-pending", "pending-delegate-project-text-040e", false)
	deleted := addDelegation("delegate-deleted", "deleted-delegate-private-text-952c", true)
	if err := src.st.DeleteThread(deleted.ThreadID); err != nil {
		t.Fatal(err)
	}
	if err := src.st.SetThreadProject(moved.ThreadID, src.other.ID); err != nil {
		t.Fatal(err)
	}
	movedDraft := addDraft(moved.ThreadID, "moved-draft-private-text-3bbc")

	db, err := src.st.DB().DB()
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []Kind{KindFull, KindProject} {
		t.Run(string(kind), func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "peers.zwai-backup")
			opt := Options{
				DataDir: src.dir, DB: db, Kind: kind, Output: out,
				OmitThreads: []OmittedThread{{ID: src.thread.ID, Reason: ReasonRunning}, {ID: omittedDelegation.ThreadID, Reason: ReasonRunning}},
			}
			if kind == KindProject {
				opt.ProjectID = src.project.ID
			}
			if _, err := Create(t.Context(), opt); err != nil {
				t.Fatal(err)
			}
			target := t.TempDir()
			if _, err := Restore(t.Context(), RestoreOptions{DataDir: target, Path: out, Confirm: true, Replace: kind == KindFull}); err != nil {
				t.Fatal(err)
			}
			restored, err := store.Open(filepath.Join(target, filepath.Base(src.cfg.DBPath())))
			if err != nil {
				t.Fatal(err)
			}
			defer restored.Close()
			for _, entry := range []struct {
				rec  store.PeerRecord
				want bool
			}{
				{keptMessage, true}, {pending, true}, {unrelatedMessage, kind == KindFull},
				{moved, kind == KindFull}, {omittedDelegation, false}, {omittedMessage, false},
			} {
				row, err := restored.GetPeerRecord(t.Context(), sourceDevice, entry.rec.ID)
				if entry.want {
					if err != nil || row.Text != entry.rec.Text || row.ThreadID != entry.rec.ThreadID || row.TargetThreadID != entry.rec.TargetThreadID {
						t.Errorf("%s: restored receipt does not preserve its content and binding: %+v %v", entry.rec.ID, row, err)
					}
				} else if !errors.Is(err, store.ErrNotFound) {
					t.Errorf("%s: unexpected out-of-scope receipt: %+v %v", entry.rec.ID, row, err)
				}
				if found := archiveHas(t, out, entry.rec.Text); found != entry.want {
					t.Errorf("%s: receipt payload in raw archive=%t, want %t", entry.rec.ID, found, entry.want)
				}
			}
			for _, entry := range []struct {
				draft store.PeerDraft
				want  bool
			}{
				{keptDraft, true}, {omittedDraft, false}, {movedDraft, kind == KindFull},
			} {
				row, err := restored.GetPeerDraft(t.Context(), entry.draft.ThreadID, entry.draft.ID)
				if entry.want {
					if err != nil || row.Text != entry.draft.Text || row.DeviceID != entry.draft.DeviceID {
						t.Errorf("restored draft doesn't match: %+v %v", row, err)
					}
				} else if !errors.Is(err, store.ErrNotFound) {
					t.Errorf("unexpected out-of-scope draft: %+v %v", row, err)
				}
				if found := archiveHas(t, out, entry.draft.Text); found != entry.want {
					t.Errorf("%s: draft payload in raw archive=%t, want %t", entry.draft.ID, found, entry.want)
				}
			}

			if found := archiveHas(t, out, deleted.Text); found {
				t.Error("deleted delegation text survived in raw archive")
			}
			if kind == KindFull {
				retry := deleted
				retry.ThreadID = ""
				if _, err := restored.SavePeerRecord(t.Context(), retry); !errors.Is(err, store.ErrNotFound) {
					t.Errorf("full restore lost the deleted request's anti-replay marker: %v", err)
				}
			}

			// Replacing the original project must not destroy an already moved
			// receipt in the receiving database.
			if kind == KindProject {
				if _, err := Restore(t.Context(), RestoreOptions{
					DataDir: src.dir, DB: db, Path: out, Confirm: true, ReplaceProject: true,
				}); err != nil {
					t.Fatal(err)
				}
				row, err := src.st.GetPeerRecord(t.Context(), sourceDevice, moved.ID)
				if err != nil || row.ThreadID != moved.ThreadID || row.Text != moved.Text {
					t.Errorf("replacing the old project changed the moved receipt: %+v %v", row, err)
				}
			}
		})
	}
}

func TestProjectRestoreDoesNotOverwriteAnotherProjectsPeerReceipt(t *testing.T) {
	src, dst := seed(t), seed(t)
	ctx := t.Context()
	incoming := store.PeerRecord{
		SourceDevice: "another-desktop", ID: "same-source-operation", Op: store.PeerMessage,
		TargetThreadID: src.thread.ID, Text: "only in the incoming project",
	}
	existing := incoming
	existing.TargetThreadID, existing.Text = dst.thread.ID, "keep the original destination receipt"
	if _, err := src.st.SavePeerRecord(ctx, incoming); err != nil {
		t.Fatal(err)
	}
	if _, err := dst.st.SavePeerRecord(ctx, existing); err != nil {
		t.Fatal(err)
	}
	srcDB, err := src.st.DB().DB()
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "colliding.zwai-backup")
	if _, err := Create(ctx, Options{
		DataDir: src.dir, DB: srcDB, Kind: KindProject, ProjectID: src.project.ID, Output: out,
	}); err != nil {
		t.Fatal(err)
	}
	dstDB, err := dst.st.DB().DB()
	if err != nil {
		t.Fatal(err)
	}
	opt := RestoreOptions{DataDir: dst.dir, DB: dstDB, Path: out, Confirm: true}
	if _, err := Restore(ctx, opt); err == nil {
		t.Fatal("project restore replaced a receipt owned by another project")
	}
	if row, err := dst.st.GetPeerRecord(ctx, existing.SourceDevice, existing.ID); err != nil ||
		row.Text != existing.Text || row.TargetThreadID != existing.TargetThreadID {
		t.Fatalf("failed restore altered the existing receipt: %+v %v", row, err)
	}
	if _, err := dst.st.GetProject(src.project.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("a project row leaked past the failed restore transaction: %v", err)
	}
}
