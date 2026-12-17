//go:build unix

package update

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Exercise the actual direct launcher with an argument-recording executable.
// The app and data directory can have spaces and shell metacharacters.
func TestPairedWindowsLauncherPassesTheOriginalProfileAsOneArgument(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "app with spaces.exe")
	args := filepath.Join(dir, "arguments")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$0.args\" && mv \"$0.args\" \"$TEST_ZWAI_ARGV\"\n"
	t.Setenv("TEST_ZWAI_ARGV", args)
	if err := os.WriteFile(exe, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	s := &Service{DataDir: filepath.Join(dir, "data & 'quotes' $name"), Mock: true}
	if err := s.openWindows(exe); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); ; {
		raw, err := os.ReadFile(args)
		if err == nil {
			if string(raw) != "desktop\n--data-dir\n"+s.DataDir+"\n--mock\n" {
				t.Fatalf("desktop launcher arguments: %q", raw)
			}
			return
		}
		if !os.IsNotExist(err) || time.Now().After(deadline) {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
