//go:build unix

package atomicfile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUnixReplaceHandleRefusesChangedStagingName(t *testing.T) {
	dir := t.TempDir()
	source, target := filepath.Join(dir, "staged"), filepath.Join(dir, "installed")
	for path, body := range map[string]string{source: "new", target: "old"} {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	held, err := OpenProtected(source)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if err := os.Rename(source, source+".moved"); err != nil {
		t.Fatal(err)
	}
	if err := ReplaceHandle(held, target); err == nil {
		t.Fatal("replacement accepted a missing staging name")
	}
	if err := os.WriteFile(source, []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := ReplaceHandle(held, target); err == nil {
		t.Fatal("replacement accepted a different file at the staging name")
	}
	if err := held.Close(); err != nil {
		t.Fatal(err)
	}
	if err := ReplaceHandle(held, target); err == nil {
		t.Fatal("replacement accepted a closed handle")
	}
	if got, err := ReadFile(target); err != nil || string(got) != "old" {
		t.Fatalf("failed replacement changed the installed file: %q, %v", got, err)
	}
}
