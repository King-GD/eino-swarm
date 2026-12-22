package update

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	maxZipBytes  = 512 << 20
	maxZipFiles  = 20000
	bundleMarker = ".app/Contents/MacOS/"
)

var (
	// ErrBusy means an update is installing or its new app is restarting.
	ErrBusy = errors.New("a desktop update is already in progress")

	errNotInstalled = errors.New("desktop updates replace an installed zwai.app")
	errNoAsset      = errors.New("this release has no macOS build")
	errBadArchive   = errors.New("the downloaded update is not a zwai.app")
)

// Apply downloads the offered version and swaps it over the running app.
// desktopPIDs are window processes to close after the new app is opened.
func (s *Service) Apply(ctx context.Context, version string, desktopPIDs []int) error {
	if s.os() == "windows" {
		return s.applyWindowsDesktop(ctx, version)
	}
	return s.apply(ctx, version, func() []int { return desktopPIDs }, nil)
}

// A phone and a local window share one reservation, bundle lock, download
// and rollback path. Only the phone needs a receipt across engine lifetimes.
func (s *Service) apply(ctx context.Context, version string, windows func() []int, phone *macAttempt) (err error) {
	want := Canonical(version)
	if want == "" {
		return errors.New("missing version")
	}
	if err := s.beginInstall(want); err != nil {
		return err
	}
	defer func() { s.finishInstall(err) }()
	result := s.Check(ctx, true)
	if result.Reason == TemporaryMacApp {
		return ErrTemporaryMacApp
	}
	if result.Status != "available" || result.Offer == nil || result.Offer.Version != want {
		if result.Message != "" {
			return errors.New(result.Message)
		}
		return errNoAsset
	}
	if phone != nil && !phone.accepts(result.Offer) {
		return errors.New("the confirmed macOS release is missing its digest or has changed")
	}
	exe, err := s.executable()
	if err != nil {
		return err
	}
	app, err := InstalledApp(exe)
	if err != nil {
		return err
	}
	app, err = s.lockInstallation(app)
	if err != nil {
		return err
	}
	var job *HostJob
	if phone != nil {
		job = phone.job
	}
	dir, err := os.MkdirTemp("", "zwai-update-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	zipPath := filepath.Join(dir, "update.zip")
	if err := s.downloadForInstall(ctx, result.Offer, zipPath, job); err != nil {
		return err
	}
	if err := unzipApp(zipPath, filepath.Join(dir, "unpack")); err != nil {
		return err
	}
	src := filepath.Join(dir, "unpack", "zwai.app")
	if phone != nil {
		if err := phone.verify(ctx, src, app, want); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := swapApp(src, app); err != nil {
		return err
	}
	if phone != nil {
		err = phone.recordTarget(app, want)
	}
	if err == nil {
		err = s.open(app)
	}
	if err != nil {
		launchErr := fmt.Errorf("launch updated desktop: %w", err)
		if restoreErr := restorePrevious(app); restoreErr != nil {
			return errors.Join(launchErr, fmt.Errorf("restore previous desktop: %w", restoreErr))
		}
		return launchErr
	}
	if err := s.setStage("restarting", job); err != nil {
		// LaunchServices has already accepted the new process. The durable
		// pending record is sufficient for the successor to finish readback.
		slog.Warn("could not record Mac launch acknowledgement", "err", err)
	}
	s.signal(windows())
	s.retirePrevious(app)
	return nil
}

func (s *Service) executable() (string, error) {
	if s.Exe != nil {
		return s.Exe()
	}
	return os.Executable()
}

func (s *Service) open(app string) error {
	if s.Open != nil {
		return s.Open(app)
	}
	return exec.Command("open", s.launcherArgs(app)...).Run()
}

func (s *Service) launcherArgs(app string) []string {
	return append([]string{"-n", app, "--args"}, s.desktopArgs()...)
}

func (s *Service) desktopArgs() []string {
	args := []string{"desktop"}
	if s.DataDir != "" {
		args = append(args, "--data-dir", s.DataDir)
	}
	if s.Mock {
		args = append(args, "--mock")
	}
	return args
}

func restorePrevious(app string) error {
	incoming := app + ".incoming"
	if err := os.Rename(app, incoming); err != nil {
		return err
	}
	if err := os.Rename(app+".previous", app); err != nil {
		// Keep the downloaded app reachable when the old bundle cannot be
		// restored, and report both failures if the second rename also fails.
		return errors.Join(err, os.Rename(incoming, app))
	}
	return os.RemoveAll(incoming)
}

func (s *Service) signal(pids []int) {
	fn := s.Signal
	if fn == nil {
		fn = signalPID
	}
	seen := map[int]bool{}
	for _, pid := range pids {
		// Native PID arguments are signed 32-bit even on a 64-bit host.
		// Truncating a larger JSON number can signal a whole process group.
		if pid <= 0 || pid > math.MaxInt32 || pid == os.Getpid() || seen[pid] {
			continue
		}
		seen[pid] = true
		fn(pid)
	}
}

func (s *Service) retirePrevious(app string) {
	s.schedulePreviousCleanup(app, os.Rename, os.WriteFile)
}

func (s *Service) schedulePreviousCleanup(app string, rename func(string, string) error, write func(string, []byte, os.FileMode) error) {
	previous := app + ".previous"
	if _, err := os.Stat(previous); err != nil {
		return
	}
	// The next engine may start another update after this engine exits. Its
	// backup must never be the target of this delayed cleanup.
	retired, err := os.MkdirTemp(filepath.Dir(app), "."+filepath.Base(app)+".previous-")
	if err != nil {
		return
	}
	if err := rename(previous, filepath.Join(retired, "zwai.app")); err != nil {
		_ = os.Remove(retired)
		return
	}
	script := fmt.Sprintf("#!/bin/sh\nwhile kill -0 %d 2>/dev/null; do sleep 0.2; done\nrm -rf %s\n", os.Getpid(), shellQuote(retired))
	path := filepath.Join(retired, "cleanup.sh")
	if err := write(path, []byte(script), 0o700); err != nil {
		return
	}
	spawn := s.Spawn
	if spawn == nil {
		spawn = spawnDetached
	}
	if err := spawn(path); err != nil {
		_ = os.Remove(path)
	}
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

func spawnDetached(script string) error {
	cmd := exec.Command("sh", script)
	return cmd.Start()
}

// InstalledApp is the zwai.app that contains this executable.
func InstalledApp(exe string) (string, error) {
	clean := filepath.Clean(exe)
	slash := filepath.ToSlash(clean)
	i := strings.Index(slash, bundleMarker)
	if i < 0 {
		return "", errNotInstalled
	}
	if filepath.Base(clean) != "zwai" {
		return "", errNotInstalled
	}
	return filepath.FromSlash(slash[:i] + ".app"), nil
}

func (s *Service) download(ctx context.Context, offer *Offer, dest string, phone *HostJob) error {
	out, err := s.downloadFile(ctx, offer, phone, func() (*os.File, error) {
		return os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	})
	if err != nil {
		return err
	}
	return out.Close()
}

// The caller may keep this exact staging handle open for archive extraction.
func (s *Service) downloadFile(ctx context.Context, offer *Offer, phone *HostJob, create func() (*os.File, error)) (_ *os.File, err error) {
	rawURL := offer.AssetURL
	if AllowedDownload(rawURL) == "" {
		return nil, errNoAsset
	}
	res, err := s.fetch(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		msg := githubMessage(raw)
		if msg == "" {
			msg = res.Status
		}
		return nil, errors.New(msg)
	}
	s.mu.Lock()
	if res.ContentLength > 0 {
		s.progress.TotalBytes = res.ContentLength
	}
	total := s.progress.TotalBytes
	s.mu.Unlock()
	if phone != nil {
		phone.ReportDownload(0, total)
	}
	out, err := create()
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			_ = out.Close()
		}
	}()
	sum := sha256.New()
	body := downloadReader{Reader: res.Body, service: s, phone: phone}
	n, err := io.Copy(io.MultiWriter(out, sum), io.LimitReader(body, maxZipBytes+1))
	if err != nil {
		return nil, err
	}
	if n > maxZipBytes {
		return nil, errors.New("the update is larger than this installer accepts")
	}
	if total > 0 && n != total {
		return nil, errors.New("the update size differs from its advertised length")
	}
	if offer.digest != "" && !strings.EqualFold(offer.digest, "sha256:"+hex.EncodeToString(sum.Sum(nil))) {
		return nil, errors.New("the archive does not match its release digest")
	}
	return out, nil
}

func unzipApp(zipPath, dest string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return errBadArchive
	}
	defer r.Close()
	if len(r.File) == 0 || len(r.File) > maxZipFiles {
		return errBadArchive
	}
	var wrote int64
	sawBin := false
	for _, f := range r.File {
		name := filepath.ToSlash(f.Name)
		if rejectedZipName(name) {
			return errBadArchive
		}
		target := filepath.Join(dest, filepath.FromSlash(name))
		rel, err := filepath.Rel(dest, target)
		if err != nil || strings.HasPrefix(rel, "..") {
			return errBadArchive
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := writeZipFile(f, target, &wrote); err != nil {
			return err
		}
		if name == "zwai.app/Contents/MacOS/zwai" {
			sawBin = true
			if err := os.Chmod(target, 0o755); err != nil {
				return err
			}
		}
	}
	if !sawBin {
		return errBadArchive
	}
	return nil
}

func rejectedZipName(name string) bool {
	if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, "../") {
		return true
	}
	return name != "zwai.app" && !strings.HasPrefix(name, "zwai.app/")
}

