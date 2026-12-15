package store

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"gorm.io/gorm"
)

// An old queue does not prove where its messages were composed. A restart,
// an ordinary edit or a caller's in-memory copy must not grant execution.
func TestWaitingRequestsPreserveTheirOriginalRestrictionsAcrossUpgrades(t *testing.T) {
	db := filepath.Join(t.TempDir(), "waiting.db")
	openHere := func() *Store {
		s, err := Open(db)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := openHere()
	defer func() { _ = s.Close() }()
	th := &Thread{Title: "Waiting requests"}
	if err := s.CreateThread(th); err != nil {
		t.Fatal(err)
	}
	queue := func(text string) *Followup {
		t.Helper()
		item, err := s.EnqueueFollowup(th.ID, text)
		if err != nil {
			t.Fatal(err)
		}
		return item
	}
	planning := func(mode bool) {
		if err := s.UpdateThread(th.ID, map[string]any{"plan_mode": mode}); err != nil {
			t.Fatal(err)
		}
	}
	reopen := func() {
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		s = openHere()
	}
	old := queue("Unattributed")
	if err := s.db.Exec("ALTER TABLE followups DROP COLUMN execution_allowed").Error; err != nil {
		t.Fatal(err)
	}
	reopen()
	normal := queue("Ordinary")
	editInPlan := queue("Revised")
	planning(true)
	restricted := queue("Planning")
	if !normal.ExecutionAllowed || restricted.ExecutionAllowed {
		t.Fatal("wrong initial scope")
	}
	if x, err := s.RequeueFollowup(th.ID, editInPlan.ID, "Changed while planning"); err != nil || x.ExecutionAllowed || x.Seq <= restricted.Seq {
		t.Fatalf("edit did not narrow scope: %+v %v", x, err)
	}
	planning(false)
	if x, err := s.RequeueFollowup(th.ID, restricted.ID, "Updated after closing planning"); err != nil || x.ExecutionAllowed {
		t.Fatalf("edit lifted restriction: %+v %v", x, err)
	}
	held, err := s.EnqueueFollowupInput(th.ID, "Started in planning", []string{"queued.txt"}, nil, true)
	if err != nil || held.ExecutionAllowed {
		t.Fatalf("lost earlier restriction: %+v %v", held, err)
	}
	reopen()
	eligible, err := s.GetFollowup(th.ID, normal.ID)
	if err != nil || !eligible.ExecutionAllowed {
		t.Fatal("ordinary request blocked", err)
	}
	for _, original := range []*Followup{old, editInPlan, restricted, held} {
		item, err := s.GetFollowup(th.ID, original.ID)
		if err != nil || item.ExecutionAllowed {
			t.Fatalf("widened request: %+v %v", item, err)
		}
		data, err := json.Marshal(item)
		if err != nil || strings.Contains(strings.ToLower(string(data)), "execution") {
			t.Fatalf("private field leaked: %s", data)
		}
		item.ExecutionAllowed = true
		turn := &Turn{ThreadID: th.ID, UserText: item.Text}
		_, err = s.CreateAdmittedTurn(t.Context(), TurnAdmission{Turn: turn, Input: Message{Role: "user", Content: item.Text}, Followup: item})
		if !errors.Is(err, ErrFollowupPlanning) {
			t.Fatalf("accepted stale authority: %v", err)
		}
		kept, err := s.GetFollowup(th.ID, item.ID)
		if err != nil || kept.Text != item.Text || kept.Seq != item.Seq || kept.ExecutionAllowed {
			t.Fatalf("refusal lost row: %+v %v", kept, err)
		}
	}
	if got, err := s.ListTurns(th.ID); err != nil || len(got) != 0 {
		t.Fatalf("partial admission: %+v %v", got, err)
	}
	planning(true)
	current, err := s.GetFollowup(th.ID, held.ID)
	if err != nil || len(current.Files) != 1 || current.Files[0] != held.Files[0] {
		t.Fatalf("lost file selection: %+v %v", current, err)
	}
}

// A transient storage failure between the queue claim and the check
// must roll back the claim before any steering receipt is published.
func TestPlanningFollowupRemainsAvailableWhenTheModeCannotBeRead(t *testing.T) {
	s := open(t)
	th := &Thread{Title: "Blocked read", PlanMode: true}
	if _, err := s.EnqueueFollowup("missing", "No thread"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing thread: %v", err)
	}
	if _, err := s.RequeueFollowup("missing", "missing", "Updated"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("edit on missing thread: %v", err)
	}
	if err := s.CreateThread(th); err != nil {
		t.Fatal(err)
	}
	turn := &Turn{ThreadID: th.ID, PlanModeAtStart: &th.PlanMode}
	if err := s.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	item, err := s.EnqueueFollowup(th.ID, "Still waiting")
	if err != nil {
		t.Fatal(err)
	}
	var failed atomic.Bool
	blocked := errors.New("cannot read mode")
	if err := s.db.Callback().Query().Before("gorm:query").Register("test:mode_unavailable_at_claim", func(tx *gorm.DB) {
		if tx.Statement.Table == "threads" && failed.CompareAndSwap(false, true) {
			_ = tx.AddError(blocked)
		}
	}); err != nil {
		t.Fatal(err)
	}
	deliver := func() error {
		return s.CommitSteerDelivery(&Event{ThreadID: th.ID, TurnID: turn.ID, Kind: "steer", Text: item.Text}, Message{Role: "user", Content: item.Text}, nil, item)
	}
	if err := deliver(); !errors.Is(err, blocked) {
		t.Fatalf("mode failure masked: %v", err)
	}
	if row, err := s.GetFollowup(th.ID, item.ID); err != nil || row.Seq != item.Seq {
		t.Fatalf("claim was not rolled back: %+v %v", row, err)
	}
	if err := deliver(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetFollowup(th.ID, item.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("successful retry left the row: %v", err)
	}
}
