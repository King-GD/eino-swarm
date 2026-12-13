package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestPeerProjectFilesKeepTheSelectedRootAndRejectLinkedManagedParents(t *testing.T) {
	eng := newTestEngine(t)
	if _, err := eng.OpenProjectFileRoot("missing"); err == nil {
		t.Fatal("missing project selected a directory")
	}
	sibling := filepath.Join(t.TempDir(), "folder")
	for _, name := range []string{sibling, sibling + " "} {
		if err := os.Mkdir(name, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(name, "marker"), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	selected, err := eng.CreateProject("Selected", "", sibling+" ", false)
	if err != nil {
		t.Fatal(err)
	}
	root, err := eng.OpenProjectFileRoot(selected.ID)
	if err != nil {
		t.Fatal(err)
	}
	data, err := root.ReadFile("marker")
	root.Close()
	if err != nil || string(data) != sibling+" " {
		t.Fatalf("wrong selected directory %q %v", data, err)
	}
	if err := os.RemoveAll(sibling + " "); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.OpenProjectFileRoot(selected.ID); err == nil {
		t.Fatal("missing selection fell back to the trimmed directory")
	}
	managed, err := eng.CreateProject("Managed", "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	root, err = eng.OpenProjectFileRoot(managed.ID)
	if err != nil {
		t.Fatal(err)
	}
	root.Close()
	dir := eng.ProjectWorkdir(managed)
	if err := os.Rename(dir, dir+".saved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(sibling, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.OpenProjectFileRoot(managed.ID); err == nil {
		t.Fatal("selected a substituted managed project folder")
	}
}

func TestProjectAgentsKeepSameNamedProcessAndResultFilesApart(t *testing.T) {
	e, _ := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, request scheduleCompletionRequest) {
		slot := (step - 1) / 3
		var path string
		switch (step - 1) % 3 {
		case 0:
			path = "notes.txt"
		case 1:
			path = "../results/report.txt"
		default:
			writeContextFlowReply(w, request.Stream, map[string]any{"content": "Delivered results/report.txt."}, "stop")
			return
		}
		value := fmt.Sprintf("task %d", slot)
		args, _ := json.Marshal(map[string]string{"file_path": path, "content": value})
		call := map[string]any{
			"index": 0, "id": fmt.Sprintf("task-write-%d", step), "type": "function",
			"function": map[string]any{"name": "write", "arguments": string(args)},
		}
		writeContextFlowReply(w, request.Stream, map[string]any{"tool_calls": []any{call}}, "tool_calls")
	})
	e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false
	e.cfg.Swarm.ComposerPredictions = false
	project, err := e.CreateProject("Shared project", "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	var threads []*store.Thread
	for slot := range 2 {
		thread, err := e.CreateThread(fmt.Sprintf("Task %d", slot), "", project.ID)
		if err != nil {
			t.Fatal(err)
		}
		threads = append(threads, thread)
		turn, err := e.StartTurn(thread.ID, "Produce separate working notes and a deliverable.")
		if err != nil {
			t.Fatal(err)
		}
		if waited := waitForTurn(t, e, turn.ID); waited.Status != store.TurnDone {
			t.Fatalf("turn did not finish: %+v", waited)
		}
		waitSettled(t, e, thread.ID)
	}
	for slot, thread := range threads {
		for _, path := range []string{"work/notes.txt", "results/report.txt"} {
			data, err := os.ReadFile(filepath.Join(e.TaskFileDir(thread.ID), filepath.FromSlash(path)))
			if err != nil || strings.TrimSpace(string(data)) != fmt.Sprintf("task %d", slot) {
				t.Fatalf("task %d %s: %q %v", slot, path, data, err)
			}
		}
		if dir, err := e.TerminalDir(thread.ID, ""); err != nil || dir != filepath.Join(e.TaskFileDir(thread.ID), config.TaskWork) {
			t.Fatalf("terminal did not follow task execution: %q %v", dir, err)
		}
	}
	if _, err := os.Stat(filepath.Join(e.ProjectWorkdir(project), "notes.txt")); !os.IsNotExist(err) {
		t.Fatalf("working notes escaped into the project root: %v", err)
	}
}

func TestTaskBindingSurvivesMoveWorkdirChangeAndOriginDeletion(t *testing.T) {
	e := newTestEngine(t)
	origin, err := e.CreateProject("Origin", "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	dest, err := e.CreateProject("Destination", "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	thread, err := e.CreateThread("Kept task", "", origin.ID)
	if err != nil {
		t.Fatal(err)
	}
	root := e.TaskFileDir(thread.ID)
	result := filepath.Join(root, "results", "kept.txt")
	if err := os.WriteFile(result, []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldView, err := e.FileWorkspace(thread.ID, FileScopeProject, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.MoveThread(thread.ID, dest.ID); err != nil {
		t.Fatal(err)
	}
	newRoot := t.TempDir()
	if _, err := e.UpdateProject(dest.ID, nil, nil, &newRoot, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := e.FileWorkspace(thread.ID, FileScopeProject, oldView.Root); !errors.Is(err, ErrFileRoot) {
		t.Fatalf("old project file root remained valid: %v", err)
	}
	if view, err := e.FileWorkspace(thread.ID, FileScopeProject, ""); err != nil || view.Path != newRoot {
		t.Fatalf("project view did not follow the edited project: %+v %v", view, err)
	}
	if err := e.DeleteProject(origin.ID); err != nil {
		t.Fatal(err)
	}
	if e.TaskFileDir(thread.ID) != root {
		t.Fatal("move changed the task directory")
	}
	if data, err := os.ReadFile(result); err != nil || string(data) != "kept" {
		t.Fatalf("deleting the origin lost an unrelated task result: %q %v", data, err)
	}
	if err := e.DeleteThread(thread.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("explicit deletion did not remove the managed task: %v", err)
	}
}

func TestNewProjectTasksRefuseMissingOrLinkedTaskContainer(t *testing.T) {
	e := newTestEngine(t)
	external := t.TempDir()
	project, err := e.CreateProject("External", "", external, false)
	if err != nil {
		t.Fatal(err)
	}
	container := filepath.Join(external, config.TaskDirectory)
	outside := t.TempDir()
	if err := os.Symlink(outside, container); err != nil {
		t.Skipf("symlinks not available: %v", err)
	}
	if _, err := e.CreateThread("Refused", "", project.ID); err == nil {
		t.Fatal("task creation must not follow a redirected container")
	}
	ids, err := e.Store().ListThreadIDsByProject(project.ID)
	if err != nil || len(ids) != 0 {
		t.Fatalf("refusal left a conversation behind: %v %v", ids, err)
	}
	if err := os.Remove(container); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(external); err != nil {
		t.Fatal(err)
	}
	if _, err := e.CreateThread("Still refused", "", project.ID); err == nil {
		t.Fatal("task creation must not recreate the vanished external root")
	}
}

func TestRedirectedManagedParentsCannotReceiveNewTasks(t *testing.T) {
	for _, scope := range []string{"standalone", "project", "project-parent"} {
		t.Run(scope, func(t *testing.T) {
			e := newTestEngine(t)
			base, projectID := e.cfg.WorkspacesDir(), ""
			if scope != "standalone" {
				project, err := e.CreateProject("Managed", "", "", false)
				if err != nil {
					t.Fatal(err)
				}
				projectID, base = project.ID, e.cfg.ProjectWorkspaceDir(project.ID)
				if scope == "project-parent" {
					base = e.cfg.ProjectsDir()
				}
			}
			outside := redirectManagedParent(t, base)
			if _, err := e.CreateThread("Refused", "", projectID); err == nil {
				t.Error("created a task whose own runtime would reject its binding")
			}
			if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
				t.Errorf("wrote through redirected parent: %v %v", entries, err)
			}
			if threads, err := e.Store().ListThreads(true, projectID); err != nil || len(threads) != 0 {
				t.Errorf("unexpected task records: %d %v", len(threads), err)
			}
		})
	}
}

func redirectManagedParent(t *testing.T, base string) string {
	t.Helper()
	if err := os.Rename(base, base+".original"); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, base); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	return outside
}

func TestDeletingProjectCannotRemoveFilesThroughReplacedProjectsParent(t *testing.T) {
	e := newTestEngine(t)
	project, err := e.CreateProject("Managed", "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	thread, err := e.CreateThread("Bound", "", project.ID)
	if err != nil {
		t.Fatal(err)
	}
	outside := redirectManagedParent(t, e.cfg.ProjectsDir())
	foreign := filepath.Join(outside, project.ID, "unrelated.txt")
	if err := os.MkdirAll(filepath.Join(filepath.Dir(foreign), filepath.Base(e.cfg.ProjectWorkspaceDir(project.ID))), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(foreign, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := e.FileWorkspace(thread.ID, FileScopeProject, ""); err == nil {
		t.Error("project view accepted a replaced parent")
	}
	if _, err := e.TerminalDir("", project.ID); err == nil {
		t.Error("project terminal accepted a replaced parent")
	}
	if err := e.DeleteProject(project.ID); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(foreign); err != nil || string(data) != "keep" {
		t.Fatalf("project cleanup crossed into unrelated files: %q %v", data, err)
	}
}

func TestLegacyManagedWorkspaceRefusesReplacementBeforeOpeningFilesOrTerminal(t *testing.T) {
	for _, scope := range []string{"standalone", "project"} {
		t.Run(scope, func(t *testing.T) {
			e := newTestEngine(t)
			thread := &store.Thread{Title: "Legacy"}
			if scope == "project" {
				project, err := e.CreateProject("Shared", "", "", false)
				if err != nil {
					t.Fatal(err)
				}
				thread.ProjectID = project.ID
			}
			if err := e.store.CreateThread(thread); err != nil {
				t.Fatal(err)
			}
			view, err := e.FileWorkspace(thread.ID, "", "")
			if err != nil || view.Isolated {
				t.Fatalf("legacy view: %+v %v", view, err)
			}
			redirectManagedParent(t, view.Path)
			if _, err := e.FileWorkspace(thread.ID, "", ""); err == nil {
				t.Error("legacy view followed link")
			}
			if _, err := e.TerminalDir(thread.ID, ""); err == nil {
				t.Error("legacy terminal followed link")
			}
		})
	}
}

func TestManagedDirectoryRejectsInvalidAnchorsAndUncreatableChildren(t *testing.T) {
	dir := t.TempDir()
	engine := &Engine{cfg: testEngineConfig(t, dir)}
	for _, path := range []string{dir, filepath.Dir(dir), filepath.Join(dir, strings.Repeat("x", 300))} {
		if err := engine.managedDirectory(path, true); err == nil {
			t.Errorf("unexpectedly created %q", path)
		}
	}
	if err := os.Rename(dir, filepath.Join(t.TempDir(), "moved")); err != nil {
		t.Fatal(err)
	}
	if err := engine.managedDirectory(engine.cfg.WorkspacesDir(), true); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("lost data root: %v", err)
	}
}

func TestLegacyProjectAttachmentStaysAtItsExistingRelativePath(t *testing.T) {
	e := newTestEngine(t)
	project, err := e.CreateProject("Legacy", "", t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	thread := &store.Thread{ProjectID: project.ID, Title: "Existing task"}
	if err := e.store.CreateThread(thread); err != nil {
		t.Fatal(err)
	}
	attachment, err := e.SaveUpload(thread.ID, "existing.txt", writeUpload("original bytes"))
	if err != nil {
		t.Fatal(err)
	}
	view, err := e.FileWorkspace(thread.ID, "", "")
	if err != nil || view.Isolated || !view.HasProject || view.Path != project.Workdir {
		t.Fatalf("legacy file view: %+v %v", view, err)
	}
	if attachment.RelPath != "uploads/existing.txt" || e.WorkspaceDir(thread.ID) != project.Workdir {
		t.Fatal("legacy attachment or tool base was moved")
	}
	if err := e.DeleteThread(thread.ID); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(project.Workdir, attachment.RelPath))
	if err != nil || string(data) != "original bytes" {
		t.Fatalf("legacy user files were removed: %q %v", data, err)
	}
}
