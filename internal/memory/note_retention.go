package memory

import (
	"fmt"
	"path/filepath"
	"time"
)

// NoteArchiveDir contains private, recoverable backups of inactive generated
// notes. The prompt and the active catalog read only MEMORY.md.
const NoteArchiveDir = "notes-archive"

type archivedNote struct {
	History    *noteHistory `json:"history,omitempty"`
	ArchivedAt time.Time    `json:"archived_at"`
	Note       NoteRecord   `json:"note"`
}

// ArchiveStaleNotes moves low-use inactive generated notes out of the active
// store. Retention applies only to known generated content; manual and legacy
// notes are always retained. The newest of creation, edit and use starts the
// inactivity window. Each candidate's complete backup lands before Markdown
// is replaced, so a failure leaves all affected notes readable.
func (s *Store) ArchiveStaleNotes(now time.Time, staleDays int, maxUses int64) (int, error) {
	if staleDays <= 0 || maxUses < 0 {
		return 0, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.draft != nil {
		return 0, fmt.Errorf("memory: retention is unavailable in a notes draft")
	}
	current, err := s.read()
	if err != nil {
		return 0, err
	}
	if current.activityErr != nil {
		return 0, current.activityErr
	}
	remaining := make([]NoteRecord, 0, len(current.Records))
	var archived int
	for _, note := range current.Records {
		if !staleNote(note, now, staleDays, maxUses) {
			remaining = append(remaining, note)
			continue
		}
		// A failed Markdown publication can be retried against the same
		// note. Its backup is overwritten once, without duplicating it.
		path := filepath.Join(s.dir, NoteArchiveDir, noteFingerprint(note.ID)+".json")
		if err := writeNoteJSON(path, archivedNote{ArchivedAt: now.UTC(), Note: note, History: note.history}); err != nil {
			return 0, err
		}
		archived++
	}
	if archived == 0 {
		return 0, nil
	}
	// Removing entries reduces even a manually over-budget file. Existing
	// oversized notes should not prevent reclaiming other eligible entries.
	if _, err := s.persistNoteRecords(current, s.snapshotRecords(remaining)); err != nil {
		return 0, err
	}
	return archived, nil
}

func staleNote(note NoteRecord, now time.Time, staleDays int, maxUses int64) bool {
	if !note.Generated || note.CreatedAt.IsZero() || note.Activations > maxUses || note.Views > maxUses-note.Activations {
		return false
	}
	lastEdit := latestNoteTime(note.CreatedAt, note.UpdatedAt)
	lastUse := latestNoteTime(note.LastActivatedAt, note.LastViewedAt)
	// Sub saturates for very large durations, which conservatively retains
	// notes when configured for an exceptionally long inactivity window.
	return now.Sub(latestNoteTime(lastEdit, lastUse)).Hours()/24 >= float64(staleDays)
}
