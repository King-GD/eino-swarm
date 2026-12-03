package engine

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestHumanGraphCorrectionRejectsUnreadableDataGeneration(t *testing.T) {
	dir := t.TempDir()
	e := newTestEngineAt(t, dir)
	thread := &store.Thread{Title: "Review"}
	if err := e.store.CreateThread(thread); err != nil {
		t.Fatal(err)
	}
	in := graph.Correction{RequestID: "fix", Action: graph.CorrectionAdd, Rel: "references",
		From: &graph.CorrectionEndpoint{Kind: "domain", Attrs: map[string]any{"domain": "example.test"}},
		To:   &graph.CorrectionEndpoint{Kind: "file", Attrs: map[string]any{"path": "/work/notes.md"}},
	}
	path := filepath.Join(dir, "data-generation")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	// If the data epoch cannot be established, even an otherwise valid draft
	// must leave the previous graph untouched.
	_, err := e.ApplyGraphCorrection(t.Context(), thread.ID, in, 0)
	var pathError *os.PathError
	if !errors.As(err, &pathError) || pathError.Path != path {
		t.Fatalf("unreadable generation returned %v", err)
	}
	view, err := e.store.ReadGraph(t.Context(), thread.ID, store.GraphQuery{All: true})
	if err != nil || view.Revision != 0 || len(view.Links) != 0 {
		t.Fatalf("could not prove unchanged work records: view=%+v err=%v", view, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if result, err := e.ApplyGraphCorrection(t.Context(), thread.ID, in, 0); err != nil || result.Revision != 1 {
		t.Fatalf("fresh retry after restoring data generation: correction=%+v err=%v", result, err)
	}
	e.BeginRestore()
	if _, err := e.ApplyGraphCorrection(t.Context(), thread.ID, in, 0); err == nil {
		t.Fatal("a correction was admitted during recovery")
	}
}
