package update

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/google/uuid"
)

var errWindowsOffer = errors.New("the confirmed Windows release is unavailable or has changed")

// WindowsDesktopEnabled reports whether the engine bound an installed Windows
// executable on its local desktop listener.
func (s *Service) WindowsDesktopEnabled() bool { return s.windows != nil }

// CheckWindowsDesktop turns a verified offer into an in-app install. The
// manual download remains available for older assets without a trusted digest.
func (s *Service) CheckWindowsDesktop(ctx context.Context, fresh bool) Result {
	result := s.Check(ctx, fresh)
	w := s.windows
	if result.Status == "restarting" && w != nil {
		p := s.Progress()
		result.Status = p.Stage
		result.RestartVersion = p.RestartVersion
		result.Message = p.Error
	}
	if w == nil || result.Status != "available" || result.Offer == nil {
		return result
	}
	if !matchesWindowsFile(w.exe, w.running) {
		return Result{Status: "error", Current: result.Current, Message: "The installed Windows app changed. Reopen it to check for updates."}
	}
	offer := result.Offer
	for {
		previous := w.desktopOffer.Load()
		if previous != nil && !Newer(offer.Version, previous.Version) {
			if *previous != *offer {
				return Result{Status: "error", Current: result.Current, Message: errWindowsOffer.Error()}
			}
			break
		}
		if !verifiedHostDigest(offer.digest) {
			return result
		}
		if w.desktopOffer.CompareAndSwap(previous, offer) {
			break
		}
	}
	// Keep the cached and paired-phone offer unchanged.
	local := *offer
	local.DownloadOnly = false
	result.Offer = &local
	return result
}

// The outgoing engine can observe its accepted launch even after a page
// reload. Only the matching successor can commit completion.
func (w *windowsHost) observeDesktopRestart(p Progress) Progress {
	record := w.desktopRestart.Load()
	if record == nil || record.Previous != w.running || record.Path != w.exe || record.Target.Version != p.Version {
		return p
	}
	p.RestartVersion = record.Target.Version
	p.Stage = w.restartStage(record.At)
	if p.Stage == "pending" && !matchesWindowsFile(record.Path, record.Target) {
		p.Error = "The installed Windows app changed after the update. Check the installation before reopening it."
	}
	return p
}

func (s *Service) applyWindowsDesktop(ctx context.Context, version string) error {
	w := s.windows
	if w == nil {
		return errors.New("download the Windows ZIP and replace the closed application manually")
	}
	id, err := uuid.NewRandom()
	if err != nil {
		return err
	}
	job := &HostJob{path: s.windowsDesktopReceipt(), info: HostUpdate{
		OperationID: id.String(), Version: version,
	}}
	err = w.installOffer(ctx, job, w.desktopOffer.Load(), false)
	if errors.Is(err, ErrHostUpdateUnsupported) {
		return errors.New("Windows installation is unavailable. Finish any backup or reopen the installed app, then retry.")
	}
	return err
}

func (s *Service) windowsDesktopReceipt() string {
	return filepath.Join(s.DataDir, "windows-desktop-update.json")
}

// ReconcileWindowsDesktop completes the outgoing engine's installation only
// after the successor has restored and can verify the exact installed image.
func (s *Service) ReconcileWindowsDesktop() error {
	w := s.windows
	if w == nil {
		return nil
	}
	w.desktopReceipt.Lock()
	defer w.desktopReceipt.Unlock()
	job, err := readHostJob(s.windowsDesktopReceipt())
	if errors.Is(err, ErrHostUpdateNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if info := job.Snapshot(); info.Stage != "pending" && info.Stage != "restarting" {
		return nil
	}
	_, err = w.reconcile(job)
	return err
}
