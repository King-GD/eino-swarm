// Package lease is the one-engine-per-data-directory lock.
//
// Sequence numbers and the scheduler live in the process that has the
// database open. A second process must attach to that one, not open zwai.db
// itself. The lock file is the mutex; engine.json is how a later shell finds
// the URL. The kernel drops the lock when the process dies, including
// kill -9, which is what lets the next shell take over.
package lease

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

const (
	lockName = "engine.lock"
	fileName = "engine.json"
)

var (
	// ErrHeld means another live process already owns this data directory.
	ErrHeld = errors.New("lease: engine already running")
	// ErrNotRunning means there is no engine to attach to.
	ErrNotRunning = errors.New("lease: no engine")
	// ErrUnreachable means the recorded pid is alive but /api/meta did not
	// answer. The lock is still theirs; do not start a second engine.
	ErrUnreachable = errors.New("lease: engine process is alive but not answering")
	// ErrMockMismatch means the live engine was started with a different
	// --mock than this shell asked for.
	ErrMockMismatch = errors.New("lease: engine mock mode does not match")
)

// UnreachableError records a failed Discover health predicate, not a verified
// engine. Category is transport, status, read or decode; StatusCode is zero if
// no response arrived. Duration covers the HTTP request through that predicate.
// ContextCategory is empty, canceled or deadline_exceeded. No peer URL, body or
// underlying error is retained, because callers may write this error to logs.
type UnreachableError struct {
	Category        string
	StatusCode      int
	Duration        time.Duration
	ContextCategory string
}

func (e *UnreachableError) Error() string {
	return fmt.Sprintf("%s: category=%s status=%d elapsed_ms=%d context=%s",
		ErrUnreachable, e.Category, e.StatusCode, e.Duration.Milliseconds(), e.ContextCategory)
}

func (e *UnreachableError) Unwrap() error { return ErrUnreachable }

// Is retains only standard context classifications, never a possibly sensitive
// transport error chain. The existing ErrUnreachable identity uses Unwrap.
func (e *UnreachableError) Is(target error) bool {
	return (target == context.DeadlineExceeded && e.ContextCategory == "deadline_exceeded") ||
		(target == context.Canceled && e.ContextCategory == "canceled")
}

func newUnreachableError(category string, status int, started time.Time, cause error) *UnreachableError {
	kind := ""
	switch {
	case errors.Is(cause, context.DeadlineExceeded):
		kind = "deadline_exceeded"
	case errors.Is(cause, context.Canceled):
		kind = "canceled"
	}
	return &UnreachableError{Category: category, StatusCode: status, Duration: time.Since(started), ContextCategory: kind}
}

// Record is the on-disk description of the engine a shell can attach to.
// Version and the executable's identity are how a newer binary tells that
// this process is not itself. A shell that only compared "is something
// listening" would keep serving the old code after the user reopened the app.
type Record struct {
	PID       int       `json:"pid"`
	URL       string    `json:"url"`
	Startup   string    `json:"startup,omitempty"`
	Mock      bool      `json:"mock"`
	StartedAt time.Time `json:"started_at"`
	Version   string    `json:"version,omitempty"`
	Dev       uint64    `json:"exe_dev,omitempty"`
	Ino       uint64    `json:"exe_ino,omitempty"`
}

// Build is this process: the stamped version plus the executable file the
// kernel is running. Replacing the file (a new desktop, a rebuilt go run)
// changes the inode even when both versions say "dev".
type Build struct {
	Version string
	Dev     uint64
	Ino     uint64
}

// executablePath is os.Executable except when a test has to force the
// lookup to fail. The failure is "keep the version, drop the file identity".
var executablePath = os.Executable

// ThisBuild is the binary that is starting. A stat failure leaves the file
// identity empty; version comparison still works for a stamped release.
func ThisBuild(version string) Build {
	exe, err := executablePath()
	if err != nil {
		return Build{Version: version}
	}
	return BuildAt(exe, version)
}

// BuildAt takes the same file identity as ThisBuild before an installed
// executable is launched. Callers requiring positive identification must
// reject a missing identity.
func BuildAt(exe, version string) Build {
	dev, ino := fileIdentity(exe)
	return Build{Version: version, Dev: dev, Ino: ino}
}

// SameEngine reports whether the live process is this binary. A different
// version, a different file, or a record from before builds were written
// is not: the shell that just started has to be the one serving.
func SameEngine(live Record, self Build) bool {
	if live.Version != self.Version {
		return false
	}
	if live.Dev == 0 && live.Ino == 0 {
		return self.Dev == 0 && self.Ino == 0
	}
	return live.Dev == self.Dev && live.Ino == self.Ino
}

