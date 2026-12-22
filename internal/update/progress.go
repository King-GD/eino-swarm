package update

import (
	"context"
	"io"
)

// Progress is the current installation attempt. TotalBytes is zero when the
// release download did not advertise its size; DownloadedBytes is always real
// body data received, never an estimated percentage.
type Progress struct {
	Stage           string `json:"stage"`
	Version         string `json:"version,omitempty"`
	DownloadedBytes int64  `json:"downloaded_bytes"`
	TotalBytes      int64  `json:"total_bytes"`
	Error           string `json:"error,omitempty"`
	RestartVersion  string `json:"restart_version,omitempty"`
}

// ProgressReporter optionally supplements Checker without changing the
// synchronous Apply contract used by existing integrations.
type ProgressReporter interface {
	Progress() Progress
}

// Progress returns an independent snapshot safe to poll while Apply runs.
func (s *Service) Progress() Progress {
	p := s.installProgress()
	if p.Stage == "restarting" && s.windows != nil {
		return s.windows.observeDesktopRestart(p)
	}
	return p
}

func (s *Service) installProgress() Progress {
	s.mu.Lock()
	defer s.mu.Unlock()
	snapshot := s.progress
	if snapshot.Stage == "" {
		snapshot.Stage = "idle"
	}
	return snapshot
}

func (s *Service) setStage(stage string, phone *HostJob) error {
	s.mu.Lock()
	s.progress.Stage = stage
	s.mu.Unlock()
	if phone != nil {
		return phone.SetStage(stage)
	}
	return nil
}

type downloadReader struct {
	io.Reader
	service *Service
	phone   *HostJob
}

func (r downloadReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	r.service.mu.Lock()
	r.service.progress.DownloadedBytes += int64(n)
	progress := r.service.progress
	r.service.mu.Unlock()
	if r.phone != nil {
		r.phone.ReportDownload(progress.DownloadedBytes, progress.TotalBytes)
	}
	return n, err
}

func (s *Service) beginInstall(version string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.applying {
		return ErrBusy
	}
	s.applying = true
	s.progress = Progress{Stage: "checking", Version: version}
	return nil
}

func (s *Service) lockInstallation(path string) (string, error) {
	path, hold, err := lockBundle(path)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	s.install = hold
	s.mu.Unlock()
	return path, nil
}

// A successful installation stays locked until the old engine exits. Its
// cached offer must stay hidden while the new app starts.
func (s *Service) finishInstall(err error) {
	if err == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.install.Unlock()
	s.install = nil
	s.applying = false
	s.progress.Stage = "error"
	s.progress.Error = err.Error()
}

func (s *Service) downloadForInstall(ctx context.Context, offer *Offer, dest string, job *HostJob) error {
	if err := s.setStage("downloading", job); err != nil {
		return err
	}
	if err := s.download(ctx, offer, dest, job); err != nil {
		return err
	}
	return s.setStage("installing", job)
}
