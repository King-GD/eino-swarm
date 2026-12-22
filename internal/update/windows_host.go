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
	"sync"
	"sync/atomic"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/atomicfile"
	"github.com/LubyRuffy/eino-swarm/internal/lease"
)

var errWindowsInstallDir = errors.New("Check that zwai.exe is in a writable Windows folder that supports hard links and file replacement.")

// DesktopHostOptions binds the installed target once for this engine.
// Both the Windows desktop and the paired phone use that same target.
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
	s.windows = w
	return HostUpdateOptions{Eligible: w.eligible, Check: w.check, Install: w.install, reconcile: w.reconcile}, true
}

type windowsHost struct {
	service        *Service
	exe            string
	ready          func() bool
	running        lease.Build
	offered        atomic.Pointer[Offer]
	desktopOffer   atomic.Pointer[Offer]
	desktopRestart atomic.Pointer[windowsRestart]
	desktopReceipt sync.Mutex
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

func (w *windowsHost) install(ctx context.Context, job *HostJob) error {
	return w.installOffer(ctx, job, w.offered.Load(), true)
}

func (w *windowsHost) installOffer(ctx context.Context, job *HostJob, known *Offer, phone bool) (err error) {
	s := w.service
	info := job.Snapshot()
	if err := s.beginInstall(info.Version); err != nil {
		return err
	}
	defer func() { s.finishInstall(err) }()
	if known == nil || known.Version != info.Version || !verifiedHostDigest(known.digest) {
		return errWindowsOffer
	}
	target, err := s.lockInstallation(w.exe)
	if errors.Is(err, ErrBusy) {
		return err
	}
	if err != nil {
		return errors.Join(errWindowsInstallDir, err)
	}
	if target != w.exe || !w.eligible() {
		return ErrHostUpdateUnsupported
	}
	result := s.Check(ctx, true)
	if err := ctx.Err(); err != nil {
		return err
	}
	if result.Status == "error" && result.Message != "" {
		return errors.New(result.Message)
	}
	if result.Status != "available" || result.Offer == nil || *known != *result.Offer {
		return errWindowsOffer
	}

	// Stage on the installation volume. The archive and executable have fixed
	// local names, never paths supplied by the phone or an archive entry.
	dir, err := os.MkdirTemp(filepath.Dir(w.exe), ".zwai-update-*")
	if err != nil {
		return errors.Join(errWindowsInstallDir, err)
	}
	defer os.RemoveAll(dir)
	var progressJob *HostJob
	if phone {
		progressJob = job
	}
	if err := s.setStage("downloading", progressJob); err != nil {
		return err
	}
	archive, err := s.downloadFile(ctx, known, progressJob, func() (*os.File, error) {
		return atomicfile.CreateProtected(filepath.Join(dir, "update.zip"))
	})
	if err != nil {
		return err
	}
	defer archive.Close()
	if err := s.setStage("installing", progressJob); err != nil {
		return err
	}
	staged, err := extractWindowsExecutable(archive, filepath.Join(dir, "zwai.exe"), s.arch(), info.Version)
	if err != nil {
		return err
	}
	defer staged.file.Close()

	verify := s.verifyWindowsVersion
	if verify == nil {
		verify = verifyWindowsExecutableVersion
	}
	if err := verify(ctx, staged.file.Name(), info.Version); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !w.eligible() {
		return ErrHostUpdateUnsupported
	}
	if !phone {
		w.desktopReceipt.Lock()
		defer w.desktopReceipt.Unlock()
	}
	err = w.replace(ctx, job, staged)
	if err != nil {
		if !phone && job.windows != nil {
			err = errors.Join(err, job.SetStage("failed"))
		}
		return err
	}
	if !phone {
		// The durable record is already written and the child has started.
		w.desktopRestart.Store(job.windows)
	}
	if err := w.service.setStage("restarting", job); err != nil {
		slog.Warn("could not record Windows launch acknowledgement", "err", err)
	}
	return nil
}

func (w *windowsHost) backup(id string) string {
	return w.exe + ".previous-" + id
}

// Windows permits replacing a mapped image when another hard link still
// names it. Retain that exact old file until the successor reports readiness.
// A file system without the required operations fails before losing the name.
func (w *windowsHost) replace(ctx context.Context, job *HostJob, staged *windowsStaged) error {
	if err := staged.verify(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	next := staged.build
	backup := w.backup(job.Snapshot().OperationID)
	if err := os.Link(w.exe, backup); err != nil {
		return errors.Join(errWindowsInstallDir, fmt.Errorf("preserve running executable: %w", err))
	}
	if !matchesWindowsFile(backup, w.running) || !matchesWindowsFile(w.exe, w.running) {
		return errors.Join(errors.New("the running Windows app changed"), os.Remove(backup))
	}
	if err := atomicfile.ReplaceHandle(staged.file, w.exe); err != nil {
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
		err = ctx.Err()
	}
	if err == nil {
		if !matchesWindowsFile(w.exe, next) {
			err = errors.New("the installed Windows app changed")
		} else {
			err = w.service.openWindows(w.exe)
		}
	}
	if err != nil {
		// The protected handle must release its delete exclusion for rollback.
		// Recheck both names before restoring the old executable.
		closeErr := staged.file.Close()
		if !matchesWindowsFile(backup, w.running) || !matchesWindowsFile(w.exe, next) {
			return errors.Join(err, closeErr, errors.New("refused rollback over a changed Windows installation"))
		}
		return errors.Join(err, closeErr, atomicfile.Replace(backup, w.exe))
	}
	// The successor owns the normal checkpointed engine handoff. Existing
	// shells retire when their engine presence ends.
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

func (w *windowsHost) restartStage(at time.Time) string {
	if w.service.now().Sub(at) >= time.Minute {
		return "pending"
	}
	return "restarting"
}

func (w *windowsHost) reconcile(job *HostJob) (HostUpdate, error) {
	info := job.Snapshot()
	record := job.windows
	if record == nil || record.Target.Ino == 0 || record.Target.Version != info.Version || record.At.IsZero() ||
		!filepath.IsAbs(record.Path) || record.Previous.Ino == 0 || !Newer(info.Version, record.Previous.Version) {
		return HostUpdate{}, errors.New("invalid Windows restart identity")
	}
	if record.Path != w.exe || record.Target != w.running || !matchesWindowsFile(w.exe, w.running) {
		if w.running == record.Previous && w.service.installProgress().Stage == "restarting" {
			info.Stage = w.restartStage(record.At)
			if info.Stage == "pending" {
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
