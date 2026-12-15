//go:build windows

package lease

import (
	"errors"
	"math"
	"os"
	"syscall"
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

func signalStop(pid int) error {
	if pid <= 0 || uint64(pid) > math.MaxUint32 {
		return os.ErrInvalid
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	defer p.Release()
	return p.Kill()
}

func signalKill(pid int) error {
	return signalStop(pid)
}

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
