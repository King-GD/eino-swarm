//go:build unix

package lease

import (
	"errors"
	"fmt"
	"os"
	"syscall"
	"time"
)

func lockExclusive(f *os.File) error {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
		return ErrHeld
	}
	if err != nil {
		return err
	}
	return nil
}

func unlock(f *os.File) error {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
}

func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func fileIdentity(path string) (uint64, uint64) {
	fi, err := os.Stat(path)
	if err != nil {
		return 0, 0
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || st == nil {
		return 0, 0
	}
	return uint64(st.Dev), uint64(st.Ino)
}

func signalStop(pid int) error {
	return syscall.Kill(pid, syscall.SIGTERM)
}

func signalKill(pid int) error {
	return syscall.Kill(pid, syscall.SIGKILL)
}

// Stop asks the live engine to exit and waits until the pid is gone.
// The lock stays held until that process dies, so a second engine must not
// start before this returns. A process that ignores the signal is left
// running; Kill is the confirmed force path.
func Stop(pid int) error {
	if pid <= 0 {
		return fmt.Errorf("lease: bad pid")
	}
	if err := signalStop(pid); err != nil {
		if !pidAlive(pid) {
			return nil
		}
		return fmt.Errorf("lease: stop engine: %w", err)
	}
	if waitUntilStopped(pid, stopWait) {
		return nil
	}
	return fmt.Errorf("lease: engine %d did not exit", pid)
}

// Kill is a confirmed force replace. It asks the process to exit, then
// ends it if that request is ignored. The next shell cannot take the lock
// while this pid is still alive.
func Kill(pid int) error {
	if pid <= 0 {
		return fmt.Errorf("lease: bad pid")
	}
	_ = signalStop(pid)
	if waitUntilStopped(pid, killTermWait) {
		return nil
	}
	// killProcess is signalKill except when a test has to show the
	// failure after both signals. A live pid here still holds the lock.
	_ = killProcess(pid)
	if waitUntilStopped(pid, killTermWait) {
		return nil
	}
	return fmt.Errorf("lease: engine %d did not exit", pid)
}

var killProcess = signalKill

func waitUntilStopped(pid int, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if !pidAlive(pid) {
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return !pidAlive(pid)
}

// Replacement keeps the signal target through the handoff.
type Replacement struct{ pid int }

func OpenReplacement(pid int) (*Replacement, error) {
	if pid <= 0 {
		return nil, os.ErrInvalid
	}
	return &Replacement{pid: pid}, nil
}

func (r *Replacement) Close()      {}
func (r *Replacement) Kill() error { return Kill(r.pid) }
