package winjob

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWindowsJobReportsInvalidSystemHandles(t *testing.T) {
	if err := waitJob(windows.InvalidHandle); err == nil {
		t.Fatal("an invalid job was reported empty")
	}
	if err := kernel.resumeProcess(^uint32(0)); err == nil {
		t.Fatal("a missing process was resumed")
	}
}

func TestWindowsJobPreservesTheShellResultAndFlags(t *testing.T) {
	cmd := exec.Command("cmd.exe", "/d", "/c", "echo output & exit 7")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW, HideWindow: true}
	var output bytes.Buffer
	cmd.Stdout = &output
	err := Run(t.Context(), cmd)
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 7 || strings.TrimSpace(output.String()) != "output" {
		t.Fatalf("command exit and stdout: %v %q", err, output.String())
	}
	if cmd.SysProcAttr.CreationFlags&windows.CREATE_NO_WINDOW == 0 || !cmd.SysProcAttr.HideWindow {
		t.Fatal("the shell could open a console")
	}
}

func TestWindowsJobCannotStartAfterCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	cmd := exec.Command("cmd.exe", "/d", "/c", "exit 0")
	if err := Run(ctx, cmd); !errors.Is(err, context.Canceled) || cmd.Process != nil {
		t.Fatalf("cancelled command started: %v", err)
	}
	if err := Run(t.Context(), exec.Command(filepath.Join(t.TempDir(), "missing.exe"))); err == nil {
		t.Fatal("non-existent command ran")
	}
}

// Even a real command whose process already exists must remain suspended
// if any part of ownership or thread discovery fails.
func TestWindowsJobSetupFailureNeverRunsTheCommand(t *testing.T) {
	denied := windows.ERROR_ACCESS_DENIED
	noHandle := func(uint32, bool, uint32) (windows.Handle, error) { return 0, denied }
	cases := []struct {
		want string
		fail func(*jobSystem)
	}{
		{"create command job", func(s *jobSystem) {
			s.create = func(*windows.SecurityAttributes, *uint16) (windows.Handle, error) { return 0, denied }
		}},
		{"configure command job", func(s *jobSystem) {
			s.create = func(*windows.SecurityAttributes, *uint16) (windows.Handle, error) { return 0, nil }
		}},
		{"open command process", func(s *jobSystem) { s.openProcess = noHandle }},
		{"assign command job", func(s *jobSystem) {
			s.assign = func(windows.Handle, windows.Handle) error { return denied }
		}},
		{"snapshot command thread", func(s *jobSystem) {
			s.snapshot = func(uint32, uint32) (windows.Handle, error) { return 0, denied }
		}},
		{"find command thread", func(s *jobSystem) {
			s.snapshot = func(uint32, uint32) (windows.Handle, error) { return 0, nil }
		}},
		{"open command thread", func(s *jobSystem) { s.openThread = noHandle }},
		{"resume command thread", func(s *jobSystem) {
			s.resume = func(windows.Handle) (uint32, error) { return 0, denied }
		}},
	}
	for _, tc := range cases {
		t.Run(tc.want, func(t *testing.T) {
			sys := kernel
			tc.fail(&sys)
			cmd := exec.Command("cmd.exe", "/d", "/c", "echo ran >started")
			cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
			cmd.Dir = t.TempDir()
			err := sys.run(t.Context(), cmd)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("lost failure: %v", err)
			}
			if _, err := os.Stat(filepath.Join(cmd.Dir, "started")); !os.IsNotExist(err) {
				t.Fatalf("unowned command could run: %v", err)
			}
			if cmd.Process != nil && cmd.ProcessState == nil {
				t.Fatal("suspended command was not reaped")
			}
		})
	}
}

func TestWindowsJobFailedTerminationPreservesCleanupAndCancellation(t *testing.T) {
	sys := kernel
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	sys.assign = func(job, process windows.Handle) error {
		err := windows.AssignProcessToJobObject(job, process)
		cancel()
		return err
	}
	sys.terminate = func(windows.Handle, uint32) error { return windows.ERROR_ACCESS_DENIED }
	cmd := exec.Command("cmd.exe", "/d", "/c", "echo ran >started")
	cmd.Dir = t.TempDir()
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	err := sys.run(ctx, cmd)
	// KILL_ON_JOB_CLOSE may report zero for a process killed while
	// suspended. Its actual effect and both errors establish the outcome.
	if !errors.Is(err, context.Canceled) || !errors.Is(err, windows.ERROR_ACCESS_DENIED) ||
		cmd.ProcessState == nil || !cmd.ProcessState.Exited() {
		t.Fatalf("job close did not reap the suspended command or lost its cause: %v, %v", cmd.ProcessState, err)
	}
	if _, err := os.Stat(filepath.Join(cmd.Dir, "started")); !os.IsNotExist(err) {
		t.Fatalf("cancelled command ran: %v", err)
	}
}
