// Package memory is a project's long-term memory: the short notes carried into
// every turn and the skill documents the agents write for themselves.
//
// # Why it is files and not rows
//
// Both stores are plain Markdown under the data directory. A user has to be
// able to read what the agent decided to remember, correct it, and delete it,
// without a database client — memory that cannot be audited is memory nobody
// trusts. The skills layout follows agentskills.io (a directory per skill with
// a SKILL.md carrying name and description in front matter), so a skill written
// here can be read by other tools.
//
// # Why there is a limit
//
// MEMORY.md is injected into the system prompt of every turn. Without a budget
// it would grow forever and every future turn would pay for it, so a write that
// would exceed the limit fails and reports what is already stored: the agent
// consolidates instead of accumulating. Skills are not injected — only their
// names and one-line summaries are — so they are not bounded the same way.
// They are quality-bounded instead: a create that restates a recorded subject
// is refused, and leftover families are folded into one skill after a turn.
package memory

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// File and directory names of the store.
const (
	// MemoryFile holds the notes injected into the prompt.
	MemoryFile = "MEMORY.md"
	// SkillsDir holds one directory per skill.
	SkillsDir = "skills"
	// SkillFile is the document inside a skill's directory.
	SkillFile = "SKILL.md"

	dirPerm  = 0o700
	filePerm = 0o600
)

// Errors callers are expected to distinguish. The tools turn them into
// messages the model can act on, which is the whole point of separating them:
// "no entry matches that text" is something the agent can retry, and a
// filesystem failure is not.
var (
	// ErrNoMatch means no entry or skill contained the given text.
	ErrNoMatch = errors.New("memory: nothing matches that text")
	// ErrAmbiguous means the given text matched more than one entry, so
	// applying it would edit something the caller did not name.
	ErrAmbiguous = errors.New("memory: that text matches more than one entry")
	// ErrBadName means a skill name is not usable as a directory name.
	ErrBadName = errors.New("memory: a skill name may only use lower-case letters, digits and hyphens")
	// ErrConflict means the notes changed after the caller read them, so
	// saving would erase whatever landed in between.
	ErrConflict = errors.New("memory: these notes were changed after you loaded them")
	// ErrNoteContent means a new note contains no letters or numbers.
	ErrNoteContent = errors.New("memory: each new note must contain a letter or number")
	// ErrNoteRewrite means a wording-only save did not bind the original list.
	ErrNoteRewrite = errors.New("memory: a wording rewrite needs the original revision and the same number of notes")
)

// ConflictError reports an edit written against a revision that is no longer
// current, and carries what is stored now.
//
// An agent writes to the same file the Memory panel edits, and a review can
// land while an edit is open. Without this the last writer wins silently,
// which is the one outcome nobody can recover from: the lost note is not in
// any transcript.
type ConflictError struct {
	Current Snapshot
}

func (e *ConflictError) Error() string { return ErrConflict.Error() }

func (e *ConflictError) Unwrap() error { return ErrConflict }

// OverflowError says a write would push MEMORY.md past its limit. It carries
// what is stored now, because the agent's next move is to consolidate and it
// cannot do that without seeing the entries.
type OverflowError struct {
	Usage int
	Limit int
	// Adding is how many characters this write introduced (the new note
	// for add, the growth for replace). Kept so a caller can see the size
	// of the attempted change, not only how far over the limit it landed.
	Adding int
	// WouldBe is the character count the refused write would have produced.
	WouldBe int
	// Matched is the existing note a refused replace found. Empty for add
	// and overwrite: those never selected an entry.
	Matched string
	Entries []string
}

func (e *OverflowError) Error() string {
	over := e.OverBy()
	msg := fmt.Sprintf("memory is at %d/%d characters; this write exceeds the limit by %d. Do not retry the same write.",
		e.Usage, e.Limit, over)
	repair := fmt.Sprintf(" Reduce the proposed notes by at least %d additional characters before retrying. Shorten the new content or first shorten related existing notes; preserve unrelated notes.", over)
	if e.Matched != "" {
		return msg + " The matched note was not changed." + repair
	}
	return msg + repair
}

