package store

import (
	"context"
	"errors"
	"testing"
)

func TestProjectInstructionCannotBypassApproval(t *testing.T) {
	s := openTestStore(t)
	p := &Project{Name: "P", SystemPrompt: "original"}
	if err := s.CreateProject(p); err != nil {
		t.Fatal(err)
	}
	th := &Thread{ProjectID: p.ID}
	if err := s.CreateThread(th); err != nil {
		t.Fatal(err)
	}
	turn := &Turn{ThreadID: th.ID, ProjectID: p.ID}
	if err := s.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	if err := s.ProposeProjectInstruction(context.Background(), p, turn.ID, "different"); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetProject(p.ID)
	if err != nil || got.SystemPrompt != p.SystemPrompt {
		t.Errorf("agent changed active instruction without review: %+v %v", got, err)
	}
	if err := s.db.Exec("UPDATE projects SET system_prompt=? WHERE id=? AND system_prompt=?", "raw", p.ID, got.SystemPrompt).Error; err == nil || errors.Is(err, ErrNotFound) {
		t.Error("unversioned raw SQL update succeeded")
	}
}

func TestProjectInstructionVersionsAndDecisionIsolation(t *testing.T) {
	path := t.TempDir() + "/review.db"
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	p := &Project{Name: "One", SystemPrompt: "original"}
	if err = s.CreateProject(p); err != nil {
		t.Fatal(err)
	}
	th := &Thread{ProjectID: p.ID}
	if err = s.CreateThread(th); err != nil {
		t.Fatal(err)
	}
	turn := &Turn{ThreadID: th.ID, ProjectID: p.ID}
	if err = s.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	propose := func(text string) error { return s.ProposeProjectInstruction(t.Context(), p, turn.ID, text) }
	if !errors.Is(propose("original"), ErrProjectDescriptionConflict) {
		t.Fatal("redundant proposal")
	}
	if err = propose("pending"); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	get := func(text string, rev int64) *Project {
		t.Helper()
		v, err := s.GetProject(p.ID)
		if err != nil || v.SystemPrompt != text || v.InstructionRevision != rev {
			t.Fatalf("project %+v %v", v, err)
		}
		return v
	}
	got := get("original", 0)
	if got.InstructionProposal == nil || got.InstructionProposal.Text != "pending" {
		t.Fatal("lost proposal")
	}
	id := got.InstructionProposal.ID
	zero, one := int64(0), int64(1)
	approve := InstructionDecision{Action: "approve", Revision: &zero, ProposalID: id}
	for _, d := range []InstructionDecision{
		{Action: "approve", ProposalID: id}, {Action: "approve", Revision: &one, ProposalID: id},
		{Action: "approve", Revision: &zero, ProposalID: "wrong"}, {Action: "restore", Revision: &zero, Restore: &zero},
		{Action: "unknown", Revision: &zero}, {Action: "approve", Revision: &zero, ProposalID: id, Restore: &zero},
	} {
		if !errors.Is(s.DecideProjectInstruction(p.ID, d), ErrProjectDescriptionConflict) {
			t.Fatalf("accepted %+v", d)
		}
	}
	if _, err = s.ProjectInstructionVersion(p.ID, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("phantom archive %v", err)
	}
	if err = s.db.Exec("CREATE TRIGGER refuse_instruction BEFORE UPDATE OF system_prompt ON projects BEGIN SELECT RAISE(ABORT,'refused'); END").Error; err != nil {
		t.Fatal(err)
	}
	if s.DecideProjectInstruction(p.ID, approve) == nil {
		t.Fatal("write fault ignored")
	}
	if _, err = s.ProjectInstructionVersion(p.ID, 0); !errors.Is(err, ErrNotFound) || get("original", 0).InstructionProposal == nil {
		t.Fatal("partial commit")
	}
	if err = s.db.Exec("DROP TRIGGER refuse_instruction").Error; err != nil {
		t.Fatal(err)
	}
	responses := make(chan error, 2)
	for range 2 {
		go func() { responses <- s.DecideProjectInstruction(p.ID, approve) }()
	}
	a, b := <-responses, <-responses
	if (a == nil) == (b == nil) || !errors.Is(errors.Join(a, b), ErrProjectDescriptionConflict) {
		t.Fatalf("duplicate decisions %v, %v", a, b)
	}
	if get("pending", 1).InstructionProposal != nil {
		t.Fatal("proposal not consumed")
	}
	if err = s.DecideProjectInstruction(p.ID, InstructionDecision{Action: "restore", Revision: &one, Restore: &zero}); err != nil {
		t.Fatal(err)
	}
	current := get("original", 2)
	if !errors.Is(propose("stale"), ErrProjectDescriptionConflict) {
		t.Fatal("accepted snapshot after ABA")
	}
	if err = s.ProposeProjectInstruction(t.Context(), current, turn.ID, "draft"); err != nil {
		t.Fatal(err)
	}
	if err = s.UpdateProject(p.ID, map[string]any{"system_prompt": "manual", "instruction_revision": int64(2)}); err != nil {
		t.Fatal(err)
	}
	if get("manual", 3).InstructionProposal != nil {
		t.Fatal("stale proposal survived")
	}
	if err = s.UpdateProject(p.ID, map[string]any{"system_prompt": "manual"}); err != nil {
		t.Fatal(err)
	}
	get("manual", 3)
	for i, want := range []string{"original", "pending", "original"} {
		v, err := s.ProjectInstructionVersion(p.ID, int64(i))
		if err != nil || v.Text != want || v.ArchivedAt.IsZero() {
			t.Fatalf("archive %+v %v", v, err)
		}
	}
	if err = s.DeleteProject(p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ProjectInstructionVersion(p.ID, 1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("orphan archive %v", err)
	}
}

func TestProjectInstructionArchiveFailureAndUpgrade(t *testing.T) {
	path := t.TempDir() + "/upgrade.db"
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	p := &Project{Name: "One", SystemPrompt: "current"}
	if err = s.CreateProject(p); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		"DROP TRIGGER project_instruction_guard", "DROP TABLE instruction_versions",
		"ALTER TABLE projects DROP COLUMN instruction_revision", "ALTER TABLE projects DROP COLUMN instruction_proposal",
		"CREATE TRIGGER project_instruction_guard BEFORE UPDATE OF system_prompt ON projects WHEN OLD.id='" + p.ID + "' AND NEW.system_prompt IS NOT OLD.system_prompt BEGIN SELECT RAISE(ABORT,'legacy'); END",
	} {
		if err = s.db.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err = s.db.Exec("UPDATE projects SET system_prompt='different' WHERE id=?", p.ID).Error; err == nil {
		t.Fatal("temporary guard did not protect the active instruction")
	}
	if err = s.db.Exec("UPDATE projects SET updated_at=CURRENT_TIMESTAMP WHERE id=?", p.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	update := func(id string, rev int64) error {
		return s.UpdateProject(id, map[string]any{"system_prompt": "after", "instruction_revision": rev})
	}
	if !errors.Is(update("missing", 0), ErrNotFound) || !errors.Is(update(p.ID, 1), ErrProjectDescriptionConflict) {
		t.Fatal("bad snapshot admitted")
	}
	if err = update(p.ID, 0); err != nil {
		t.Fatal(err)
	}
	v, err := s.ProjectInstructionVersion(p.ID, 0)
	if err != nil || v.Text != "current" {
		t.Fatalf("missing legacy text %+v %v", v, err)
	}
	if err = s.db.Exec("CREATE TRIGGER refuse_archive BEFORE INSERT ON instruction_versions BEGIN SELECT RAISE(ABORT,'archive unavailable'); END").Error; err != nil {
		t.Fatal(err)
	}
	if err = s.UpdateProject(p.ID, map[string]any{"system_prompt": "new", "name": "other"}); err == nil {
		t.Fatal("saved without archive")
	}
	got, err := s.GetProject(p.ID)
	if err != nil || got.SystemPrompt != "after" || got.Name != p.Name {
		t.Fatalf("partial update %+v %v", got, err)
	}
}

func TestProjectInstructionGuardInstallFailure(t *testing.T) {
	s := openTestStore(t)
	if err := s.db.Exec("PRAGMA query_only=ON").Error; err != nil {
		t.Fatal(err)
	}
	if err := installInstructionGuard(s.db); err == nil {
		t.Error("guard installation silently skipped on read-only database")
	}
	if err := s.db.Exec("PRAGMA query_only=OFF").Error; err != nil {
		t.Fatal(err)
	}
}
