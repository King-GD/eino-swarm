package engine

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/memory"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// Review handles belong to the temporary input. Two threads can share one
// event sequence and a reviewer can quote one event twice.
func TestReviewKeepsOriginalSourcesOnlyOnTheCommittedNote(t *testing.T) {
	first := store.Event{ID: 11, ThreadID: "scope-a", TurnID: "turn-a", Kind: KindUser, Seq: 7, Text: "first source", CreatedAt: time.Unix(8, 0)}
	second := store.Event{ID: 12, ThreadID: "scope-b", TurnID: "turn-b", Kind: KindUser, Seq: 7, Text: "second source", CreatedAt: time.Unix(9, 0)}
	batch := testReviewBatch(t, map[int64]store.Event{1: first, 2: second})
	cite := []reviewCitation{{Seq: 1, Quote: "first"}, {Seq: 1, Quote: "source"}, {Seq: 2, Quote: "second"}}
	invokeTestReviewBatch(t, batch, []reviewOperation{{Target: memory.ToolMemory, Action: "add", Content: "initial note", Evidence: cite}}, true)
	current, err := batch.store.Read()
	if err != nil {
		t.Fatal(err)
	}
	if err := batch.store.ActivateNotes(current.Records); err != nil {
		t.Fatal(err)
	}
	public, _ := json.Marshal(current)
	if bytes.Contains(public, []byte("scope-a")) {
		t.Fatal("private locator escaped")
	}
	raw, err := os.ReadFile(filepath.Join(batch.store.Dir(), "notes-activity.json"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Count(raw, []byte("scope-a")) != 1 || bytes.Count(raw, []byte("scope-b")) != 1 || bytes.Count(raw, []byte(`"seq":7`)) != 2 || bytes.Contains(raw, []byte("first source")) {
		t.Fatal("missing, duplicated or unscoped evidence")
	}
}

func TestLateReviewCannotReplaceOrRemoveNewerEvidence(t *testing.T) {
	old := store.Event{ID: 1, ThreadID: "source", TurnID: "early", Seq: 1, Kind: KindUser, Text: "earlier", CreatedAt: time.Unix(100, 0)}
	latest := store.Event{ID: 2, ThreadID: "source", TurnID: "later", Seq: 2, Kind: KindUser, Text: "later", CreatedAt: time.Unix(103, 0)}
	batch := testReviewBatch(t, map[int64]store.Event{7: old, 8: latest})
	op := reviewOperation{Target: memory.ToolMemory, Action: "add", Content: latest.Text, Evidence: []reviewCitation{{8, latest.Text}}}
	invokeTestReviewBatch(t, batch, []reviewOperation{op}, true)
	next := testReviewBatch(t, batch.sources)
	next.store = batch.store
	op.OldText, op.Content, op.Action, op.Evidence = latest.Text, old.Text, "replace", []reviewCitation{{7, old.Text}}
	invokeTestReviewBatch(t, next, []reviewOperation{op}, false)
	op.Action, op.Content = "remove", ""
	invokeTestReviewBatch(t, next, []reviewOperation{op}, false)
	assertReviewBatchNotes(t, next, latest.Text)
	if len(next.outcome.Refused) != 2 || next.outcome.Refused[0].Code != "stale_evidence" {
		t.Fatal(next.outcome.Refused)
	}
	// One citation can still clarify its own finding.
	op.Action, op.Content, op.Evidence = "replace", "restated", []reviewCitation{{8, latest.Text}}
	invokeTestReviewBatch(t, next, []reviewOperation{op}, true)
	assertReviewBatchNotes(t, next, "restated")
}

func TestReviewAdditionsKeepOriginalWordingAndEvidenceByIdentity(t *testing.T) {
	first := store.Event{ID: 1, ThreadID: "source", TurnID: "t", Seq: 1, Kind: KindUser, Text: "extra condition", CreatedAt: time.Unix(10, 0)}
	second := store.Event{ID: 2, ThreadID: "source", TurnID: "t", Seq: 2, Kind: KindUser, Text: "except when unavailable", CreatedAt: time.Unix(11, 0)}
	batch := testReviewBatch(t, map[int64]store.Event{1: first, 2: second})
	if _, err := batch.store.Overwrite("First policy\n\nSecond policy"); err != nil {
		t.Fatal(err)
	}
	a := reviewOperation{Target: memory.ToolMemory, Action: "supplement", OldText: "Second", Content: first.Text, Evidence: []reviewCitation{{1, first.Text}}}
	b := reviewOperation{Target: memory.ToolMemory, Action: "exception", OldText: "First", NewText: second.Text, Evidence: []reviewCitation{{2, second.Text}}}
	for _, bad := range []string{"", "unrelated 193", "!", string(bytes.Repeat([]byte("w"), 300))} {
		invalid := a
		invalid.Content = bad
		invokeTestReviewBatch(t, batch, []reviewOperation{b, invalid}, false)
		assertReviewBatchNotes(t, batch, "First policy", "Second policy")
	}
	invokeTestReviewBatch(t, batch, []reviewOperation{a, b}, true)
	assertReviewBatchNotes(t, batch, "First policy\n"+second.Text, "Second policy\n"+first.Text)
	snap, err := batch.store.Read()
	if err != nil {
		t.Fatal(err)
	}
	for i, n := range snap.Records {
		version := n.Versions()[0]
		if len(version.Sources) != 1 || version.Sources[0].Seq != int64(2-i) || version.Action != []string{"exception", "supplement"}[i] {
			t.Fatalf("wrong note lineage: %+v", version)
		}
	}
	if batch.outcome.Evidence[0].Action != a.Action || batch.outcome.Evidence[1].Action != b.Action {
		t.Fatal("lost proposal intent")
	}
}
