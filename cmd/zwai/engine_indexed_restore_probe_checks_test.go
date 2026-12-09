package main

import (
	"path/filepath"
	"strings"
	"testing"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/app"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestIndexedStartupProbeMeasuresHistoryAndGraphMetadataSeparately(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "probe.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	thread := &store.Thread{Title: "Closed history"}
	if err := st.CreateThread(thread); err != nil {
		t.Fatal(err)
	}
	turn := &store.Turn{ThreadID: thread.ID, GraphTools: true, GraphLocalPending: true}
	if err := st.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	if err := st.FinishTurn(turn.ID, store.TurnDone, "Closed answer", ""); err != nil {
		t.Fatal(err)
	}
	const body = "Original tool evidence"
	event := &store.Event{ThreadID: thread.ID, TurnID: turn.ID, Kind: "done", AgentID: swarm.DefaultManagerID, Text: body}
	if err := st.AppendEvent(event); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZWAI_INDEXED_RESTORE_PROBE", filepath.Join(dir, "readiness.json"))
	t.Setenv("ZWAI_INDEXED_RESTORE_WORK", "")
	probe, err := observeIndexedStartup(&app.App{Store: st})
	if err != nil {
		t.Fatal(err)
	}
	source, err := st.NextGraphLocalSource(t.Context(), store.GraphLocalSource{}, swarm.DefaultManagerID)
	if err != nil || source.TurnID != turn.ID || source.TerminalSeq != event.Seq {
		t.Fatalf("graph pending metadata did not resolve the original identity: %+v, %v", source, err)
	}
	if got := probe.evidence; got.GraphPendingLookups != 1 || got.HistoryReads != 0 || len(got.Unexpected) != 0 {
		t.Fatalf("bounded metadata was classified as closed history: %+v", got)
	}

	// Both a conventional full read and the same pending lookup with an
	// added body column must reach the closed-history guard.
	if events, err := st.ListEvents(thread.ID, 0, 0); err != nil || len(events) != 1 || events[0].Text != body {
		t.Fatalf("full history counterexample did not read the body: %+v, %v", events, err)
	}
	query := strings.Replace(indexedStartupGraphPendingLookup, "terminal.seq as terminal_seq", "terminal.seq as terminal_seq, terminal.text as body", 1)
	var leaked struct{ Body string }
	if err := st.DB().Raw(query, swarm.DefaultManagerID, "", 0).Scan(&leaked).Error; err != nil || leaked.Body != body {
		t.Fatalf("graph-shaped counterexample did not read the body: %+v, %v", leaked, err)
	}
	if got := probe.evidence; got.GraphPendingLookups != 1 || got.HistoryReads != 2 || len(got.Unexpected) != 2 {
		t.Fatalf("observer failed to report both closed-history reads: %+v", got)
	}
}