func writeZipFile(f *zip.File, target string, wrote *int64) error {
	in, err := f.Open()
	if err != nil {
		return errBadArchive
	}
	defer in.Close()
	out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	n, copyErr := io.Copy(out, io.LimitReader(in, maxZipBytes+1))
	closeErr := out.Close()
	*wrote += n
	if *wrote > maxZipBytes {
		return errors.New("the update is larger than this installer accepts")
	}
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

func swapApp(src, dest string) error {
	info, err := os.Stat(filepath.Join(src, "Contents", "MacOS", "zwai"))
	if err != nil || info.IsDir() {
		return errBadArchive
	}
	incoming := dest + ".incoming"
	previous := dest + ".previous"
	_ = os.RemoveAll(incoming)
	if err := copyTree(src, incoming); err != nil {
		_ = os.RemoveAll(incoming)
		return err
	}
	_ = os.RemoveAll(previous)
	if err := os.Rename(dest, previous); err != nil {
		_ = os.RemoveAll(incoming)
		return err
	}
	if err := os.Rename(incoming, dest); err != nil {
		_ = os.Rename(previous, dest)
		_ = os.RemoveAll(incoming)
		return err
	}
	return nil
}

func copyTree(src, dest string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dest, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return errBadArchive
		}
		return copyFile(path, target, info.Mode().Perm())
	})
}

func copyFile(src, dest string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}
