package memory

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestNoteActivitySurvivesReopenAndKeepsTheMarkdownRevision(t *testing.T) {
	s := New(t.TempDir(), 1000)
	if err := os.WriteFile(s.memoryPath(), []byte("legacy wording\n"), filePerm); err != nil {
		t.Fatal(err)
	}
	before := readActivitySnapshot(t, s)
	legacy := before.Records[0]
	if legacy.Generated || !legacy.CreatedAt.IsZero() || !legacy.UpdatedAt.IsZero() {
		t.Fatalf("legacy dates were invented: %+v", legacy)
	}
	viewed, err := s.ReadNote(legacy.ID)
	if err != nil || viewed.Views != 1 || viewed.LastViewedAt.IsZero() || !viewed.CreatedAt.IsZero() {
		t.Fatalf("legacy explicit read: %+v %v", viewed, err)
	}
	generated := addActivityNote(t, s, "generated wording")
	if !generated.Generated || generated.CreatedAt.IsZero() || !generated.UpdatedAt.Equal(generated.CreatedAt) {
		t.Fatalf("generated creation: %+v", generated)
	}
	initial := readActivitySnapshot(t, s)
	if err := s.ActivateNotes([]NoteRecord{generated, generated}); err != nil {
		t.Fatal(err)
	}
	viewed, err = s.ReadNote(generated.ID)
	if err != nil || viewed.Views != 1 || viewed.Activations != 1 || viewed.LastActivatedAt.IsZero() {
		t.Fatalf("independent usage: %+v %v", viewed, err)
	}
	s = New(s.Dir(), s.Limit())
	loaded := readActivitySnapshot(t, s)
	if loaded.Rev != initial.Rev || loaded.Text != initial.Text || loaded.Records[0].Views != 1 || loaded.Records[1] != viewed {
		t.Fatalf("listing or activity edited the notes or lost activity: %+v", loaded)
	}
	raw, err := os.ReadFile(s.memoryPath())
	if err != nil || string(raw) != initial.Text+"\n" {
		t.Fatalf("usage changed readable Markdown: %q, %v", raw, err)
	}
	content, err := json.Marshal(legacy)
	if err != nil || strings.Contains(string(content), "created_at") || strings.Contains(string(content), "updated_at") {
		t.Fatalf("legacy dates must be absent from the API: %s %v", content, err)
	}
	updated, err := s.Replace("generated wording", "revised wording")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ActivateNotes(initial.Records[1:]); err != nil {
		t.Fatal(err)
	}
	current := readActivitySnapshot(t, s).Records[1]
	if current.ID != generated.ID || !current.CreatedAt.Equal(generated.CreatedAt) || current.UpdatedAt.Before(viewed.UpdatedAt) || current.Activations != 1 || current.Views != 1 {
		t.Fatalf("replacement lost lineage or counted an obsolete prompt: %+v", current)
	}
	saved, err := s.OverwriteIf(updated.Rev, "legacy wording\n\nhuman correction")
	if err != nil || saved.Records[1].Generated || saved.Records[1].ID != generated.ID || saved.Records[1].Views != 1 {
		t.Fatalf("human correction lost lineage or retained generated provenance: %+v %v", saved, err)
	}
}

func TestDraftCommitsDoNotLoseConcurrentActivityOrDateUnpublishedNotes(t *testing.T) {
	s := New(t.TempDir(), 1000)
	original := addActivityNote(t, s, "version one")
	draft, err := s.BeginNotesDraft()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := draft.Store.Replace("version one", "version two"); err != nil {
		t.Fatal(err)
	}
	proposal := addActivityNote(t, draft.Store, "new proposal")
	if !proposal.CreatedAt.IsZero() {
		t.Fatalf("unpublished note has a creation time: %+v", proposal)
	}
	if err := s.ActivateNotes([]NoteRecord{original}); err != nil {
		t.Fatal(err)
	}
	viewed, err := s.ReadNote(original.ID)
	if err != nil {
		t.Fatal(err)
	}
	snap, changed, err := draft.Commit()
	if err != nil || !changed {
		t.Fatalf("commit changed=%v err=%v", changed, err)
	}
	revised, added := snap.Records[0], snap.Records[1]
	if revised.ID != viewed.ID || revised.Views != 1 || revised.Activations != 1 || revised.Text != "version two" || revised.CreatedAt != original.CreatedAt || revised.UpdatedAt.Before(revised.LastViewedAt) {
		t.Fatalf("commit lost a real use: %+v", revised)
	}
	if added.ID != proposal.ID || added.CreatedAt.IsZero() || !added.CreatedAt.Equal(added.UpdatedAt) {
		t.Fatalf("committed proposal is missing creation metadata: %+v", added)
	}
	if _, err := draft.Store.ReadNote(original.ID); err == nil {
		t.Fatal("a draft counted a view")
	}
	if err := draft.Store.ActivateNotes([]NoteRecord{original}); err == nil {
		t.Fatal("a draft counted activation")
	}
	if _, err := draft.Store.ArchiveStaleNotes(time.Now().AddDate(0, 0, 30), 10, 10); err == nil {
		t.Fatal("a draft may not archive active notes")
	}
}

