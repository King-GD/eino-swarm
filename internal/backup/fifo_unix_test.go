//go:build unix

package backup

import (
	"errors"
	"path/filepath"
	"syscall"
	"testing"
)

// A FIFO has no file body to archive. Opening it for an ordinary copy can
// block forever waiting for a writer. Keep these Unix fixtures independent
// of the portable Windows archive checks.
func TestBackupRejectsNamedPipes(t *testing.T) {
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
	if _, err := collectTree(t.Context(), parent, leaf, nil, nil, nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("fifo in a tree: %v", err)
	}
}
