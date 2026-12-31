//go:build windows

package lease

import (
	"errors"
	"fmt"
	"math"
	"os"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32         = syscall.NewLazyDLL("kernel32.dll")
	procLockFileEx   = kernel32.NewProc("LockFileEx")
	procUnlockFileEx = kernel32.NewProc("UnlockFileEx")
)

const (
	lockfileExclusive = 0x00000002
	lockfileFailNow   = 0x00000001
)

func lockExclusive(f *os.File) error {
	// One byte at the start of the file. The overlapped struct has to stay
	// alive for the call; a stack value is enough because we do not wait.
	var ol syscall.Overlapped
	r, _, err := procLockFileEx.Call(
		f.Fd(),
		uintptr(lockfileExclusive|lockfileFailNow),
		0,
		1,
		0,
		uintptr(unsafe.Pointer(&ol)),
	)
	if r == 0 {
		if err == syscall.Errno(33) { // ERROR_LOCK_VIOLATION
			return ErrHeld
		}
		return err
	}
	return nil
}

func unlock(f *os.File) error {
	var ol syscall.Overlapped
	r, _, err := procUnlockFileEx.Call(f.Fd(), 0, 1, 0, uintptr(unsafe.Pointer(&ol)))
	if r == 0 {
		return err
	}
	return nil
}

func fileIdentity(path string) (uint64, uint64) { return 0, 0 }

// Replacement owns a handle to the exact engine across the HTTP checkpoint.
// A PID lookup after acknowledgement can fail or identify a different process.
type Replacement struct {
	pid    int
	handle windows.Handle
}

// OpenReplacement reserves only the rights used by TerminateProcess and
// WaitForSingleObject. os.FindProcess additionally requires query access.
func OpenReplacement(pid int) (*Replacement, error) {
	if pid <= 0 || uint64(pid) > math.MaxUint32 {
		return nil, os.ErrInvalid
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return nil, fmt.Errorf("Windows denied permission to stop the previous engine (PID %d). Close the previous app or restart Windows, then reopen the updated app. %w", pid, err)
		}
		return nil, fmt.Errorf("lease: open engine %d for replacement: %w", pid, err)
	}
	return &Replacement{pid: pid, handle: h}, nil
}

func (r *Replacement) Close() {
	_ = windows.CloseHandle(r.handle)
	r.handle = 0
}

// Kill is called only after the handoff permits termination. Windows has no
// SIGTERM phase. Wait once for the original combined budget on the same handle.
func (r *Replacement) Kill() error { return r.stop(2 * killTermWait) }

func (r *Replacement) stop(timeout time.Duration) error {
	stopErr := windows.TerminateProcess(r.handle, 1)
	// A concurrent exit can also cause TerminateProcess to return access denied.
	state, err := windows.WaitForSingleObject(r.handle, uint32(timeout/time.Millisecond))
	if err != nil {
		return fmt.Errorf("lease: wait for engine %d: %w", r.pid, err)
	}
	if state == windows.WAIT_OBJECT_0 {
		return nil
	}
	if stopErr != nil {
		return fmt.Errorf("lease: stop engine %d: %w", r.pid, stopErr)
	}
	return fmt.Errorf("lease: engine %d did not exit within %s (wait status %d)", r.pid, timeout, state)
}

func stopWindowsProcess(pid int, timeout time.Duration) error {
	r, err := OpenReplacement(pid)
	if err != nil {
		if errors.Is(err, windows.ERROR_INVALID_PARAMETER) || (errors.Is(err, windows.ERROR_ACCESS_DENIED) && !pidAlive(pid)) {
			return nil
		}
		return err
	}
	defer r.Close()
	return r.stop(timeout)
}

func Stop(pid int) error { return stopWindowsProcess(pid, stopWait) }
func Kill(pid int) error { return stopWindowsProcess(pid, 2*killTermWait) }

func pidAlive(pid int) bool {
	if pid <= 0 || uint64(pid) > math.MaxUint32 {
		return false
	}
	// The kernel keeps an exited process object until its last observer
	// closes the handle. Only the wait state establishes exit, including
	// when the process happened to return STILL_ACTIVE as its exit code.
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return !errors.Is(err, windows.ERROR_INVALID_PARAMETER)
	}
	defer windows.CloseHandle(h)
	state, err := windows.WaitForSingleObject(h, 0)
	return err != nil || state != windows.WAIT_OBJECT_0
}