func TestOutsideMarkdownEditsPreserveUnchangedNotesAndProtectAmbiguousCopies(t *testing.T) {
	s := New(t.TempDir(), 1000)
	first := addActivityNote(t, s, "earlier generated note")
	second := addActivityNote(t, s, "later generated note")
	if err := os.WriteFile(s.memoryPath(), []byte("new manual edit\n\n"+second.Text+"\n"), filePerm); err != nil {
		t.Fatal(err)
	}
	modified := readActivitySnapshot(t, s)
	if modified.Records[0].ID == first.ID || modified.Records[0].Generated || modified.Records[1] != second {
		t.Fatalf("outside edit reassigned unrelated metadata: %+v", modified.Records)
	}
	if err := os.WriteFile(s.memoryPath(), []byte(second.Text+"\n\n"+second.Text+"\n"), filePerm); err != nil {
		t.Fatal(err)
	}
	duplicates := readActivitySnapshot(t, s).Records
	if len(duplicates) != 2 || duplicates[0].ID == duplicates[1].ID || duplicates[0].Generated || duplicates[1].Generated {
		t.Fatalf("ambiguous copy inherits generated retention: %+v", duplicates)
	}
	if _, err := s.ReadNote(first.ID); !errors.Is(err, ErrNoMatch) {
		t.Fatalf("removed note can still be opened: %v", err)
	}
}

func TestEditorKeepsProtectedHistoryWhenItRemovesAnIdenticalCopy(t *testing.T) {
	s := New(t.TempDir(), 1000)
	generated := addActivityNote(t, s, "same wording")
	initial, err := s.Overwrite("same wording\n\nmanual entry")
	if err != nil {
		t.Fatal(err)
	}
	manual := initial.Records[1]
	updated, err := s.Replace("manual entry", "same wording")
	if err != nil || len(updated.Records) != 2 || updated.Records[0].ID != generated.ID || updated.Records[1].ID != manual.ID || updated.Records[1].Generated {
		t.Fatalf("fixture is missing protected and generated copies: %+v %v", updated, err)
	}
	out, err := s.OverwriteIf(updated.Rev, "same wording")
	if err != nil || len(out.Records) != 1 || out.Records[0].ID != manual.ID || out.Records[0].Generated {
		t.Fatalf("deleting an identical copy dropped human protection: %+v %v", out, err)
	}
}