// OverBy is how many characters the refused write ran past the limit.
// That number is what the agent has to free before anything new will land.
func (e *OverflowError) OverBy() int {
	if e.WouldBe <= e.Limit {
		return 0
	}
	return e.WouldBe - e.Limit
}

// MatchError is a replace/remove that did not name exactly one note. It
// carries what is stored (and, when several notes matched, which ones) so
// the agent can copy a unique substring instead of guessing again.
type MatchError struct {
	Err      error
	Text     string
	Entries  []string
	Matching []string
}

func (e *MatchError) Error() string {
	if errors.Is(e.Err, ErrAmbiguous) {
		return fmt.Sprintf("memory: %q matches %d notes; pass a longer unique substring from one of them",
			e.Text, len(e.Matching))
	}
	return fmt.Sprintf("memory: nothing matches %q. Copy a unique substring from current_entries", e.Text)
}

func (e *MatchError) Unwrap() error { return e.Err }

// Store is one project's memory directory.
//
// The mutex matters: a turn's manager and the review that follows the previous
// turn can both be writing, and a read-modify-write on a shared file is how
// one of them loses an entry.
type Store struct {
	dir      string
	limit    int
	entryMax int
	mu       *sync.Mutex
	draft    *notesDraftState
}

// New returns the store rooted at dir, bounding MEMORY.md at limit characters.
// Agent writes have no per-note cap until NewLimited sets one; tests that only
// exercise the total budget keep calling this.
func New(dir string, limit int) *Store {
	return NewLimited(dir, limit, 0)
}

// NewLimited is New plus a per-note cap for Add/Replace. Zero entryMax means
// only the total budget applies. The Memory panel's Overwrite is not capped
// per entry: a person editing the file is spending the budget on purpose.
func NewLimited(dir string, limit, entryMax int) *Store {
	if limit <= 0 {
		limit = 1
	}
	if entryMax < 0 {
		entryMax = 0
	}
	if entryMax > limit {
		entryMax = limit
	}
	return &Store{dir: dir, limit: limit, entryMax: entryMax, mu: &sync.Mutex{}}
}

// Dir is the directory this store lives in, which the UI shows so a user can
// open the files themselves.
func (s *Store) Dir() string { return s.dir }

// Limit is the character budget for MEMORY.md.
func (s *Store) Limit() int { return s.limit }

// EntryMax is the per-note cap agent writes must fit. Zero means none.
func (s *Store) EntryMax() int { return s.entryMax }

// Snapshot is MEMORY.md as the prompt and the UI see it.
type Snapshot struct {
	Text    string       `json:"text"`
	Entries []string     `json:"entries"`
	Records []NoteRecord `json:"records"`
	Chars   int          `json:"chars"`
	Limit   int          `json:"limit"`
	// Rev identifies this exact content. An editor sends back the revision it
	// loaded, and a write against a stale one is refused rather than applied
	// over someone else's. It is the content's digest, not a counter, so two
	// stores that ended up with the same notes agree.
	Rev string `json:"rev"`

	// The notes remain readable if optional tracking cannot be loaded. A
	// mutation refuses that state so it cannot overwrite usage it never read.
	activityErr error
}

// Percent is how full the store is, for the header the prompt carries: an
// agent that cannot see it is at 95% has no reason to consolidate.
func (s Snapshot) Percent() int {
	if s.Limit <= 0 {
		return 0
	}
	return s.Chars * 100 / s.Limit
}

// Read returns the current notes. A store that has never been written is not
// an error: a new project simply has nothing to remember yet.
func (s *Store) Read() (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.read()
}

func (s *Store) read() (Snapshot, error) {
	if s.draft != nil {
		return s.snapshotRecords(s.draft.records), nil
	}
	raw, err := os.ReadFile(s.memoryPath())
	if err != nil && !os.IsNotExist(err) {
		return Snapshot{Limit: s.limit}, fmt.Errorf("memory: read %s: %w", MemoryFile, err)
	}
	snap := s.snapshot(splitEntries(string(raw)))
	snap.Records, snap.activityErr = s.readNoteRecords(snap)
	return snap, nil
}

