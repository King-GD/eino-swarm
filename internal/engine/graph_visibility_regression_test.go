package engine

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// Credential attributes stay private on ordinary graph reads. Local and
// semantic replay share that projection; they never expose raw secrets through
// the working-graph snapshot.
func TestGraphSnapshotKeepsRepositoryCredentialsPrivate(t *testing.T) {
	const secret = "dummy-audit-repo-password"
	const secretByID = "dummy-audit-by-id-password"
	e := newTestEngine(t)
	th, err := e.CreateThread("Audit", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := &store.Turn{ThreadID: th.ID, GraphTools: true}
	if err := e.store.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	seed, _, err := e.store.ApplyGraph(t.Context(), store.GraphCaller{ThreadID: th.ID, TurnID: turn.ID, AgentID: "manager"}, graph.Batch{
		Subjects: []graph.SubjectInput{
			{Ref: "repo", Kind: "repo", Attrs: map[string]any{"url": "https://fixture:" + secret + "@example.test/acme/audit.git"}},
			{Ref: "addr", Kind: "ip", Attrs: map[string]any{"ip": "203.0.113.9"}},
		},
		Links: []graph.LinkInput{{From: "repo", To: "addr", Rel: "served_from"}},
	})
	if err != nil || len(seed.Subjects) != 2 {
		t.Fatalf("seed=%+v err=%v", seed, err)
	}
	repo := seed.Subjects[0]
	if _, _, err := e.store.ApplyGraph(t.Context(), store.GraphCaller{ThreadID: th.ID, TurnID: turn.ID, AgentID: "manager", CurrentToolCallID: "by-id"}, graph.Batch{
		Subjects: []graph.SubjectInput{{ID: repo.ID, Version: repo.Version, Attrs: map[string]any{"credential": secretByID}}},
	}); err != nil {
		t.Fatal(err)
	}
	view, err := e.ReadThreadGraph(t.Context(), th.ID, store.GraphQuery{All: true, Limit: -1})
	if err != nil || view.Revision < 2 || len(view.Subjects) != 2 {
		t.Fatalf("revision=%d subjects=%d err=%v", view.Revision, len(view.Subjects), err)
	}
	raw, err := json.Marshal(view)
	if err != nil || strings.Contains(string(raw), secret) || strings.Contains(string(raw), secretByID) {
		t.Fatal("the graph snapshot exposed a credential or could not be encoded")
	}
}
