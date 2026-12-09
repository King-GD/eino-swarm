package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/memory"
	"gorm.io/gorm"
)

func TestNoteRetentionAppliesLiveOptIn(t *testing.T) {
	e := newTestEngine(t)
	e.now = func() time.Time { return time.Now().AddDate(0, 0, 3) }
	active := retentionProject(t, e, "Enabled project", true)
	disabled := retentionProject(t, e, "Disabled project", false)
	if _, err := active.Overwrite("Human-maintained decision."); err != nil {
		t.Fatal(err)
	}
	addRetentionNote(t, active, "Inactive generated decision.")
	addRetentionNote(t, disabled, "Inactive generated decision.")
	addRetentionNote(t, e.LibraryMemory(), "Global memory fixture.")
	used := addRetentionNote(t, active, "Previously used generated decision.")
	if err := active.ActivateNotes([]memory.NoteRecord{used}); err != nil {
		t.Fatal(err)
	}

	e.archiveInactiveProjectNotes(t.Context(), e.clock())
	assertRetentionNotes(t, active, "Human-maintained decision.", "Inactive generated decision.", used.Text)

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.runNoteRetention(ctx, nil)
	}()
	t.Cleanup(func() { cancel(); <-done })
	if err := e.UpdateConfig(func(c *config.Config) error {
		c.Memory.AutoPruneNotes = true
		c.Memory.NotePruneInactiveDays = 2
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	awaitRetentionNotes(t, active, "Human-maintained decision.", used.Text)
	assertRetentionNotes(t, disabled, "Inactive generated decision.")
	assertRetentionNotes(t, e.LibraryMemory(), "Global memory fixture.")
}

func TestNoteRetentionArchivesOnStartupAndPeriodicChecks(t *testing.T) {
	e := newTestEngine(t)
	e.now = func() time.Time { return time.Now().AddDate(0, 0, 3) }
	e.cfg.Memory.AutoPruneNotes = true
	e.cfg.Memory.NotePruneInactiveDays = 2
	active := retentionProject(t, e, "Project", true)
	addRetentionNote(t, active, "Inactive at startup.")
	ctx, cancel := context.WithCancel(t.Context())
	ticks, done := make(chan time.Time, 1), make(chan struct{})
	go func() {
		defer close(done)
		e.runNoteRetention(ctx, ticks)
	}()
	t.Cleanup(func() { cancel(); <-done })
	awaitRetentionNotes(t, active)

	addRetentionNote(t, active, "Inactive at the next check.")
	assertRetentionNotes(t, active, "Inactive at the next check.")
	ticks <- e.clock()
	awaitRetentionNotes(t, active)
	receipts, err := os.ReadDir(filepath.Join(active.Dir(), memory.NoteArchiveDir))
	if err != nil || len(receipts) != 2 {
		t.Fatalf("periodic archive receipts=%v err=%v", receipts, err)
	}

	cancel()
	<-done
	addRetentionNote(t, active, "Created after the worker stopped.")
	ticks <- e.clock()
	assertRetentionNotes(t, active, "Created after the worker stopped.")
}

func TestNoteRetentionRechecksProjectAndRecoversFromArchiveFailure(t *testing.T) {
	e := newTestEngine(t)
	e.cfg.Memory.AutoPruneNotes = true
	now := time.Now().AddDate(0, 0, 100)
	project, err := e.CreateProject("Project", "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	mem := e.ProjectMemory(project.ID)
	addRetentionNote(t, mem, "An inactive generated note.")
	archive := filepath.Join(mem.Dir(), memory.NoteArchiveDir)
	if err := os.WriteFile(archive, []byte("blocks archive creation"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.archiveInactiveProjectNotesFor(t.Context(), project.ID, now)
	assertRetentionNotes(t, mem, "An inactive generated note.")
	if err := os.Remove(archive); err != nil {
		t.Fatal(err)
	}

	// A catalog selected earlier must still belong to an enabled project
	// when the write actually starts. Foreground ownership wins contention.
	e.workspaceMu.Lock()
	e.archiveInactiveProjectNotesFor(t.Context(), project.ID, now)
	e.workspaceMu.Unlock()
	e.configUpdateMu.Lock()
	e.archiveInactiveProjectNotesFor(t.Context(), project.ID, now)
	e.configUpdateMu.Unlock()
	enabled := false
	if _, err := e.UpdateProject(project.ID, nil, nil, nil, &enabled); err != nil {
		t.Fatal(err)
	}
	e.archiveInactiveProjectNotesFor(t.Context(), project.ID, now)
	assertRetentionNotes(t, mem, "An inactive generated note.")

	enabled = true
	if _, err := e.UpdateProject(project.ID, nil, nil, nil, &enabled); err != nil {
		t.Fatal(err)
	}
	e.archiveInactiveProjectNotesFor(t.Context(), project.ID, now)
	assertRetentionNotes(t, mem)
	if err := e.DeleteProject(project.ID); err != nil {
		t.Fatal(err)
	}
	e.archiveInactiveProjectNotesFor(t.Context(), project.ID, now)
	if _, err := os.Stat(mem.Dir()); !os.IsNotExist(err) {
		t.Fatalf("retention recreated a deleted project: %v", err)
	}
}

func TestNoteRetentionKeepsNotesOnCatalogReadFailureAndCancellation(t *testing.T) {
	e := newTestEngineAt(t, t.TempDir())
	e.cfg.Memory.AutoPruneNotes = true
	now := time.Now().AddDate(0, 0, 100)
	project, err := e.CreateProject("Project", "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	mem := e.ProjectMemory(project.ID)
	addRetentionNote(t, mem, "An inactive generated note.")
	const note = "An inactive generated note."

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	mode := "fail"
	query := e.Store().DB().Callback().Query()
	// This private fixture has no asynchronous queries. Keep the callbacks
	// installed until its store closes so a failed read cannot be retried by
	// a different actor after the fault has been removed.
	if err := query.Before("gorm:query").Register("note_retention_read_failure", func(db *gorm.DB) {
		if db.Statement.Table == "projects" && mode == "fail" {
			_ = db.AddError(errors.New("project catalog unavailable"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := query.After("gorm:query").Register("note_retention_list_cancel", func(db *gorm.DB) {
		if db.Statement.Table == "projects" && mode == "cancel" {
			cancel()
		}
	}); err != nil {
		t.Fatal(err)
	}

	e.archiveInactiveProjectNotes(ctx, now)
	e.archiveInactiveProjectNotesFor(ctx, project.ID, now)
	assertRetentionNotes(t, mem, note)
	mode = "cancel"
	e.archiveInactiveProjectNotes(ctx, now)
	if ctx.Err() == nil {
		t.Fatal("project selection did not cancel the sweep")
	}
	e.RunNoteRetention(ctx)
	assertRetentionNotes(t, mem, note)
	mode = "healthy"
	e.archiveInactiveProjectNotes(t.Context(), now)
	assertRetentionNotes(t, mem)
}

func TestNoteRetentionYieldsDuringRecoveryAndBackup(t *testing.T) {
	e := newTestEngine(t)
	mem := retentionProject(t, e, "Project", true)
	addRetentionNote(t, mem, "An inactive generated note.")
	e.cfg.Memory.AutoPruneNotes = true
	now := time.Now().AddDate(0, 0, 100)
	ctx := t.Context()
	e.BeginRestore()
	e.archiveInactiveProjectNotes(ctx, now)
	assertRetentionNotes(t, mem, "An inactive generated note.")
	e.FinishRestore()

	release, _, err := e.holdBackup(false)
	if err != nil {
		t.Fatal(err)
	}
	e.archiveInactiveProjectNotes(ctx, now)
	assertRetentionNotes(t, mem, "An inactive generated note.")
	release()

	e.archiveInactiveProjectNotes(ctx, now)
	assertRetentionNotes(t, mem)
}

func retentionProject(t *testing.T, e *Engine, name string, enabled bool) *memory.Store {
	t.Helper()
	project, err := e.CreateProject(name, "", "", enabled)
	if err != nil {
		t.Fatal(err)
	}
	return e.ProjectMemory(project.ID)
}

func addRetentionNote(t *testing.T, mem *memory.Store, content string) memory.NoteRecord {
	t.Helper()
	snap, added, err := mem.Add(content)
	if err != nil || !added {
		t.Fatalf("add generated note, added=%v err=%v", added, err)
	}
	return snap.Records[len(snap.Records)-1]
}

func assertRetentionNotes(t *testing.T, mem *memory.Store, want ...string) {
	t.Helper()
	snap, err := mem.Read()
	if err != nil || !slices.Equal(snap.Entries, want) {
		t.Fatalf("active notes=%q err=%v, want %q", snap.Entries, err, want)
	}
}

func awaitRetentionNotes(t *testing.T, mem *memory.Store, want ...string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		snap, err := mem.Read()
		if err == nil && slices.Equal(snap.Entries, want) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	assertRetentionNotes(t, mem, want...)
}
