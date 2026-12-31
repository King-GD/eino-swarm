package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/atomicfile"
	"github.com/LubyRuffy/eino-swarm/internal/lease"
	"golang.org/x/sys/windows"
)

func privateEvent(t *testing.T) windows.Handle {
	t.Helper()
	h, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { windows.CloseHandle(h) })
	return h
}

func TestWindowsStopHelperGuards(t *testing.T) {
	dir, cmd, wait := oldDesktopEngine(t)
	pid := cmd.Process.Pid
	self := os.Getpid()
	pin, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(pin)
	ready, commit, abort := privateEvent(t), privateEvent(t), privateEvent(t)
	ids := [6]uint64{uint64(self), uint64(pid), uint64(pin), uint64(ready), uint64(commit), uint64(abort)}
	if runWindowsStopHelper(nil) == 0 {
		t.Fatal("accepted missing handles")
	}
	if runWindowsStopHelper([]string{"1", "2", "0", "0", "0", "0", dir}) == 0 {
		t.Fatal("accepted malformed handles")
	}
	if runWindowsStopHelper([]string{"-1", "2", "1", "1", "1", "1", dir}) == 0 {
		t.Fatal("accepted signed pid")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if matchesStopEngine(windows.CurrentProcess(), exe, dir) || !strings.EqualFold(stopImage(windows.CurrentProcess()), exe) {
		t.Fatalf("unexpected shell identity: %q %q", stopImage(windows.CurrentProcess()), exe)
	}
	if stopImage(0) != "" || matchesStopEngine(0, exe, dir) {
		t.Fatal("accepted invalid handle")
	}
	for _, tc := range []struct {
		field  int
		value  uint64
		status int
	}{
		{1, uint64(self), 3}, {2, 0, 7}, {2, uint64(ready), 10}, {3, uint64(pin), 11},
	} {
		other := ids
		other[tc.field] = tc.value
		if rc := serveStopRequest(other, dir); rc != tc.status {
			t.Fatalf("guard %v status %d", tc, rc)
		}
	}
	if rc := serveStopRequest(ids, dir+"-different"); rc != 10 {
		t.Fatalf("wrong data directory: %d", rc)
	}
	if r, _ := windows.WaitForSingleObject(ready, 0); r != uint32(windows.WAIT_TIMEOUT) {
		t.Fatal("incorrect holder became ready")
	}
	if err := windows.SetEvent(abort); err != nil {
		t.Fatal(err)
	}
	if err := windows.SetEvent(commit); err != nil {
		t.Fatal(err)
	}
	if rc := serveStopRequest(ids, dir); rc != 12 || !lease.Busy(dir) {
		t.Fatalf("abort did not win: %d", rc)
	}
	windows.ResetEvent(ready)
	windows.ResetEvent(abort)
	windows.ResetEvent(commit)
	done := make(chan int, 1)
	go func() {
		if windows.GetCurrentProcessToken().IsElevated() {
			args := []string{}
			for _, n := range ids {
				args = append(args, strconv.FormatUint(n, 10))
			}
			done <- runWindowsStopHelper(append(args, dir))
		} else {
			done <- serveStopRequest(ids, dir)
		}
	}()
	if r, err := windows.WaitForSingleObject(ready, 5000); err != nil || r != windows.WAIT_OBJECT_0 || !lease.Busy(dir) {
		t.Fatalf("ready %d %v", r, err)
	}
	if err := windows.SetEvent(commit); err != nil {
		t.Fatal(err)
	}
	select {
	case rc := <-done:
		if rc != 0 {
			t.Fatal(rc)
		}
	case <-time.After(7 * time.Second):
		t.Fatal("no confirmation")
	}
	if wait() == nil {
		t.Fatal("old process did not receive forced exit")
	}
}

func TestWindowsStopHelperCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	c := stopConsent{helper: privateEvent(t), ready: privateEvent(t)}
	if !errors.Is(c.await(ctx, true), context.Canceled) {
		t.Fatal("ignored cancellation")
	}
	windows.SetEvent(c.ready)
	if err := c.await(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	// Use an actual child with a rejected invocation for the exit receipt.
	cmd := exec.Command(os.Args[0], "_windows-stop-engine")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(cmd.Process.Pid))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	c.helper = h
	if err := cmd.Wait(); err == nil {
		t.Fatal("malformed helper succeeded")
	}
	if err := c.await(t.Context(), false); err == nil {
		t.Fatal("helper failure mistaken for exit receipt")
	}
	c.helper = 0
	if err := c.await(t.Context(), true); err == nil {
		t.Fatal("ignored invalid handle")
	}
	if err := samePublishedEngine(t.TempDir(), lease.Record{}); err == nil {
		t.Fatal("missing lease")
	}
}

func TestWindowsStopImageAfterReplacement(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	process := windows.CurrentProcess()
	if !originalImageName(process, filepath.Base(exe)) || originalImageName(process, "other.exe") || originalImageName(0, "other.exe") {
		t.Fatal("wrong kernel image name")
	}
	for _, image := range []string{"", exe, "D:\\$Extend\\$Deleted\\id", "C:\\other\\$Extend\\$Deleted\\id", "C:\\$Extend\\$Deleted\\other\\id"} {
		if displacedImage(image, "C:\\installed\\app.exe") {
			t.Fatalf("unexpected displaced image %q", image)
		}
	}
	if !displacedImage("C:\\$Extend\\$Deleted\\id", "C:\\installed\\app.exe") {
		t.Fatal("NTFS replacement")
	}
}

