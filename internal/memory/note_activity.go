package memory

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"time"
)

const noteActivityFile = "notes-activity.json"

var noteIDPattern = regexp.MustCompile(`^(note-[A-Z2-7]{26,}|legacy-[0-9a-f]{64}-(0|[1-9][0-9]*))$`)

// NoteRecord describes one entry without putting usage metadata in Markdown,
// the model prompt, or the note editor's content revision.
type NoteRecord struct {
	history         *noteHistory
	pending         *NoteVersion
	ID              string    `json:"id"`
	Text            string    `json:"text,omitempty"`
	CreatedAt       time.Time `json:"created_at,omitzero"`
	UpdatedAt       time.Time `json:"updated_at,omitzero"`
	Activations     int64     `json:"activations"`
	LastActivatedAt time.Time `json:"last_activated_at,omitzero"`
	Views           int64     `json:"views"`
	LastViewedAt    time.Time `json:"last_viewed_at,omitzero"`
	Generated       bool      `json:"generated"`
}

type storedNote struct {
	History     *noteHistory `json:"history,omitempty"`
	Fingerprint string       `json:"fingerprint"`
	NoteRecord
}

type noteState struct {
	Digest  string       `json:"digest"`
	Records []storedNote `json:"records"`
}

// The ledger can describe both sides of one atomic Markdown replacement. An
// interrupted publication cannot assign the new metadata to old note content.
type noteLedger struct {
	Version int       `json:"version"`
	Current noteState `json:"current"`
	Pending noteState `json:"pending,omitzero"`
}