func (s *Store) snapshot(entries []string) Snapshot {
	text := joinEntries(entries)
	return Snapshot{
		Text:    text,
		Entries: entries,
		Chars:   utf8.RuneCountInString(text),
		Limit:   s.limit,
		Rev:     revisionOf(text),
	}
}

// revisionOf fingerprints the notes. Short on purpose: it travels to the
// browser and back on every save, and it only has to distinguish one version
// of one small file from the next.
func revisionOf(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])[:12]
}

// Add stores one new note. An exact duplicate is accepted and changed nothing,
// the way Hermes does it: an agent re-learning something it already knows
// should not have to handle an error.
func (s *Store) Add(content string) (Snapshot, bool, error) {
	content = normalizeEntry(content)
	if !hasNoteContent(content) {
		return Snapshot{Limit: s.limit}, false, ErrNoteContent
	}
	if err := tooLong(content, s.entryMax); err != nil {
		return Snapshot{Limit: s.limit}, false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	snap, err := s.read()
	if err != nil {
		return snap, false, err
	}
	for _, e := range snap.Entries {
		if e == content {
			return snap, false, nil
		}
	}
	if err := s.noteRestatesASkill(content); err != nil {
		return snap, false, err
	}
	next := append(snap.Records, newNoteRecord(content, true))
	written, err := s.write(snap, next, utf8.RuneCountInString(content))
	return written, err == nil, err
}

// Replace swaps the single entry containing oldText for content. Matching on a
// short unique substring is deliberate: an agent that had to quote an entry
// back verbatim would get it subtly wrong and create a second copy instead.
func (s *Store) Replace(oldText, content string) (Snapshot, error) {
	snap, _, err := s.replace(oldText, content)
	return snap, err
}

// replace returns the matched note under the write lock so its receipt cannot
// accidentally describe another writer's update.
func (s *Store) replace(oldText, content string) (Snapshot, string, error) {
	oldText = strings.TrimSpace(oldText)
	content = normalizeEntry(content)
	if oldText == "" {
		return Snapshot{Limit: s.limit}, "", fmt.Errorf("memory: replace needs the text to find and the text to store")
	}
	if !hasNoteContent(content) {
		return Snapshot{Limit: s.limit}, "", ErrNoteContent
	}
	if err := tooLong(content, s.entryMax); err != nil {
		return Snapshot{Limit: s.limit}, "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	snap, err := s.read()
	if err != nil {
		return snap, "", err
	}
	if err := s.noteRestatesASkill(content); err != nil {
		return snap, "", err
	}
	idx, err := matchOne(snap.Entries, oldText)
	if err != nil {
		return snap, "", err
	}
	matched := snap.Entries[idx]
	next := append([]NoteRecord(nil), snap.Records...)
	grew := utf8.RuneCountInString(content) - utf8.RuneCountInString(matched)
	next[idx].Text = content
	if grew < 0 {
		grew = 0
	}
	written, err := s.write(snap, next, grew)
	var overflow *OverflowError
	if errors.As(err, &overflow) {
		overflow.Matched = matched
	}
	return written, matched, err
}

type noteCapacityPreview struct {
	current    Snapshot
	proposed   int
	matched    string
	maxContent int
}

// previewRejectedNote supplements an already-refused per-entry write. Read
// and unique matching share the store lock, and this never changes a draft or
// file. content is the normalized add/replace content from that refusal.
func (s *Store) previewRejectedNote(action, oldText, content string) (*noteCapacityPreview, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	snap, err := s.read()
	if err != nil {
		return nil, err
	}
	entries := append([]string(nil), snap.Entries...)
	matched := ""
	if action == "add" {
		entries = append(entries, content)
	} else {
		index, err := matchOne(entries, strings.TrimSpace(oldText))
		if err != nil {
			return nil, err
		}
		matched, entries[index] = entries[index], content
	}
	proposed := s.snapshot(entries).Chars
	maxContent := min(s.entryMax, max(0, utf8.RuneCountInString(content)+s.limit-proposed))
	if action == "add" {
		for _, existing := range snap.Entries {
			if existing == content {
				// The original candidate adds no duplicate, but shortening it
				// creates a distinct addition and still pays for its separator.
				proposed = snap.Chars
				break
			}
		}
	}
	return &noteCapacityPreview{current: snap, proposed: proposed, matched: matched, maxContent: maxContent}, nil
}

// Remove drops the single entry containing oldText and reports the entry it
// dropped, because "removed a note" is not something a user can check and
// "removed this note" is.
func (s *Store) Remove(oldText string) (Snapshot, string, error) {
	oldText = strings.TrimSpace(oldText)
	if oldText == "" {
		return Snapshot{Limit: s.limit}, "", fmt.Errorf("memory: remove needs the text to find")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	snap, err := s.read()
	if err != nil {
		return snap, "", err
	}
	idx, err := matchOne(snap.Entries, oldText)
	if err != nil {
		return snap, "", err
	}
	dropped := snap.Entries[idx]
	next := removeNoteRecord(snap.Records, idx)
	written, err := s.write(snap, next, 0)
	return written, dropped, err
}

// Overwrite replaces the whole store, which is what the Memory panel's editor
// does. The limit still applies: a hand-written file that no longer fits in a
// prompt is the same problem whoever typed it.
func (s *Store) Overwrite(text string) (Snapshot, error) {
	return s.OverwriteIf("", text)
}

// OverwriteIf replaces the whole store only if it still holds the revision the
// caller last read. An empty rev overwrites whatever is there, which is what a
// caller that never read has to do.
func (s *Store) OverwriteIf(rev, text string) (Snapshot, error) {
	return s.overwriteIf(rev, text, false)
}

// RewriteNotesIf saves ordered, reviewed wording changes. A retained note
// keeps its identity even when several entries change in the same save.
func (s *Store) RewriteNotesIf(rev, text string) (Snapshot, error) {
	return s.overwriteIf(rev, text, true)
}

func (s *Store) overwriteIf(rev, text string, ordered bool) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.read()
	if err != nil {
		return current, err
	}
	if rev != "" && current.Rev != rev {
		return current, &ConflictError{Current: current}
	}
	entries := splitEntries(text)
	if ordered && (rev == "" || len(entries) != len(current.Entries)) {
		return current, ErrNoteRewrite
	}
	// A hand edit can retain each historical entry as many times as it
	// already occurs. Validate additions without making old files uneditable.
	legacy := make(map[string]int)
	for _, entry := range entries {
		if !hasNoteContent(entry) {
			legacy[entry]++
		}
	}
	if len(legacy) != 0 {
		for _, entry := range current.Entries {
			if legacy[entry] > 1 {
				legacy[entry]--
			} else {
				delete(legacy, entry)
			}
		}
		if len(legacy) != 0 {
			return current, ErrNoteContent
		}
	}
	if ordered {
		records := append([]NoteRecord(nil), current.Records...)
		for i, text := range entries {
			if records[i].Text != text {
				records[i].Text = text
				records[i].Generated = false
			}
		}
		return s.write(current, records, 0)
	}
	return s.write(current, editorNoteRecords(current.Records, entries), 0)
}

// write persists entries, refusing a result that does not fit. adding is how
// much of the result is new, for the error message.
func (s *Store) write(current Snapshot, records []NoteRecord, adding int) (Snapshot, error) {
	next := s.snapshotRecords(records)
	if s.draft != nil && s.draft.closed {
		return current, ErrDraftClosed
	}
	if next.Chars > s.limit {
		return current, &OverflowError{
			Usage:   current.Chars,
			Limit:   s.limit,
			Adding:  adding,
			WouldBe: next.Chars,
			Entries: current.Entries,
		}
	}
	if s.draft != nil {
		s.draft.records = next.Records
		return next, nil
	}
	return s.persistNoteRecords(current, next)
}

func (s *Store) persistNoteRecords(current, next Snapshot) (Snapshot, error) {
	if current.activityErr != nil {
		return current, current.activityErr
	}
	changed := next.Text != current.Text
	if changed {
		commitNoteRecords(&next, current, time.Now().UTC())
		// Prepare both revisions before replacing the Markdown. If the last
		// write fails, the old content still selects its own intact metadata.
		if err := s.writeNoteLedger(noteLedger{
			Current: noteStateFor(current), Pending: noteStateFor(next),
		}); err != nil {
			return current, err
		}
	} else {
		next.Records = current.Records
	}
	body := next.Text
	if body != "" {
		body += "\n"
	}
	if err := writeAtomic(s.memoryPath(), body); err != nil {
		return current, err
	}
	if changed {
		// The prepared ledger already serves the committed text. Compaction
		// removes the old revision and lets later direct Markdown edits match
		// unchanged notes against the latest lineage.
		_ = s.writeNoteLedger(noteLedger{Current: noteStateFor(next)})
	}
	return next, nil
}

func (s *Store) memoryPath() string { return filepath.Join(s.dir, MemoryFile) }

// matchOne finds the one entry containing text. Both failures are the model's
// to fix, so they are separate errors rather than one "not applied".
func matchOne(entries []string, text string) (int, error) {
	var hits []int
	for i, e := range entries {
		if strings.Contains(e, text) {
			hits = append(hits, i)
		}
	}
	if len(hits) == 0 {
		return 0, &MatchError{Err: ErrNoMatch, Text: text, Entries: entries}
	}
	if len(hits) > 1 {
		matched := make([]string, len(hits))
		for i, idx := range hits {
			matched[i] = entries[idx]
		}
		return 0, &MatchError{Err: ErrAmbiguous, Text: text, Entries: entries, Matching: matched}
	}
	return hits[0], nil
}

// splitEntries reads the file back into entries. A blank line separates them,
// so the file stays ordinary Markdown that a person can edit by hand.
func splitEntries(raw string) []string {
	var out []string
	for _, block := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n\n") {
		if e := normalizeEntry(block); e != "" {
			out = append(out, e)
		}
	}
	return out
}

func joinEntries(entries []string) string {
	return strings.Join(entries, "\n\n")
}

// normalizeEntry trims an entry and collapses the blank lines inside it. A
// stored entry may not contain a blank line, because that is the separator
// splitEntries reads it back with — one that slipped through would reappear as
// two entries on the next read.
func normalizeEntry(s string) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	kept := make([]string, 0, len(lines))
	for _, l := range lines {
		if strings.TrimSpace(l) != "" {
			kept = append(kept, strings.TrimRight(l, " \t"))
		}
	}
	return strings.TrimSpace(strings.Join(kept, "\n"))
}

func hasNoteContent(content string) bool {
	return strings.ContainsFunc(content, func(r rune) bool {
		return unicode.IsLetter(r) || unicode.IsNumber(r)
	})
}

func writeAtomic(path, body string) error {
	if err := os.MkdirAll(filepath.Dir(path), dirPerm); err != nil {
		return fmt.Errorf("memory: create %s: %w", filepath.Dir(path), err)
	}
	if _, err := os.Lstat(path + ".tmp"); !errors.Is(err, os.ErrNotExist) {
		if err == nil {
			err = os.ErrExist
		}
		return fmt.Errorf("memory: inspect %s.tmp: %w", filepath.Base(path), err)
	}
	temp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return fmt.Errorf("memory: prepare %s: %w", filepath.Base(path), err)
	}
	defer os.Remove(temp.Name())
	_, writeErr := temp.WriteString(body)
	if err := errors.Join(writeErr, temp.Close()); err != nil {
		return fmt.Errorf("memory: write %s: %w", filepath.Base(path), err)
	}
	if err := os.Rename(temp.Name(), path); err != nil {
		return fmt.Errorf("memory: replace %s: %w", filepath.Base(path), err)
	}
	return nil
}
