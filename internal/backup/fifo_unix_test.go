//go:build unix

package backup

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// A rollback snapshot has to preserve every live entry. It cannot use the
// exporter's omission policy, even for a pipe with no reader or writer.
func TestRollbackAndBackupRootsRejectNamedPipes(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "pipe")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := copyTree(fifo, filepath.Join(t.TempDir(), "copy")); !errors.Is(err, ErrInvalid) {
		t.Fatalf("fifo copy: %v", err)
	}
	parent, leaf := filepath.Dir(dir), filepath.Base(dir)
	if _, err := snapshotPaths(parent, []string{leaf}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("fifo snapshot: %v", err)
	}
	if _, err := collectTree(t.Context(), dir, "pipe", nil, nil, nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("fifo as root: %v", err)
	}
}

func TestBackupOmitsOnlySpecialEntries(t *testing.T) {
	src := seed(t)
	dir := src.cfg.ProjectWorkspaceDir(src.project.ID)
	fifo := filepath.Join(dir, "channel")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("channel", filepath.Join(dir, "alias")); err != nil {
		t.Fatal(err)
	}
	// Keep the socket name below the Unix sockaddr limit on macOS.
	t.Chdir(dir)
	socket, err := net.Listen("unix", "control")
	if err != nil {
		t.Fatal(err)
	}
	defer socket.Close()
	writeText(t, "payload", "ordinary bytes")
	if err := syscall.Mkfifo(filepath.Join(src.cfg.WorkspaceDir(src.thread.ID), "excluded"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []Kind{KindFull, KindProject} {
		t.Run(string(kind), func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "copy"+Extension)
			opt := Options{DataDir: src.dir, Output: out, Kind: kind, OmitThreads: []OmittedThread{{ID: src.thread.ID}}}
			if kind == KindProject {
				opt.ProjectID = src.project.ID
			}
			m, err := Create(t.Context(), opt)
			if err != nil {
				t.Fatal(err)
			}
			if m.SkippedSymlinks != 1 || !archiveHas(t, out, `"skipped_special_files": 2`) {
				t.Fatal("special file count missing or mixed with symlinks or omitted conversations")
			}
			dest := t.TempDir()
			if _, err := Restore(t.Context(), RestoreOptions{DataDir: dest, Path: out, Confirm: true, Replace: kind == KindFull}); err != nil {
				t.Fatal(err)
			}
			restored := filepath.Join(dest, "projects", src.project.ID, "workspace")
			if got := readText(t, filepath.Join(restored, "payload")); got != "ordinary bytes" {
				t.Fatalf("restored body %q", got)
			}
			for _, name := range []string{"channel", "alias", "control"} {
				if _, err := os.Lstat(filepath.Join(restored, name)); !os.IsNotExist(err) {
					t.Fatalf("restored %s: %v", name, err)
				}
				if _, err := os.Lstat(filepath.Join(dir, name)); err != nil {
					t.Fatalf("source %s: %v", name, err)
				}
			}
		})
	}
}

func TestBackupRefusesAFileReplacedByAPipeBetweenWalkAndWrite(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "workspaces", "file")
	writeText(t, input, "original")
	items, err := collectTree(t.Context(), dir, "workspaces", nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(input); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(input, 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "previous"+Extension)
	writeText(t, out, "last good backup")
	if _, err := writeArchive(t.Context(), out, items, Manifest{Kind: KindFull}, false); !errors.Is(err, ErrInvalid) {
		t.Fatalf("late pipe: %v", err)
	}
	if readText(t, out) != "last good backup" {
		t.Fatal("overwrote the previous backup")
	}
}

func TestUnreadableWorkspaceFileNeedsOptIn(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read mode 000")
	}
	src := seed(t)
	name := filepath.Join(src.cfg.ProjectWorkspaceDir(src.project.ID), "restricted")
	writeText(t, name, "private bytes")
	if err := os.Chmod(name, 0); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "out"+Extension)
	for _, kind := range []Kind{KindFull, KindProject} {
		opt := Options{DataDir: src.dir, Kind: kind, ProjectID: src.project.ID, Output: out}
		writeText(t, out, "previous")
		if _, err := Create(t.Context(), opt); err == nil || readText(t, out) != "previous" {
			t.Fatalf("%s missing refusal: %v", kind, err)
		}
		opt.SkipUnreadable = true
		m, err := Create(t.Context(), opt)
		if err != nil {
			t.Fatal(err)
		}
		rel := filepath.ToSlash(filepath.Join("projects", src.project.ID, "workspace", "restricted"))
		if len(m.SkippedUnreadable) != 1 || m.SkippedUnreadable[0] != rel || m.SkippedSpecialFiles != 0 {
			t.Fatalf("omissions: %v", m.SkippedUnreadable)
		}
		if _, ok := m.SHA256[filesPrefix+rel]; ok {
			t.Fatal("archived an empty placeholder")
		}
		report, err := Preview(t.Context(), t.TempDir(), nil, out)
		if err != nil || len(report.Manifest.SkippedUnreadable) != 1 || report.Manifest.SkippedUnreadable[0] != rel {
			t.Fatalf("preview: %v %v", report.Manifest.SkippedUnreadable, err)
		}
	}
	protected := filepath.Join(src.cfg.ProjectMemoryDir(src.project.ID), "MEMORY.md")
	if err := os.Chmod(protected, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := Create(t.Context(), Options{DataDir: src.dir, Kind: KindFull, Output: out, SkipUnreadable: true}); err == nil {
		t.Fatal("skipped a memory file")
	}
	if info, err := os.Stat(name); err != nil || info.Mode().Perm() != 0 {
		t.Fatal("changed file permissions")
	}
}
