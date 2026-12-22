package atomicfile

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestProtectedFileReplacement(t *testing.T) {
	dir := t.TempDir()
	source, target := filepath.Join(dir, "staged"), filepath.Join(dir, "installed")
	if _, err := OpenProtected(source); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("opening missing file: %v", err)
	}
	staged, err := CreateProtected(source)
	if err != nil {
		t.Fatal(err)
	}
	defer staged.Close()
	if _, err := staged.WriteString("new"); err != nil {
		t.Fatal(err)
	}
	if err := staged.Close(); err != nil {
		t.Fatal(err)
	}
	if duplicate, err := CreateProtected(source); !errors.Is(err, os.ErrExist) {
		if duplicate != nil {
			duplicate.Close()
		}
		t.Fatalf("creating over existing staging file: %v", err)
	}
	held, err := OpenProtected(source)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	info, err := held.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	old, err := Open(target)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	if err := ReplaceHandle(held, target); err != nil {
		t.Fatal(err)
	}
	if got, err := io.ReadAll(old); err != nil || string(got) != "old" {
		t.Fatalf("old reader: %q, %v", got, err)
	}
	if got, err := ReadFile(target); err != nil || string(got) != "new" {
		t.Fatalf("new reader: %q, %v", got, err)
	}
	published, err := os.Stat(target)
	if err != nil || !os.SameFile(info, published) {
		t.Fatalf("replacement did not publish the held file: %v", err)
	}
}
