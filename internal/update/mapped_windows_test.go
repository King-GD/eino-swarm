package update

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// A reader with FILE_SHARE_DELETE is not a running executable. Keep a real
// image mapped throughout replacement and launch-refusal rollback on NTFS.
func TestWindowsReplacementWhileTheOriginalImageIsMapped(t *testing.T) {
	const child = "ZWAI_TEST_MAPPED_WINDOWS_INSTALL"
	if os.Getenv(child) == "1" {
		fmt.Println("mapped")
		if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
			t.Fatal(err)
		}
		return
	}
	f := newWindowsFixture(t, runtime.GOARCH)
	_, job := f.installJob(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.exe, bin, 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, f.exe, "-test.run=^"+t.Name()+"$")
	cmd.Env = append(os.Environ(), child+"=1")
	cmd.Stderr = os.Stderr
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = input.Close()
		if err := cmd.Wait(); err != nil {
			t.Errorf("mapped child exit: %v", err)
		}
	}()
	if line, err := bufio.NewReader(output).ReadString('\n'); err != nil || line != "mapped\n" {
		t.Fatalf("child readiness: %q %v", line, err)
	}
	w := &windowsHost{exe: f.exe, service: f.service, ready: f.ready.Load, running: windowsBuildAt(f.exe, "1.2.3")}
	staged := filepath.Join(filepath.Dir(f.exe), "candidate.exe")
	if err := os.WriteFile(staged, f.next, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(staged, f.exe); err == nil {
		t.Fatal("legacy rename unexpectedly replaced the running image")
	}
	rejected := errors.New("launch declined")
	f.service.Open = func(path string) error {
		if !matchesWindowsFile(path, windowsBuildAt(path, "1.2.4")) {
			t.Fatal("protected published image is unavailable")
		}
		checkWindowsBytes(t, w.backup(firstHostOperation), bin)
		return rejected
	}
	if err := w.replace(ctx, job, protectStagedWindowsFixture(t, staged, f.next)); !errors.Is(err, rejected) {
		t.Fatalf("did not reach launch with the original mapped: %v", err)
	}
	if !w.eligible() {
		t.Fatal("rollback lost the original file identity")
	}
	checkWindowsBytes(t, f.exe, bin)
	if _, err := os.Stat(w.backup(firstHostOperation)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("backup after rollback: %v", err)
	}
	if err := os.WriteFile(staged, f.next, 0700); err != nil {
		t.Fatal(err)
	}
	f.service.Open = func(string) error { return nil }
	next := windowsBuildAt(staged, "1.2.4")
	if err := w.replace(ctx, job, protectStagedWindowsFixture(t, staged, f.next)); err != nil {
		t.Fatal(err)
	}
	if !matchesWindowsFile(w.exe, next) || !matchesWindowsFile(w.backup(firstHostOperation), w.running) || w.eligible() {
		t.Fatal("replacement lost the mapped original or the new file")
	}
	checkWindowsBytes(t, f.exe, f.next)
}
