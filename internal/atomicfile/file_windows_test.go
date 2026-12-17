//go:build windows

package atomicfile

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWindowsReaderPreservesFileErrors(t *testing.T) {
	for _, path := range []string{filepath.Join(t.TempDir(), "missing"), "invalid\x00path"} {
		_, err := Open(path)
		var pathErr *os.PathError
		if !errors.As(err, &pathErr) {
			t.Fatalf("opening %q returned %v, want the original file error", path, err)
		}
	}
}

func TestWindowsReplacementRetainsTheOldRecordOnError(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	source := filepath.Join(dir, "source")
	if err := os.WriteFile(source, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(target)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, tc := range []struct{ source, target string }{
		{"invalid\x00path", target}, {source, "invalid\x00path"},
		{filepath.Join(dir, "missing"), target}, {source, target},
	} {
		err := Replace(tc.source, tc.target)
		var linkErr *os.LinkError
		if !errors.As(err, &linkErr) {
			t.Fatalf("replacement %q -> %q: %v", tc.source, tc.target, err)
		}
		body, err := os.ReadFile(target)
		if err != nil || string(body) != "old" {
			t.Fatalf("failed replacement changed old record: %q, %v", body, err)
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(source); err != nil {
		t.Fatalf("replacement leaked source handle: %v", err)
	}
}

func TestWindowsPathsKeepLongAndNetworkIdentities(t *testing.T) {
	for _, tc := range []struct{ path, want string }{
		{`C:\lease\engine.json`, `\\?\C:\lease\engine.json`},
		{`\\server\share\engine.json`, `\\?\UNC\server\share\engine.json`},
		{`\\?\C:\lease\engine.json`, `\\?\C:\lease\engine.json`},
		{`\\.\C:\lease\engine.json`, `\\.\C:\lease\engine.json`},
	} {
		got, err := recordPath(tc.path)
		if err != nil || windows.UTF16PtrToString(got) != tc.want {
			t.Fatalf("path %q => %v, %v", tc.path, got, err)
		}
	}
}
