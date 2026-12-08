package memory

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestRetentionArchivesOnlyDormantLowUseGeneratedNotes(t *testing.T) {
	s := New(t.TempDir(), 1000)
	if err := os.WriteFile(s.memoryPath(), []byte("legacy\n"), filePerm); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Overwrite("legacy\n\nmanual"); err != nil {
		t.Fatal(err)
	}
	for _, entry := range []string{"dormant", "updated recently", "viewed recently", "activated recently", "frequent views", "many uses", "newly created"} {
		addActivityNote(t, s, entry)
	}
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	cutoff := now.Add(-30 * 24 * time.Hour)
	current := readActivitySnapshot(t, s)
	for i := range current.Records {
		note := &current.Records[i]
		if note.Text != "legacy" {
			note.CreatedAt, note.UpdatedAt = cutoff.Add(-time.Hour), cutoff.Add(-time.Minute)
		}
		switch note.Text {
		case "dormant":
			note.Views, note.LastViewedAt = 1, cutoff
		case "updated recently":
			note.UpdatedAt = cutoff.Add(time.Second)
		case "viewed recently":
			note.Views, note.LastViewedAt = 1, cutoff.Add(time.Second)
		case "activated recently":
			note.Activations, note.LastActivatedAt = 1, cutoff.Add(time.Second)
		case "frequent views":
			note.Views, note.LastViewedAt = 2, cutoff
		case "many uses":
			note.Views, note.Activations = math.MaxInt64, math.MaxInt64
		case "newly created":
			note.CreatedAt, note.UpdatedAt = now, now
		}
	}
	if err := s.writeNoteLedger(noteLedger{Current: noteStateFor(current)}); err != nil {
		t.Fatal(err)
	}
	for _, policy := range []struct {
		days int
		uses int64
	}{{0, 1}, {30, -1}, {math.MaxInt, 1}} {
		if count, err := s.ArchiveStaleNotes(now, policy.days, policy.uses); count != 0 || err != nil {
			t.Fatalf("invalid or extremely long policy removed notes: count=%d err=%v", count, err)
		}
	}
	if count, err := s.ArchiveStaleNotes(now, 30, 1); count != 1 || err != nil {
		t.Fatalf("archive count=%d err=%v", count, err)
	}
	archived := current.Records[2]
	if saved := readArchivedNote(t, s, archived.ID); saved.Note != archived || saved.ArchivedAt != now {
		t.Fatalf("archive lost the complete note: %+v", saved)
	}
	s = New(s.Dir(), s.Limit())
	remaining := readActivitySnapshot(t, s)
	if strings.Contains(remaining.Text, archived.Text) || len(remaining.Records) != len(current.Records)-1 || remaining.Records[0].Text != "legacy" || remaining.Records[1].Text != "manual" {
		t.Fatalf("unexpected active notes: %+v", remaining)
	}
	if count, err := s.ArchiveStaleNotes(now, 30, 1); count != 0 || err != nil {
		t.Fatalf("rerun repeated an archived note: count=%d err=%v", count, err)
	}
}

func TestRetentionKeepsActiveNotesUntilTheirBackupAndMarkdownAreWritten(t *testing.T) {
	s := New(t.TempDir(), 1000)
	note := addActivityNote(t, s, "keep this complete text")
	now := note.CreatedAt.AddDate(0, 0, 60)
	invalidReceiptTime := time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)
	if n, err := s.ArchiveStaleNotes(invalidReceiptTime, 30, 0); n != 0 || err == nil || readActivitySnapshot(t, s).Text != note.Text {
		t.Fatalf("unencodable backup changed active notes: count=%d err=%v", n, err)
	}
	archive := filepath.Join(s.Dir(), NoteArchiveDir)
	if err := os.WriteFile(archive, []byte("archive unavailable"), filePerm); err != nil {
		t.Fatal(err)
	}
	if n, err := s.ArchiveStaleNotes(now, 30, 0); n != 0 || err == nil || readActivitySnapshot(t, s).Text != note.Text {
		t.Fatalf("failed backup changed active notes: count=%d err=%v", n, err)
	}
	if err := os.Remove(archive); err != nil {
		t.Fatal(err)
	}
	trap := s.memoryPath() + ".tmp"
	if err := os.Mkdir(trap, dirPerm); err != nil {
		t.Fatal(err)
	}
	if n, err := s.ArchiveStaleNotes(now, 30, 0); n != 0 || err == nil {
		t.Fatalf("failed activity publication committed archive count=%d err=%v", n, err)
	}
	if readActivitySnapshot(t, s).Text != note.Text || readArchivedNote(t, s, note.ID).Note != note {
		t.Fatal("backup and source did not both survive interrupted archive")
	}
	if err := os.Remove(trap); err != nil {
		t.Fatal(err)
	}
	if n, err := s.ArchiveStaleNotes(now, 30, 0); n != 1 || err != nil {
		t.Fatalf("retry count=%d err=%v", n, err)
	}
	files, err := os.ReadDir(archive)
	if err != nil || len(files) != 1 || readActivitySnapshot(t, s).Text != "" {
		t.Fatalf("retry duplicated the backup or kept stale notes active: %v %v", files, err)
	}
}

func TestRetentionCanShrinkAnExistingOverBudgetFile(t *testing.T) {
	s := New(t.TempDir(), 1000)
	if _, err := s.Overwrite("long manual content above a reduced budget"); err != nil {
		t.Fatal(err)
	}
	old := addActivityNote(t, s, "inactive short note")
	s = New(s.Dir(), 12)
	if n, err := s.ArchiveStaleNotes(old.CreatedAt.AddDate(0, 0, 60), 30, 0); n != 1 || err != nil {
		t.Fatalf("retention could not reduce a large file: count=%d err=%v", n, err)
	}
	if got := readActivitySnapshot(t, s); got.Text != "long manual content above a reduced budget" || got.Chars <= got.Limit {
		t.Fatalf("existing manual content was put at risk: %+v", got)
	}
}

func readArchivedNote(t *testing.T, s *Store, id string) archivedNote {
	t.Helper()
	path := filepath.Join(s.Dir(), NoteArchiveDir, noteFingerprint(id)+".json")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != filePerm {
		t.Fatalf("archive is not private: %v", info.Mode())
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var archived archivedNote
	if err := json.Unmarshal(raw, &archived); err != nil {
		t.Fatal(err)
	}
	return archived
}
