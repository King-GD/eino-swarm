package lease

import (
	"bufio"
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/windows"
)

// A launcher or an observer can retain the process object after the engine
// released its lock. OpenProcess continues to succeed on that dead PID.
func TestWindowsReplacementRecognizesExitWithTheOldHandleStillOpen(t *testing.T) {
	for _, tc := range []struct {
		name string
		stop func(int) error
	}{{"stop", Stop}, {"acknowledged handoff", Kill}} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			cmd := exec.Command(os.Args[0], "-test.run=^$")
			cmd.Env = append(os.Environ(), "ZWAI_LEASE_HOLD=1", "ZWAI_LEASE_DIR="+dir)
			stdout, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				_ = cmd.Process.Kill()
				_ = cmd.Wait()
			}()
			line, err := bufio.NewReader(stdout).ReadString('\n')
			if err != nil || strings.TrimSpace(line) != "held" || !Busy(dir) {
				t.Fatalf("private holder: %q, %v", line, err)
			}
			pid := cmd.Process.Pid
			h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
			if err != nil {
				t.Fatal(err)
			}
			defer windows.CloseHandle(h)
			if !pidAlive(pid) {
				t.Fatal("live holder classified as gone")
			}
			stopErr := tc.stop(pid)
			if state, err := windows.WaitForSingleObject(h, 0); err != nil || state != windows.WAIT_OBJECT_0 || Busy(dir) {
				t.Fatalf("engine did not release its lock: state=%d err=%v stop=%v", state, err, stopErr)
			}
			if stopErr != nil || pidAlive(pid) {
				t.Fatalf("released, signalled process still blocking replacement: %v", stopErr)
			}
		})
	}
}

func TestWindowsExitCodeCannotKeepTheOldEngineAlive(t *testing.T) {
	// The documented STILL_ACTIVE value is also a valid process exit code.
	cmd := exec.Command("cmd.exe", "/d", "/c", "exit 259")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	waitErr := cmd.Wait()
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	var exit *exec.ExitError
	if !errors.As(waitErr, &exit) || exit.ExitCode() != 259 || pidAlive(pid) {
		t.Fatalf("retained process after exit code 259: %v, alive=%v", waitErr, pidAlive(pid))
	}
}

func TestWindowsLeaseRejectsPIDsOutsideTheKernelRange(t *testing.T) {
	for _, pid := range []int{-1, 0, int(^uint(0) >> 1)} {
		if pid > 0 && uint64(pid) <= 1<<32-1 {
			continue
		}
		if pidAlive(pid) || !errors.Is(signalKill(pid), os.ErrInvalid) {
			t.Fatalf("invalid PID could be truncated to another process: %d", pid)
		}
	}
	// Windows never assigns the all-ones DWORD as a process ID.
	missing := ^uint32(0)
	if int(missing) > 0 && pidAlive(int(missing)) {
		t.Fatal("a missing process was reported as live")
	}
}
