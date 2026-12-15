package winjob

import (
	"errors"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// Keep two private processes suspended in the real job. Growing the PID
// list must retain both and waiting must include a child without pipes.
func TestWindowsJobWaitsForEveryObservedWriter(t *testing.T) {
	job, err := kernel.newJob()
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(job)
	want := map[uintptr]bool{}
	for range 2 {
		cmd := exec.Command("cmd.exe", "/d", "/c", "exit 0")
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_SUSPENDED | windows.CREATE_NO_WINDOW}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}()
		pid := uint32(cmd.Process.Pid)
		h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, pid)
		if err != nil {
			t.Fatal(err)
		}
		defer windows.CloseHandle(h)
		if err := windows.AssignProcessToJobObject(job, h); err != nil {
			t.Fatal(err)
		}
		want[uintptr(pid)] = true
	}
	pids, err := jobPIDs(job, 1)
	if err != nil || len(pids) != len(want) {
		t.Fatalf("incomplete job membership: %v, %v", pids, err)
	}
	for _, pid := range pids {
		delete(want, pid)
	}
	if len(want) != 0 {
		t.Fatalf("unobserved processes %v", want)
	}
	sys := kernel
	sys.openProcess = func(uint32, bool, uint32) (windows.Handle, error) { return 0, windows.ERROR_ACCESS_DENIED }
	if _, err := sys.watchProcesses(job, uint32(pids[0])); !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		t.Fatalf("unreadable child: %v", err)
	}
	handles, err := kernel.watchProcesses(job, uint32(pids[0]))
	if err != nil || len(handles) != 1 {
		t.Fatalf("want just the second handle, got %v %v", handles, err)
	}
	// Prove that the wait spans a delayed exit. The root's own handle
	// cannot establish that every child has stopped.
	stopped := make(chan error, 1)
	before := time.Now()
	go func() {
		time.Sleep(60 * time.Millisecond)
		stopped <- windows.TerminateJobObject(job, 1)
	}()
	emptyErr := waitJob(job)
	joinErr := waitProcesses(handles)
	elapsed := time.Since(before)
	if err := <-stopped; err != nil || emptyErr != nil || joinErr != nil || elapsed < 40*time.Millisecond {
		t.Fatalf("early or failed return: %v, %v, %v, %s", err, emptyErr, joinErr, elapsed)
	}
	if _, err := windows.WaitForSingleObject(handles[0], 0); !errors.Is(err, windows.ERROR_INVALID_HANDLE) {
		t.Fatalf("child handle leaked: %v", err)
	}
}

func TestWindowsJobCannotAcceptAnUnobservableExit(t *testing.T) {
	if _, err := kernel.watchProcesses(windows.InvalidHandle, 0); err == nil {
		t.Fatal("an unreadable job was accepted")
	}
	if err := waitProcesses([]windows.Handle{0}); err == nil {
		t.Fatal("an invalid child handle was counted as an exit")
	}
}
