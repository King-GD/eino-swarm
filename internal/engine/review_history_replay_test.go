package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/memory"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// An opt-in, local-only component replay. This file can be overlaid on
// the reference commit too. Never write corpus text into failure reports.
type replayRef struct {
	Thread string `json:"thread_id"`
	Turn   string `json:"turn_id"`
	Seq    int64
	Kind   string
}

type replayVersion struct {
	Digest  string
	Sources []replayRef
}

type replayEdit struct {
	Thread                string `json:"thread_id"`
	Turn                  string `json:"turn_id"`
	Action, Before, After string
	Sources               []struct {
		Seq        int64
		Rank       int64
		Kind, Text string
	}
}

func TestHistoricalNoteEvolution(t *testing.T) {
	path := os.Getenv("ZWAI_NOTE_REPLAY")
	if path == "" {
		t.Skip("needs a private, frozen transfer")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var corpus struct {
		Cases []struct {
			ID    string
			Steps []replayEdit
		}
	}
	if json.Unmarshal(raw, &corpus) != nil || len(corpus.Cases) == 0 {
		t.Fatal("invalid fixture")
	}
	var steps, writes, linked, prior, bytes, attempts, blocked, stale, active int
	for _, c := range corpus.Cases {
		s := memory.New(t.TempDir(), 6000)
		if len(c.Steps) == 0 {
			t.Fatal("empty sequence")
		}
		if seed := c.Steps[0].Before; seed != "" {
			if _, err := s.Overwrite(seed); err != nil {
				t.Fatal("seed failed")
			}
		}
		for i, step := range c.Steps {
			steps++
			if i > 0 && c.Steps[i-1].After != step.Before {
				t.Fatal("broken transfer")
			}
			result := runHistoryEdit(t, s, step)
			if result != "" {
				t.Errorf("forward refusal %s %d %s", c.ID, i, result)
				break
			}
			s = memory.New(s.Dir(), 6000)
			snap, err := s.Read()
			if err != nil || snap.Text != step.After || len(snap.Records) != 1 {
				t.Fatal("wrong published text")
			}
			writes++
			ledger, err := os.ReadFile(filepath.Join(s.Dir(), "notes-activity.json"))
			if err != nil {
				t.Fatal("missing ledger")
			}
			bytes += len(ledger)
			var state struct {
				Current struct {
					Records []struct {
						ID      string
						History struct {
							Versions []replayVersion
						}
					}
				}
			}
			if json.Unmarshal(ledger, &state) != nil || len(state.Current.Records) != 1 || state.Current.Records[0].ID != snap.Records[0].ID {
				t.Fatal("invalid ledger")
			}
			versions := state.Current.Records[0].History.Versions
			if os.Getenv("ZWAI_NOTE_REFERENCE") != "1" && len(versions) < min(8, i+1) {
				t.Fatal("missing committed version")
			}
			for j := 0; j <= min(7, i); j++ {
				if j >= len(versions) {
					continue
				}
				v := versions[j]
				want := c.Steps[i-j]
				hash := sha256.Sum256([]byte(want.After))
				if v.Digest != hex.EncodeToString(hash[:]) || len(v.Sources) != len(want.Sources) {
					t.Fatal("revision mismatch")
				}
				for _, src := range want.Sources {
					k := slices.IndexFunc(v.Sources, func(x replayRef) bool {
						return x.Thread == want.Thread && x.Turn == want.Turn && x.Seq == src.Seq && x.Kind == src.Kind
					})
					if k < 0 {
						t.Fatal("wrong attribution")
					}
					if j == 0 {
						linked++
					} else {
						prior++
					}
				}
			}
			if i == 0 {
				continue
			}
			// Inject a prior edit into its own copy, leaving the forward stream untouched.
			older := c.Steps[i-1]
			older.Action = "replace"
			older.Before = step.After
			if older.After == step.After || strings.Contains(older.After, step.After) {
				continue
			}
			copyStore := memory.New(t.TempDir(), 6000)
			for _, name := range []string{"notes-activity.json", memory.MemoryFile} {
				data, err := os.ReadFile(filepath.Join(s.Dir(), name))
				if err != nil || os.WriteFile(filepath.Join(copyStore.Dir(), name), data, 0600) != nil {
					t.Fatal("clone failed")
				}
			}
			attempts++
			code := runHistoryEdit(t, copyStore, older)
			if code != "" {
				blocked++
			}
			if code == "stale_evidence" {
				stale++
			}
			after, err := copyStore.Read()
			if err != nil {
				t.Fatal(err)
			}
			if after.Text == step.After {
				active++
			}
		}
	}
	if os.Getenv("ZWAI_NOTE_REFERENCE") != "1" && (stale != attempts || active != attempts) {
		t.Error("lost protection against stale sources")
	}
	t.Logf("cases=%d attempted=%d written=%d current_refs=%d earlier_refs=%d cumulative_bytes=%d injected=%d refused=%d stale=%d preserved=%d", len(corpus.Cases), steps, writes, linked, prior, bytes, attempts, blocked, stale, active)
}

func runHistoryEdit(t *testing.T, s *memory.Store, edit replayEdit) string {
	t.Helper()
	op := reviewOperation{Target: memory.ToolMemory, Action: edit.Action, OldText: edit.Before, Content: edit.After}
	b := &reviewBatchTool{store: s, mu: &sync.Mutex{}, sources: map[int64]store.Event{}, outcome: &reviewOutcome{}}
	for i, src := range edit.Sources {
		if src.Rank < 1 || src.Text == "" {
			t.Fatal("missing source")
		}
		handle := int64(i + 1)
		b.sources[handle] = store.Event{ID: uint(src.Rank), ThreadID: edit.Thread, TurnID: edit.Turn, Kind: src.Kind, Seq: src.Seq, Text: src.Text, CreatedAt: time.Unix(src.Rank, 0)}
		op.Evidence = append(op.Evidence, reviewCitation{Seq: handle, Quote: src.Text})
	}
	raw, err := b.InvokableRun(t.Context(), encodeReviewOperations(t, []reviewOperation{op}))
	var receipt struct {
		Success bool
		Code    string
	}
	if err != nil || json.Unmarshal([]byte(raw), &receipt) != nil || (!receipt.Success && receipt.Code == "") {
		t.Fatal("missing review receipt")
	}
	return receipt.Code
}

// The relation is assigned by an independent rubric. This isolates the cost
// of implementing the requested edit from the model's choice of relation.
func TestHistoricalNoteAdditions(t *testing.T) {
	path := os.Getenv("ZWAI_NOTE_ADDITIONS")
	if path == "" {
		t.Skip("requires private transfer with relation labels")
	}
	raw, err := os.ReadFile(path)
	var edits []replayEdit
	if err != nil || json.Unmarshal(raw, &edits) != nil || len(edits) == 0 {
		t.Fatal("invalid additions")
	}
	passed := 0
	for _, edit := range edits {
		s := memory.New(t.TempDir(), 6000)
		before := edit.Before
		if _, err := s.Overwrite(before); err != nil {
			t.Fatal("seed")
		}
		rows := 1
		if edit.Action == "add" {
			edit.Before = ""
			rows = 2
		}
		code := runHistoryEdit(t, s, edit)
		if code != "" {
			continue
		}
		if runHistoryEdit(t, s, edit) != "" {
			t.Fatal("repeat refused")
		}
		snap, err := s.Read()
		if err != nil || len(snap.Records) != rows || !strings.Contains(snap.Text, before) || strings.Count(snap.Text, strings.ReplaceAll(edit.After, "\n\n", "\n")) != 1 {
			t.Fatal("lost or repeated material")
		}
		passed++
	}
	if os.Getenv("ZWAI_NOTE_REFERENCE") != "1" && passed != len(edits) {
		t.Error("an additive edit was refused")
	}
	t.Logf("requested edits=%d preserved=%d", len(edits), passed)
}

// Revert a real edit while a draft is in flight. Matching Markdown alone
// must not let an earlier draft erase the decision to return to that text.
func TestHistoricalNoteRevertDuringDraft(t *testing.T) {
	path := os.Getenv("ZWAI_NOTE_REPLAY")
	if path == "" {
		t.Skip("needs private chains")
	}
	var corpus struct {
		Cases []struct{ Steps []replayEdit }
	}
	raw, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(raw, &corpus) != nil {
		t.Fatal("invalid transfer")
	}
	trials, protected := 0, 0
	for _, c := range corpus.Cases {
		for i, edit := range c.Steps {
			if i == 0 {
				continue
			}
			s := memory.New(t.TempDir(), 6000)
			seed := c.Steps[i-1]
			seed.Before, seed.Action = "", "add"
			if runHistoryEdit(t, s, seed) != "" {
				t.Fatal("seed refused")
			}
			d, err := s.BeginNotesDraft()
			if err != nil {
				t.Fatal(err)
			}
			if _, err = d.Store.Replace(edit.Before, edit.After); err != nil {
				t.Fatal("prepare edit")
			}
			if _, err = s.Replace(edit.Before, edit.After); err != nil {
				t.Fatal("live edit")
			}
			if _, err = s.Replace(edit.After, edit.Before); err != nil {
				t.Fatal("live revert")
			}
			trials++
			_, changed, err := d.Commit()
			if !changed && errors.Is(err, memory.ErrConflict) {
				protected++
			}
		}
	}
	if trials == 0 || os.Getenv("ZWAI_NOTE_REFERENCE") != "1" && protected != trials {
		t.Error("reverted edit overwritten")
	}
	t.Logf("overlapping drafts=%d protected=%d", trials, protected)
}