func noteFingerprint(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func newNoteRecord(text string, generated bool) NoteRecord {
	return NoteRecord{ID: "note-" + rand.Text(), Text: text, Generated: generated}
}

func (s *Store) snapshotRecords(records []NoteRecord) Snapshot {
	var entries []string
	if len(records) != 0 {
		entries = make([]string, len(records))
		for i, record := range records {
			entries[i] = record.Text
		}
	}
	snap := s.snapshot(entries)
	snap.Records = append(make([]NoteRecord, 0, len(records)), records...)
	return snap
}

func removeNoteRecord(records []NoteRecord, index int) []NoteRecord {
	next := append([]NoteRecord(nil), records[:index]...)
	return append(next, records[index+1:]...)
}

func editorNoteRecords(current []NoteRecord, entries []string) []NoteRecord {
	// The whole-file editor can identify one replacement at its original
	// position when every other entry is unchanged. Retain its history and
	// protect the human correction from automatic archive.
	if len(current) == len(entries) {
		changed := -1
		for i, record := range current {
			if record.Text == entries[i] {
				continue
			}
			if changed >= 0 {
				changed = -1
				break
			}
			changed = i
		}
		if changed >= 0 {
			next := append([]NoteRecord(nil), current...)
			next[changed].Text = entries[changed]
			next[changed].Generated = false
			return next
		}
	}
	byText := make(map[string][]NoteRecord, len(current))
	for _, record := range current {
		byText[record.Text] = append(byText[record.Text], record)
	}
	counts := make(map[string]int, len(entries))
	for _, text := range entries {
		counts[text]++
	}
	for text, matches := range byText {
		if counts[text] < len(matches) && len(matches) > 1 {
			// Identical copies cannot establish which occurrence the editor
			// removed. Preserve a protected copy before a generated one.
			sort.SliceStable(matches, func(i, j int) bool {
				return !matches[i].Generated && matches[j].Generated
			})
		}
	}
	next := make([]NoteRecord, len(entries))
	for i, text := range entries {
		matches := byText[text]
		if len(matches) == 0 {
			next[i] = newNoteRecord(text, false)
			continue
		}
		next[i] = matches[0]
		byText[text] = matches[1:]
	}
	return next
}

func commitNoteRecords(next *Snapshot, current Snapshot, now time.Time) {
	byID := make(map[string]NoteRecord, len(current.Records))
	for _, record := range current.Records {
		byID[record.ID] = record
	}
	for i, proposed := range next.Records {
		if existing, ok := byID[proposed.ID]; ok {
			// A draft can outlive a real read. Use the current counters and
			// dates from disk while committing its content and protection.
			existing.Generated = existing.Generated && proposed.Generated
			if existing.Text != proposed.Text {
				existing.history = publishedHistory(existing, proposed)
				existing.Text = proposed.Text
				existing.UpdatedAt = latestNoteTime(now, existing.UpdatedAt)
			}
			next.Records[i] = existing
		} else {
			next.Records[i].history = publishedHistory(NoteRecord{}, proposed)
			next.Records[i].pending = nil
			next.Records[i].CreatedAt = now
			next.Records[i].UpdatedAt = now
		}
	}
}

func latestNoteTime(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

func noteStateFor(snap Snapshot) noteState {
	state := noteState{Digest: noteFingerprint(snap.Text), Records: make([]storedNote, len(snap.Records))}
	for i, record := range snap.Records {
		fingerprint := noteFingerprint(record.Text)
		record.Text = ""
		state.Records[i] = storedNote{Fingerprint: fingerprint, NoteRecord: record, History: record.history}
	}
	return state
}

func (s *Store) readNoteRecords(snap Snapshot) ([]NoteRecord, error) {
	ledger, err := s.readNoteLedger()
	digest := noteFingerprint(snap.Text)
	state := ledger.Current
	if ledger.Pending.Digest == digest {
		state = ledger.Pending
	}
	return matchNoteState(snap.Entries, state, digest), err
}

func matchNoteState(entries []string, state noteState, digest string) []NoteRecord {
	byText := make(map[string][]NoteRecord, len(state.Records))
	for _, stored := range state.Records {
		stored.history = stored.History
		byText[stored.Fingerprint] = append(byText[stored.Fingerprint], stored.NoteRecord)
	}
	seen := make(map[string]int, len(entries))
	for _, entry := range entries {
		seen[noteFingerprint(entry)]++
	}
	for fingerprint, records := range byText {
		// Outside edits cannot establish which duplicate survived a change
		// in multiplicity. Protect those notes as untracked until edited here.
		if state.Digest != digest && seen[fingerprint] != len(records) {
			delete(byText, fingerprint)
		}
	}
	clear(seen)
	live := make([]NoteRecord, len(entries))
	for i, entry := range entries {
		fingerprint := noteFingerprint(entry)
		matches := byText[fingerprint]
		if len(matches) != 0 {
			live[i] = matches[0]
			byText[fingerprint] = matches[1:]
		} else {
			live[i].ID = fmt.Sprintf("legacy-%s-%d", fingerprint, seen[fingerprint])
		}
		live[i].Text = entry
		seen[fingerprint]++
	}
	return live
}

func (s *Store) readNoteLedger() (noteLedger, error) {
	raw, err := os.ReadFile(filepath.Join(s.dir, noteActivityFile))
	if os.IsNotExist(err) {
		return noteLedger{}, nil
	}
	if err != nil {
		return noteLedger{}, fmt.Errorf("memory: read note activity: %w", err)
	}
	var ledger noteLedger
	if err := json.Unmarshal(raw, &ledger); err != nil {
		return noteLedger{}, fmt.Errorf("memory: decode note activity: %w", err)
	}
	if ledger.Version != 1 || ledger.Current.Digest == "" || !validNoteState(ledger.Current) || !validNoteState(ledger.Pending) {
		return noteLedger{}, fmt.Errorf("memory: invalid note activity")
	}
	return ledger, nil
}

func validNoteState(state noteState) bool {
	if state.Digest == "" {
		return len(state.Records) == 0
	}
	if !validNoteFingerprint(state.Digest) {
		return false
	}
	seen := make(map[string]struct{}, len(state.Records))
	for _, note := range state.Records {
		if _, duplicate := seen[note.ID]; duplicate || !noteIDPattern.MatchString(note.ID) || !validNoteFingerprint(note.Fingerprint) || !note.History.valid(note.Fingerprint) || note.Activations < 0 || note.Views < 0 {
			return false
		}
		seen[note.ID] = struct{}{}
	}
	return true
}

func validNoteFingerprint(fingerprint string) bool {
	if len(fingerprint) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(fingerprint)
	return err == nil
}

func (s *Store) writeNoteLedger(ledger noteLedger) error {
	ledger.Version = 1
	return writeNoteJSON(filepath.Join(s.dir, noteActivityFile), ledger)
}

func writeNoteJSON(path string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("memory: encode %s: %w", filepath.Base(path), err)
	}
	return writeAtomic(path, string(raw)+"\n")
}

// ReadNote opens an individual note for a person and records that view. A
// catalog load, text edit and approval preview can all use Read instead.
func (s *Store) ReadNote(id string) (NoteRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.draft != nil {
		return NoteRecord{}, fmt.Errorf("memory: note activity is unavailable in a notes draft")
	}
	snap, err := s.read()
	if err != nil {
		return NoteRecord{}, err
	}
	if snap.activityErr != nil {
		return NoteRecord{}, snap.activityErr
	}
	for i, record := range snap.Records {
		if record.ID != id {
			continue
		}
		if record.Views < math.MaxInt64 {
			record.Views++
		}
		record.LastViewedAt = latestNoteTime(time.Now().UTC(), record.LastViewedAt)
		snap.Records[i] = record
		if err := s.writeNoteLedger(noteLedger{Current: noteStateFor(snap)}); err != nil {
			return NoteRecord{}, err
		}
		return record, nil
	}
	return NoteRecord{}, ErrNoMatch
}

// ActivateNotes records one actual prompt inclusion for each still-current
// note from the supplied snapshot. A list or background inspection does not
// call this method. Removed and replaced content receives no late activity.
func (s *Store) ActivateNotes(notes []NoteRecord) error {
	if len(notes) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.draft != nil {
		return fmt.Errorf("memory: note activity is unavailable in a notes draft")
	}
	snap, err := s.read()
	if err != nil {
		return err
	}
	if snap.activityErr != nil {
		return snap.activityErr
	}
	served := make(map[string]string, len(notes))
	for _, note := range notes {
		served[note.ID] = note.Text
	}
	changed := false
	now := time.Now().UTC()
	for i, record := range snap.Records {
		if served[record.ID] != record.Text {
			continue
		}
		if record.Activations < math.MaxInt64 {
			record.Activations++
		}
		record.LastActivatedAt = latestNoteTime(now, record.LastActivatedAt)
		snap.Records[i] = record
		changed = true
	}
	if !changed {
		return nil
	}
	return s.writeNoteLedger(noteLedger{Current: noteStateFor(snap)})
}