func TestConcurrentViewsAndActivationsAreAccurateAndSaturate(t *testing.T) {
	s := New(t.TempDir(), 1000)
	note := addActivityNote(t, s, "one entry")
	const accesses = 8
	var wg sync.WaitGroup
	for range accesses {
		wg.Go(func() {
			if _, err := s.ReadNote(note.ID); err != nil {
				t.Error(err)
			}
			if err := s.ActivateNotes([]NoteRecord{note}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	current := readActivitySnapshot(t, s)
	if current.Records[0].Views != accesses || current.Records[0].Activations != accesses {
		t.Fatalf("concurrent activity lost: %+v", current.Records[0])
	}
	current.Records[0].Views, current.Records[0].Activations = math.MaxInt64, math.MaxInt64
	if err := s.writeNoteLedger(noteLedger{Current: noteStateFor(current)}); err != nil {
		t.Fatal(err)
	}
	if err := s.ActivateNotes([]NoteRecord{note}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.ReadNote(note.ID); err != nil || got.Activations != math.MaxInt64 || got.Views != math.MaxInt64 {
		t.Fatalf("counter overflow: %+v %v", got, err)
	}
}

func TestFailedNotePublicationKeepsTheLastCommittedActivity(t *testing.T) {
	s := New(t.TempDir(), 1000)
	note := addActivityNote(t, s, "old content")
	viewed, err := s.ReadNote(note.ID)
	if err != nil {
		t.Fatal(err)
	}
	trap := s.memoryPath() + ".tmp"
	if err := os.Mkdir(trap, dirPerm); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Replace("old content", "proposed replacement"); err == nil {
		t.Fatal("injected Markdown write failure was accepted")
	}
	ledger, err := s.readNoteLedger()
	if err != nil || ledger.Pending.Digest != noteFingerprint("proposed replacement") {
		t.Fatalf("test missed the prepared revision: %+v %v", ledger, err)
	}
	reopened := New(s.Dir(), s.Limit())
	if got := readActivitySnapshot(t, reopened).Records[0]; got != viewed {
		t.Fatalf("prepared activity replaced committed activity: %+v", got)
	}
	if err := os.Remove(trap); err != nil {
		t.Fatal(err)
	}
	// Simulate a process exit after the Markdown rename and before ledger
	// compaction. The new revision must select the prepared lineage on reopen.
	if err := writeAtomic(s.memoryPath(), "proposed replacement\n"); err != nil {
		t.Fatal(err)
	}
	snap := readActivitySnapshot(t, reopened)
	if snap.Text != "proposed replacement" || snap.Records[0].ID != note.ID || snap.Records[0].Views != 1 {
		t.Fatalf("interrupted compaction replaced lineage: %+v", snap)
	}
	if err := os.Mkdir(filepath.Join(s.Dir(), noteActivityFile)+".tmp", dirPerm); err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.ReadNote(note.ID); err == nil {
		t.Fatal("explicit view reported an increment that was not saved")
	}
	if err := reopened.ActivateNotes(readActivitySnapshot(t, reopened).Records); err == nil {
		t.Fatal("activation reported success despite the tracking write failure")
	}
	if _, _, err := reopened.Add("another entry"); err == nil || readActivitySnapshot(t, reopened).Text != "proposed replacement" {
		t.Fatalf("notes changed without a committed activity revision: %v", err)
	}
}

func TestUnreadableNotesCannotBeCountedOrArchived(t *testing.T) {
	s := New(t.TempDir(), 1000)
	note := addActivityNote(t, s, "readable content")
	if err := os.Remove(s.memoryPath()); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(s.memoryPath(), dirPerm); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReadNote(note.ID); err == nil {
		t.Fatal("counted a view without reading the file")
	}
	if err := s.ActivateNotes([]NoteRecord{note}); err == nil {
		t.Fatal("counted an activation without reading the file")
	}
	if err := s.ActivateNotes(nil); err != nil {
		t.Fatalf("an empty prompt should do no I/O: %v", err)
	}
	if n, err := s.ArchiveStaleNotes(time.Now().AddDate(0, 0, 30), 1, 0); n != 0 || err == nil {
		t.Fatalf("archive proceeded without reading the file: count=%d err=%v", n, err)
	}
}

func TestDamagedNoteActivityKeepsMemoryReadableAndFailsClosed(t *testing.T) {
	for _, damage := range []string{"invalid JSON", `{"version":1,"current":{"digest":"invalid"}}`, "directory", "invalid ID"} {
		t.Run(damage, func(t *testing.T) {
			s := New(t.TempDir(), 1000)
			addActivityNote(t, s, "keep the original")
			path := filepath.Join(s.Dir(), noteActivityFile)
			switch damage {
			case "directory":
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(path, dirPerm); err != nil {
					t.Fatal(err)
				}
			case "invalid ID":
				state := noteStateFor(readActivitySnapshot(t, s))
				state.Records[0].ID = "../outside"
				if err := s.writeNoteLedger(noteLedger{Current: state}); err != nil {
					t.Fatal(err)
				}
			default:
				if err := os.WriteFile(path, []byte(damage), filePerm); err != nil {
					t.Fatal(err)
				}
			}
			snap := readActivitySnapshot(t, s)
			if snap.Text != "keep the original" || snap.Records[0].Generated || snap.activityErr == nil {
				t.Fatalf("missing safe fallback: %+v", snap)
			}
			if _, err := s.ReadNote(snap.Records[0].ID); err == nil {
				t.Fatal("explicit use overwrote damaged activity")
			}
			if err := s.ActivateNotes(snap.Records); err == nil {
				t.Fatal("activation overwrote damaged activity")
			}
			if count, err := s.ArchiveStaleNotes(time.Now().AddDate(0, 0, 30), 1, 0); err == nil || count != 0 {
				t.Fatalf("retention proceeded without activity: count=%d err=%v", count, err)
			}
		})
	}
}

func readActivitySnapshot(t *testing.T, s *Store) Snapshot {
	t.Helper()
	snap, err := s.Read()
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

func addActivityNote(t *testing.T, s *Store, text string) NoteRecord {
	t.Helper()
	snap, changed, err := s.Add(text)
	if err != nil || !changed {
		t.Fatalf("add %q changed=%v err=%v", text, changed, err)
	}
	return snap.Records[len(snap.Records)-1]
}
