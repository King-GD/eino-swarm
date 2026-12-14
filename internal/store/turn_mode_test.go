package store

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// The new marker is internal. An original SQL NULL cannot be treated as
// a recorded authorization, and a stored false must survive reopening.
func TestTurnKeepsItsOriginalPlanningModeAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	th := &Thread{Title: "Planning admission"}
	if err = s.CreateThread(th); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, mode := range []*bool{nil, new(false), new(true)} {
		turn := &Turn{ThreadID: th.ID, PlanModeAtStart: mode}
		if err = s.CreateTurn(turn); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, turn.ID)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	next, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	for i, id := range ids {
		turn, err := next.GetTurn(id)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 && turn.PlanModeAtStart != nil || i > 0 && (turn.PlanModeAtStart == nil || *turn.PlanModeAtStart != (i == 2)) {
			t.Fatal("wrong stored mode", i)
		}
		data, err := json.Marshal(turn)
		if err != nil || strings.Contains(strings.ToLower(strings.ReplaceAll(string(data), "_", "")), "planmodeatstart") {
			t.Fatal("internal marker reached the API", err)
		}
	}
}

// The latest switch can be the opposite of the original transition.
// A page containing only the most recent event would get this wrong.
func TestFirstTurnEventKindIsBoundToBothOwnersAndEarliestSequence(t *testing.T) {
	s := open(t)
	for _, id := range []string{"third", "home"} {
		if err := s.CreateThread(&Thread{ID: id}); err != nil {
			t.Fatal(err)
		}
	}
	for _, e := range []Event{
		{ThreadID: "third", TurnID: "first", Kind: "left"},
		{ThreadID: "home", TurnID: "other", Kind: "left"},
		{ThreadID: "home", TurnID: "first", Kind: "unrelated"},
		{ThreadID: "home", TurnID: "first", Kind: "opened"},
		{ThreadID: "home", TurnID: "first", Kind: "left"},
		{ThreadID: "home", TurnID: "first", Kind: "opened"},
		{ThreadID: "home", TurnID: "first", Kind: "left"},
	} {
		if err := s.AppendEvent(&e); err != nil {
			t.Fatal(err)
		}
	}
	for _, kinds := range [][]string{{"left", "opened"}, {"missing", "opened", "left"}} {
		if got, err := s.FirstTurnEventKind("home", "first", kinds...); err != nil || got != "opened" {
			t.Fatal("earliest kind", got, err)
		}
	}
	if got, err := s.FirstTurnEventKind("home", "first", "absent"); err != nil || got != "" {
		t.Fatal(got, err)
	}
	if err := s.db.Exec("DROP INDEX idx_evt_thread_turn_kind_seq").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.FirstTurnEventKind("home", "first", "left"); err == nil {
		t.Fatal("lookup error treated as no evidence")
	}
}
