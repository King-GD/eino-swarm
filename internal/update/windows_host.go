package update

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/atomicfile"
	"github.com/LubyRuffy/eino-swarm/internal/lease"
)

var errWindowsInstallDir = errors.New("Check that zwai.exe is in a writable Windows folder that supports hard links and file replacement.")

// DesktopHostOptions selects the paired installer independently of the
// desktop menu, where Windows offers remain manual downloads.
func (s *Service) DesktopHostOptions(ready func() bool, windows func() []int) (HostUpdateOptions, bool) {
	if s.os() != "windows" {
		return s.MacHostOptions(ready, windows)
	}
	version := Canonical(s.Current)
	if version == "" || archFor("windows", s.arch()) == "" || !filepath.IsAbs(s.DataDir) {
		return HostUpdateOptions{}, false
	}
	exe, err := s.executable()
	if err != nil || !filepath.IsAbs(exe) || !strings.EqualFold(filepath.Base(exe), "zwai.exe") || !regularWindowsFile(exe) {
		return HostUpdateOptions{}, false
	}
	exe, err = bundlePath(exe)
	if err != nil || verifyWindowsPE(exe, s.arch()) != nil {
		return HostUpdateOptions{}, false
	}
	w := &windowsHost{service: s, exe: exe, ready: ready, running: windowsBuildAt(exe, version)}
	if w.running.Ino == 0 {
		return HostUpdateOptions{}, false
	}
	return HostUpdateOptions{Eligible: w.eligible, Check: w.check, Install: w.install, reconcile: w.reconcile}, true
}

type windowsHost struct {
	service *Service
	exe     string
	ready   func() bool
	running lease.Build
	offered atomic.Pointer[Offer]
}

// Windows lease records intentionally fall back to version equality. A phone
// receipt instead distinguishes a different copy of the same release by the
// volume and file index captured before launch.
type windowsRestart struct {
	Path     string      `json:"path"`
	Previous lease.Build `json:"previous"`
	Target   lease.Build `json:"target"`
	At       time.Time   `json:"at"`
}

func regularWindowsFile(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}

func matchesWindowsFile(path string, build lease.Build) bool {
	return build.Ino != 0 && regularWindowsFile(path) && windowsBuildAt(path, build.Version) == build
}

func (w *windowsHost) eligible() bool {
	return w.ready() && matchesWindowsFile(w.exe, w.running)
}

func (w *windowsHost) check(ctx context.Context, fresh bool) Result {
	result := w.service.Check(ctx, fresh)
	if result.Status == "available" {
		offer := result.Offer
		if offer == nil || !offer.DownloadOnly || !verifiedHostDigest(offer.digest) {
			return Result{Status: "error", Current: result.Current, Message: "missing Windows release digest"}
		}
		w.offered.Store(offer)
	}
	return result
}

func (w *windowsHost) install(ctx context.Context, job *HostJob) (err error) {
	s := w.service
	info := job.Snapshot()
	if err := s.beginInstall(info.Version); err != nil {
		return err
	}
	defer func() { s.finishInstall(err) }()
	known := w.offered.Load()
	result := s.Check(ctx, true)
	if known == nil || known.Version != info.Version || result.Status != "available" || result.Offer == nil ||
		*known != *result.Offer || !verifiedHostDigest(known.digest) {
		return errors.New("the confirmed Windows release is unavailable or has changed")
	}
	target, err := s.lockInstallation(w.exe)
	if err != nil {
		return errors.Join(errWindowsInstallDir, err)
	}
	if target != w.exe || !w.eligible() {
		return ErrHostUpdateUnsupported
	}

	// Stage on the installation volume. The archive and executable have fixed
	// local names, never paths supplied by the phone or an archive entry.
	dir, err := os.MkdirTemp(filepath.Dir(w.exe), ".zwai-update-*")
	if err != nil {
		return errors.Join(errWindowsInstallDir, err)
	}
	defer os.Remove(dir)
	archive := filepath.Join(dir, "update.zip")
	defer os.Remove(archive)
	if err := s.downloadForInstall(ctx, known, archive, job); err != nil {
		return err
	}
	staged := filepath.Join(dir, "zwai.exe")
	defer os.Remove(staged)
	if err := extractWindowsExecutable(archive, staged, s.arch()); err != nil {
		return err
	}
	next := windowsBuildAt(staged, info.Version)
	verify := s.verifyWindowsVersion
	if verify == nil {
		verify = verifyExecutableVersion
	}
	if err := verify(ctx, staged, info.Version); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !w.eligible() || !matchesWindowsFile(staged, next) {
		return ErrHostUpdateUnsupported
	}
	return w.replace(job, staged, next)
}

