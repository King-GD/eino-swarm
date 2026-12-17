package atomicfile

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestReaderKeepsTheCompleteBytes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "record")
	want := []byte(" {\"startup\":\"ready\"}\n")
	if err := os.WriteFile(path, want, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := ReadFile(path)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("read %q, want %q, err=%v", got, want, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatalf("reader retained its file handle: %v", err)
	}
	if _, err := ReadFile(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing lease error = %v", err)
	}
}

func TestReplacePreservesTheVersionAlreadyOpen(t *testing.T) {
	dir := t.TempDir()
	current, staged := filepath.Join(dir, "current"), filepath.Join(dir, "next")
	for file, body := range map[string]string{current: "before", staged: "after"} {
		if err := os.WriteFile(file, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	f, err := Open(current)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := Replace(staged, current); err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(f)
	if err != nil || string(got) != "before" {
		t.Fatalf("old reader %q, %v", got, err)
	}
	got, err = ReadFile(current)
	if err != nil || string(got) != "after" {
		t.Fatalf("new reader %q, %v", got, err)
	}
}

func TestSyncDirRetainsFailuresAndReleasesItsHandle(t *testing.T) {
	dir := t.TempDir()
	if err := SyncDir(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := SyncDir(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing directory: %v", err)
	}
	if err := SyncDir(dir + "\x00"); err == nil {
		t.Fatal("invalid directory was flushed")
	}
}