// stopWait is how long Stop gives a process that was asked to exit.
// killTermWait is shorter: the user already confirmed a force replace,
// so a turn that ignores the request must not hold the lock.
const (
	stopWait     = 8 * time.Second
	killTermWait = 2 * time.Second
)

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

// Hold is an exclusive lock on one data directory. Release on shutdown.
// The file stays open for the life of the hold: closing it is what unlocks.
type Hold struct {
	f   *os.File
	dir string
}

// Busy reports whether another process holds this data directory.
// The holder must not call it: flock belongs to the process, so a second
// lock in the same process succeeds and the directory looks free.
// A free lock is taken and dropped immediately; two shells can both see
// free and both try to start. The one that loses has to wait for publish.
func Busy(dataDir string) bool {
	f, err := os.OpenFile(filepath.Join(dataDir, lockName), os.O_RDWR, 0)
	if err != nil {
		return false
	}
	defer f.Close()
	if err := lockExclusive(f); err != nil {
		return errors.Is(err, ErrHeld)
	}
	_ = unlock(f)
	return false
}

// Acquire takes the exclusive lock. The caller publishes the URL only after
// it is actually listening.
func Acquire(dataDir string) (*Hold, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("lease: %w", err)
	}
	f, err := os.OpenFile(filepath.Join(dataDir, lockName), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("lease: open lock: %w", err)
	}
	if err := lockExclusive(f); err != nil {
		_ = f.Close()
		return nil, err
	}
	return &Hold{f: f, dir: dataDir}, nil
}

// Release drops the lock and removes the published URL. A crash skips this;
// the kernel still drops the lock, and Discover treats a dead pid as stopped.
func (h *Hold) Release() {
	if h == nil {
		return
	}
	_ = os.Remove(filepath.Join(h.dir, fileName))
	_ = unlock(h.f)
	_ = h.f.Close()
}

// Publish writes the URL atomically so a reader never sees a half record.
func Publish(dataDir string, rec Record) error {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return fmt.Errorf("lease: %w", err)
	}
	body, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	final := filepath.Join(dataDir, fileName)
	tmp, err := os.CreateTemp(dataDir, "engine-*.json")
	if err != nil {
		return fmt.Errorf("lease: publish: %w", err)
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(body); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := replaceRecordFile(tmpName, final); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("lease: publish: %w", err)
	}
	return nil
}

type metaView struct {
	DataDir string `json:"data_dir"`
	Mock    bool   `json:"mock"`
	Version string `json:"version"`
}

// Discover reports a verified ready engine only when err is nil. With
// ErrUnreachable, the returned record is unverified: its PID may identify a
// caller's already-known child during startup, but the record must not be used
// to attach, accept its mode/build identity or stop an unrelated process.
func Discover(dataDir string, mock bool) (Record, error) {
	return DiscoverContext(context.Background(), dataDir, mock)
}

// DiscoverContext applies the caller's cancellation to the metadata probe.
func DiscoverContext(ctx context.Context, dataDir string, mock bool) (Record, error) {
	body, err := readRecordFile(filepath.Join(dataDir, fileName))
	if err != nil {
		if os.IsNotExist(err) {
			return Record{}, ErrNotRunning
		}
		return Record{}, fmt.Errorf("lease: read: %w", err)
	}
	var rec Record
	if err := json.Unmarshal(body, &rec); err != nil || rec.PID <= 0 || rec.URL == "" {
		return Record{}, ErrNotRunning
	}
	if !pidAlive(rec.PID) {
		return Record{}, ErrNotRunning
	}
	client := &http.Client{Timeout: 500 * time.Millisecond}
	started := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rec.URL+"/api/meta", nil)
	if err != nil {
		return rec, newUnreachableError("transport", 0, started, err)
	}
	resp, err := client.Do(req)
	status := 0
	if resp != nil {
		status = resp.StatusCode
	}
	if err != nil {
		return rec, newUnreachableError("transport", status, started, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return rec, newUnreachableError("status", status, started, nil)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return rec, newUnreachableError("read", status, started, err)
	}
	var meta metaView
	if err := json.Unmarshal(raw, &meta); err != nil {
		return rec, newUnreachableError("decode", status, started, err)
	}
	if filepath.Clean(meta.DataDir) != filepath.Clean(dataDir) {
		return Record{}, ErrNotRunning
	}
	if meta.Mock != mock {
		return Record{}, ErrMockMismatch
	}
	rec.Mock = meta.Mock
	if meta.Version != "" {
		rec.Version = meta.Version
	}
	return rec, nil
}

// A discovery reader must allow the engine to replace its record while the
// reader holds the old complete version, including on Windows.
func readRecordFile(path string) ([]byte, error) {
	f, err := openRecordFile(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}