// A mapped Windows image can have a different kernel path after publication.
// Exercise the same hard-link and replacement operations as the updater.
func TestWindowsStopReplacedImage(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "engine data")
	exe := filepath.Join(root, "app.exe")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	in, err := os.Open(self)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := os.Create(exe)
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.Copy(out, in)
	if e := out.Close(); e != nil || err != nil {
		t.Fatal(err, e)
	}
	child := exec.Command(exe, "engine", "--data-dir", dir, "--mock")
	child.Env = append(os.Environ(), "ZWAI_ENGINE_RESTORE_HELPER=1", "GORACE=atexit_sleep_ms=0")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	defer child.Wait()
	defer child.Process.Kill()
	waitRestartCondition(t, 15*time.Second, "published", func() bool { r, e := lease.Discover(dir, true); return e == nil && r.PID == child.Process.Pid })
	pid := uint32(child.Process.Pid)
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	if err := os.Link(exe, exe+".previous"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe+".next", []byte("replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := atomicfile.Replace(exe+".next", exe); err != nil {
		t.Fatal(err)
	}
	if !matchesStopEngine(h, exe, dir) || matchesStopEngine(h, exe+"-other", dir) {
		t.Fatal("lost identity of replaced executable")
	}
	ids := [6]uint64{uint64(pid), uint64(os.Getpid())}
	if rc := serveStopRequest(ids, dir); rc != 6 {
		t.Fatalf("foreign launcher: %d", rc)
	}
	if err := restrictHolder(int(pid), "0x101000"); err != nil {
		t.Fatal(err)
	}
	if rc := serveStopRequest(ids, dir); rc != 5 {
		t.Fatalf("launcher denied: %d", rc)
	}
	ids = [6]uint64{uint64(os.Getpid()), uint64(pid), uint64(h), uint64(privateEvent(t)), uint64(privateEvent(t)), uint64(privateEvent(t))}
	if rc := serveStopRequest(ids, dir); rc != 8 {
		t.Fatalf("target denied: %d", rc)
	}
}

// Run under the isolated CI service token only. No elevation prompt is
// expected here. Interactive consent is covered separately on the desktop.
func TestWindowsStopReservedCheckpoint(t *testing.T) {
	if os.Getenv("ZWAI_TEST_WINDOWS_STOP_SERVICE") != "1" || !windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("requires isolated service session")
	}
	dir, cmd, _ := oldDesktopEngine(t)
	r, err := lease.Discover(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	pin, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(cmd.Process.Pid))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(pin)
	acked := false
	if err := consentToStop(t.Context(), dir, r, privateEvent(t), &acked); err == nil || acked || !lease.Busy(dir) {
		t.Fatalf("wrong original handle %v", err)
	}
	other := r
	other.StartedAt = r.StartedAt.Add(time.Second)
	if err := consentToStop(t.Context(), dir, other, pin, &acked); !errors.Is(err, errHolderChanged) || acked || !lease.Busy(dir) {
		t.Fatalf("changed holder %v", err)
	}
	legacy, err := requestEngineHandoff(t.Context(), r.URL)
	if err != nil || legacy {
		t.Fatal(legacy, err)
	}
	acked = true
	if err := consentToStop(t.Context(), dir, r, pin, &acked); err != nil || lease.Busy(dir) {
		t.Fatalf("previously checkpointed engine: %v", err)
	}
	if _, err := lease.Published(dir); !errors.Is(err, lease.ErrNotRunning) {
		t.Fatalf("stale lease after helper exit: %v", err)
	}
}

// With neither wait nor query access the launcher cannot prove identity.
// Refuse the action and still notice an independent exit via lease release.
func TestWindowsStopCannotPin(t *testing.T) {
	dir, child, _ := oldDesktopEngine(t)
	r, err := lease.Discover(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	w := restartWait{start: time.Now(), force: make(chan struct{})}
	result := make(chan error, 1)
	missing := t.TempDir()
	go func() { result <- w.run(ctx, missing, r) }()
	waitRestartCondition(t, 2*time.Second, "missing lease", func() bool { return restartPhase(w.phase.Load()) == needCheckpoint })
	cancel()
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := restrictHolder(child.Process.Pid, "0x20000"); err != nil {
		t.Fatal(err)
	}
	go func() { result <- w.run(t.Context(), dir, r) }()
	waitRestartCondition(t, 2*time.Second, "no process pin", func() bool { return restartPhase(w.phase.Load()) == consentUnavailable })
	if !lease.Busy(dir) {
		t.Fatal("unverified engine disappeared")
	}
	if err := child.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("missed lease release")
	}
	gone := lease.Record{PID: 0}
	if err := w.run(ctx, dir, gone); err != nil {
		t.Fatal(err)
	}
}

func TestWindowsStopConfirmedExitNeverClearsSuccessor(t *testing.T) {
	dir := t.TempDir()
	r := lease.Record{PID: os.Getpid(), StartedAt: time.Now().UTC(), URL: "http://localhost"}
	if err := lease.Publish(dir, r); err != nil {
		t.Fatal(err)
	}
	hold, err := lease.Acquire(dir)
	if err != nil {
		t.Fatal(err)
	}
	forgetConfirmedExit(dir, r)
	hold.Unlock()
	if err := samePublishedEngine(dir, r); err != nil {
		t.Fatal("removed a held record", err)
	}
	old := r
	old.StartedAt = old.StartedAt.Add(-time.Second)
	forgetConfirmedExit(dir, old)
	if err := samePublishedEngine(dir, r); err != nil || lease.Busy(dir) {
		t.Fatal("removed a changed identity or leaked the lock", err)
	}
	forgetConfirmedExit(dir, r)
	if _, err := lease.Published(dir); !errors.Is(err, lease.ErrNotRunning) || lease.Busy(dir) {
		t.Fatalf("record not retired: %v", err)
	}
}