func (w *windowsHost) backup(id string) string {
	return w.exe + ".previous-" + id
}

// Windows permits replacing a mapped image when another hard link still
// names it. Retain that exact old file until the successor reports readiness.
// A file system without the required operations fails before losing the name.
func (w *windowsHost) replace(job *HostJob, staged string, next lease.Build) error {
	backup := w.backup(job.Snapshot().OperationID)
	if err := os.Link(w.exe, backup); err != nil {
		return errors.Join(errWindowsInstallDir, fmt.Errorf("preserve running executable: %w", err))
	}
	if !matchesWindowsFile(backup, w.running) {
		return errors.New("the running Windows app changed")
	}
	if err := atomicfile.Replace(staged, w.exe); err != nil {
		return errors.Join(errWindowsInstallDir, err, os.Remove(backup))
	}
	if !matchesWindowsFile(w.exe, next) {
		return errors.New("the installed Windows app changed")
	}
	restart := &windowsRestart{Path: w.exe, Target: next, Previous: w.running, At: w.service.now()}
	job.mu.Lock()
	err := job.saveLocked("pending", nil, nil, restart)
	job.mu.Unlock()
	if err == nil {
		err = w.service.openWindows(w.exe)
	}
	if err != nil {
		if !matchesWindowsFile(backup, w.running) || !matchesWindowsFile(w.exe, next) {
			return errors.Join(err, errors.New("refused rollback over a changed Windows installation"))
		}
		return errors.Join(err, atomicfile.Replace(backup, w.exe))
	}
	// The new desktop owns the normal checkpointed engine handoff. Never kill
	// a window by PID. Existing shells retire when their engine presence ends.
	if err := w.service.setStage("restarting", job); err != nil {
		slog.Warn("could not record Windows launch acknowledgement", "err", err)
	}
	return nil
}

func (s *Service) openWindows(exe string) error {
	if s.Open != nil {
		return s.Open(exe)
	}
	cmd := exec.Command(exe, s.desktopArgs()...)
	if err := cmd.Start(); err != nil {
		return err
	}
	_ = cmd.Process.Release()
	return nil
}

func (w *windowsHost) reconcile(job *HostJob) (HostUpdate, error) {
	info := job.Snapshot()
	record := job.windows
	if record == nil || record.Target.Ino == 0 || record.Target.Version != info.Version || record.At.IsZero() ||
		!filepath.IsAbs(record.Path) || record.Previous.Ino == 0 || !Newer(info.Version, record.Previous.Version) {
		return HostUpdate{}, errors.New("invalid Windows restart identity")
	}
	if record.Path != w.exe || record.Target != w.running || !matchesWindowsFile(w.exe, w.running) {
		if w.running == record.Previous && w.service.Progress().Stage == "restarting" {
			info.Stage = "restarting"
			if w.service.now().Sub(record.At) >= time.Minute {
				info.Stage = "pending"
				info.Error = "Open the updated zwai.exe on Windows to finish restarting."
			}
			return info, nil
		}
		info.Stage = "failed"
		info.Error = "Windows started a different copy of the app. Check for updates again."
		return info, nil
	}
	if !w.ready() {
		info.Stage = "restoring"
		return info, nil
	}
	if err := job.SetStage("completed"); err != nil {
		return HostUpdate{}, err
	}
	backup := w.backup(info.OperationID)
	if matchesWindowsFile(backup, record.Previous) {
		if err := os.Remove(backup); err != nil {
			slog.Warn("could not remove the old Windows executable", "err", err)
		}
	}
	return job.Snapshot(), nil
}
