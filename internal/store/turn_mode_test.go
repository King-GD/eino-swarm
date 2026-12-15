package store

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// A pre-upgrade database has no digest column. Opening one must neither
// backfill an approval from the current conversation nor lose new bindings
// on the next reopen.
func TestImplementationBindingStaysPrivateAndLeavesLegacyTurnsUnbound(t *testing.T) {
	path := filepath.Join(t.TempDir(), "upgrade.db")
	reopen := func() *Store {
		t.Helper()
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	const body = "Check the selected work."
	s := reopen()
	th := &Thread{Title: "Private plan", PlanMarkdown: body, PlanMode: true}
	if err := s.CreateThread(th); err != nil {
		t.Fatal(err)
	}
	old := &Turn{ThreadID: th.ID, UserText: "Previous"}
	if err := s.CreateTurn(old); err != nil {
		t.Fatal(err)
	}
	if err := s.db.Exec("ALTER TABLE turns DROP COLUMN implementation_digest").Error; err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = reopen()
	current := &Turn{ThreadID: th.ID, UserText: "Execute"}
	_, err := s.CreateAdmittedTurn(t.Context(), TurnAdmission{
		Turn: current, Input: Message{Role: "user", Content: current.UserText, Source: MessageSourcePlan},
		InitialEvent: &Event{Kind: KindPlanImplemented},
		Plan:         &PlanTurnAdmission{ExpectedMode: true, Implementation: &PlanImplementation{ExpectedMarkdown: body, Markdown: body}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = reopen()
	defer s.Close()
	previous, err := s.GetTurn(old.ID)
	if err != nil || previous.ImplementationDigest != "" || previous.MatchesImplementation(body) {
		t.Fatal("legacy approval invented", err)
	}
	got, err := s.LatestTurn(th.ID)
	want := fmt.Sprintf("%x", sha256.Sum256([]byte(body)))
	if err != nil || got.ID != current.ID || got.ImplementationDigest != want || !got.MatchesImplementation(body) {
		t.Fatal("lost exact approval binding", err)
	}
	response, err := json.Marshal(got)
	if err != nil || strings.Contains(string(response), want) || strings.Contains(string(response), body) {
		t.Fatal("binding exposed to a client")
	}
}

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

// Never infer execution from a missing or cancelled live mode lookup.
func TestThreadPlanModeRequiresCurrentStoredEvidence(t *testing.T) {
	s := open(t)
	th := &Thread{Title: "Mode changes", PlanMarkdown: "Draft"}
	if err := s.CreateThread(th); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []bool{false, true, false} {
		if err := s.UpdateThread(th.ID, map[string]any{"plan_mode": mode}); err != nil {
			t.Fatal(err)
		}
		if got, err := s.ThreadPlanMode(t.Context(), th.ID); err != nil || got != mode {
			t.Fatalf("%v: %v %v", mode, got, err)
		}
	}
	if _, err := s.ThreadPlanMode(t.Context(), "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatal("unknown thread", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.ThreadPlanMode(ctx, th.ID); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled lookup", err)
	}
}
