package memory

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
)

func historySource(i int) NoteSource {
	return NoteSource{ThreadID: "a", TurnID: "b", RowID: uint(i), Seq: int64(i), Kind: "user", At: time.Unix(int64(i), 0).UTC()}
}

func historyEdit(t *testing.T, d *NotesDraft, old, next string, refs ...NoteSource) {
	t.Helper()
	before := readActivitySnapshot(t, d.Store)
	if old == "" {
		if _, _, err := d.Store.Add(next); err != nil {
			t.Fatal(err)
		}
	} else if _, err := d.Store.Replace(old, next); err != nil {
		t.Fatal(err)
	}
	d.BindReview(before, refs, "replace")
}

func beginHistory(t *testing.T, s *Store) *NotesDraft {
	t.Helper()
	d, err := s.BeginNotesDraft()
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestHistoryTracksOnlyPublishedNotesAndKeepsCounters(t *testing.T) {
	s := New(t.TempDir(), 2000)
	seed := addActivityNote(t, s, "earlier")
	if seed.Versions() != nil {
		t.Fatal("invented source")
	}
	d := beginHistory(t, s)
	historyEdit(t, d, "", "new", historySource(1))
	historyEdit(t, d, "", "new", historySource(9))
	historyEdit(t, d, "earlier", "temporary", historySource(2))
	historyEdit(t, d, "temporary", "final", historySource(2), historySource(3), NoteSource{})
	if _, err := s.ReadNote(seed.ID); err != nil {
		t.Fatal(err)
	}
	if _, changed, err := d.Commit(); err != nil || !changed {
		t.Fatal(err)
	}
	s = New(s.Dir(), s.Limit())
	snap := readActivitySnapshot(t, s)
	versions := snap.Records[0].Versions()
	if snap.Records[0].Views != 1 || len(versions) != 2 || versions[0].Digest != noteFingerprint("final") || versions[1].Digest != noteFingerprint("earlier") || len(versions[1].Sources) != 0 || !slices.Equal(versions[0].Sources, []NoteSource{historySource(2), historySource(3)}) || !slices.Equal(snap.Records[1].Versions()[0].Sources, []NoteSource{historySource(1)}) {
		t.Fatal(versions)
	}
	versions[0].Sources[0].Seq = 99
	if snap.Records[0].Versions()[0].Sources[0].Seq != 2 {
		t.Fatal("caller mutated history")
	}
	stale := beginHistory(t, s)
	historyEdit(t, stale, "final", "unpublished", historySource(4))
	if _, err := s.OverwriteIf(snap.Rev, "manual correction\n\nnew"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := stale.Commit(); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	rows := readActivitySnapshot(t, s).Records[0].Versions()
	if len(rows) != 3 || len(rows[0].Sources) != 0 || rows[1].Digest != noteFingerprint("final") {
		t.Fatalf("manual correction inherited citations: %+v", rows)
	}
}

func TestHistoryIsBoundedAndRejectsMalformedBindings(t *testing.T) {
	s := New(t.TempDir(), 1000)
	var sources []NoteSource
	for i := 1; i <= 11; i++ {
		sources = append(sources, historySource(i))
	}
	prev := ""
	for i := 0; i < 12; i++ {
		d := beginHistory(t, s)
		next := fmt.Sprintf("revision %d", i)
		historyEdit(t, d, prev, next, sources...)
		if _, changed, err := d.Commit(); err != nil || !changed {
			t.Fatal(err)
		}
		prev = next
	}
	record := readActivitySnapshot(t, s).Records[0]
	v := record.Versions()
	if len(v) != 8 || !v[0].Truncated || len(v[0].Sources) != 8 || v[0].Sources[0].Seq != 11 || v[7].Digest != noteFingerprint("revision 4") {
		t.Fatal("bounded history lost recent changes")
	}
	digest := noteFingerprint(prev)
	for _, bad := range [][]NoteVersion{nil, {{Digest: ""}}, {{Digest: digest}, {Digest: "x"}}, {{Digest: digest, Sources: sources}}, {{Digest: digest, Sources: []NoteSource{{}}}}, {{Digest: digest, Sources: []NoteSource{sources[0], sources[0]}}}} {
		if (&noteHistory{Versions: bad}).valid(digest) {
			t.Fatal("invalid history accepted")
		}
	}
}

func TestOlderSourcesCannotUndoAnotherOperationInThisDraft(t *testing.T) {
	s := New(t.TempDir(), 500)
	d := beginHistory(t, s)
	historyEdit(t, d, "", "content", historySource(3))
	rec := readActivitySnapshot(t, d.Store).Records[0]
	if !rec.Supersedes([]NoteSource{historySource(2)}) || rec.Supersedes(nil) || rec.Supersedes([]NoteSource{{}}) || rec.Supersedes([]NoteSource{historySource(1), historySource(3)}) {
		t.Fatal("incorrect pending comparison")
	}
	if _, _, err := d.Commit(); err != nil {
		t.Fatal(err)
	}
	if !readActivitySnapshot(t, s).Records[0].Supersedes([]NoteSource{historySource(2)}) {
		t.Fatal("lost ordering after commit")
	}
}

func TestAdditionsPreserveConditionsAndOnlyDedupeCompleteLines(t *testing.T) {
	n := NoteRecord{Text: "alpha beta\nsecond"}
	if _, err := n.WithAddition("..."); !errors.Is(err, ErrNoteContent) {
		t.Fatal(err)
	}
	for delta, want := range map[string]string{"alpha": "alpha beta\nsecond\nalpha", "second": n.Text, "third\n\nfourth": n.Text + "\nthird\nfourth"} {
		if got, err := n.WithAddition(delta); err != nil || got != want {
			t.Fatal("addition changed the wrong text")
		}
	}
	digest := noteFingerprint(n.Text)
	if (&noteHistory{Versions: []NoteVersion{{Digest: digest, Action: "untrusted"}}}).valid(digest) {
		t.Fatal("unknown review action accepted")
	}
}

func TestFullReplacementRetiresUnpublishedSourcesAndArchiveKeepsTheResult(t *testing.T) {
	s := New(t.TempDir(), 1000)
	d := beginHistory(t, s)
	historyEdit(t, d, "", "discarded", historySource(1))
	historyEdit(t, d, "discarded", "current", historySource(2))
	before := readActivitySnapshot(t, d.Store)
	if _, err := d.Store.Replace("current", "current\nextra"); err != nil {
		t.Fatal(err)
	}
	d.BindReview(before, []NoteSource{historySource(3)}, "supplement")
	snap, _, err := d.Commit()
	if err != nil {
		t.Fatal(err)
	}
	record := snap.Records[0]
	if n, err := s.ArchiveStaleNotes(record.CreatedAt.AddDate(0, 0, 60), 1, 0); err != nil || n != 1 {
		t.Fatal("archive", err)
	}
	archived := readArchivedNote(t, s, record.ID)
	if archived.History == nil || !slices.Equal(archived.History.Versions[0].Sources, []NoteSource{historySource(2), historySource(3)}) {
		t.Fatal("lost current evidence or carried an unrelated edit")
	}
}

func TestRevertingToTheSameTextStillInvalidatesAnOlderReview(t *testing.T) {
	s := New(t.TempDir(), 1000)
	d := beginHistory(t, s)
	historyEdit(t, d, "", "first", historySource(1))
	snap, _, err := d.Commit()
	if err != nil {
		t.Fatal(err)
	}
	old := beginHistory(t, s)
	historyEdit(t, old, "first", "discard", historySource(2))
	if _, err := s.ReadNote(snap.Records[0].ID); err != nil {
		t.Fatal(err)
	}
	if !snap.SameReviewBase(readActivitySnapshot(t, s)) {
		t.Fatal("usage invalidated draft")
	}
	for i, word := range []string{"middle", "first"} {
		live := beginHistory(t, s)
		historyEdit(t, live, readActivitySnapshot(t, s).Text, word, historySource(3+i))
		if _, _, err := live.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	if _, changed, err := old.Commit(); !errors.Is(err, ErrConflict) || changed {
		t.Fatal("stale draft overwrote newer evidence")
	}
	if got := readActivitySnapshot(t, s); got.Rev != snap.Rev || got.Records[0].Versions()[0].Sources[0].Seq != 4 {
		t.Fatal("lost reversion")
	}
}
