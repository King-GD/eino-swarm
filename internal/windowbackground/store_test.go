package windowbackground

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWindowBackgroundRoundTripAndValidation(t *testing.T) {
	dir := t.TempDir()
	if _, ok := Load(""); ok {
		t.Fatal("empty dataDir must not report a saved background")
	}
	if _, ok := Load(dir); ok {
		t.Fatal("missing background file must not report saved")
	}
	want := RGB{16, 30, 45}
	if err := Save(dir, want); err != nil {
		t.Fatalf("save: %v", err)
	}
	got, ok := Load(dir)
	if !ok || got != want {
		t.Fatalf("load = (%v, %v), want (%v, true)", got, ok, want)
	}
	// Saving the same value again is a no-op.
	path := filepath.Join(dir, FileName)
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := Save(dir, want); err != nil {
		t.Fatalf("idempotent save failed: %v", err)
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) {
		t.Fatal("unchanged colour rewrote window-bg.json")
	}
	if err := Save("", want); err != nil {
		t.Fatalf("empty dataDir save should no-op: %v", err)
	}
}

func TestWindowBackgroundRejectsCorruptAndSymlinkFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, FileName)
	for _, bad := range []string{
		`{`,
		`{"rgb":[1,2]}`,
		`{"rgb":[1,2,256]}`,
		`{"rgb":[-1,2,3]}`,
		`{"rgb":[null,2,3]}`,
	} {
		if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, ok := Load(dir); ok {
			t.Fatalf("accepted corrupt record %s", bad)
		}
	}
	target := filepath.Join(dir, "target.json")
	if err := os.WriteFile(target, []byte(`{"rgb":[1,2,3]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(path)
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if _, ok := Load(dir); ok {
		t.Fatal("symlinked window-bg.json must be rejected")
	}
	if err := Save(dir, RGB{9, 9, 9}); err == nil {
		t.Fatal("save must refuse symlinked window-bg.json")
	}
}

func TestWindowBackgroundStorageFailuresLeaveNoPartialRecord(t *testing.T) {
	dir := t.TempDir()
	blockedDir := filepath.Join(dir, "not-a-directory")
	if err := os.WriteFile(blockedDir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Save(blockedDir, RGB{1, 2, 3}); err == nil {
		t.Fatal("save succeeded with a file as its data directory")
	}

	path := filepath.Join(dir, FileName)
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := Save(dir, RGB{4, 5, 6}); err == nil {
		t.Fatal("save replaced an unrelated directory")
	}
	matches, err := filepath.Glob(filepath.Join(dir, ".window-bg-*.tmp"))
	if err != nil || len(matches) != 0 {
		t.Fatalf("failed write left temporary files: %v (%v)", matches, err)
	}
}
