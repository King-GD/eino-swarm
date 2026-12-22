package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"debug/pe"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/atomicfile"
	"github.com/LubyRuffy/eino-swarm/internal/lease"
)

type windowsFixture struct {
	service                   *Service
	exe                       string
	original, next, archive   []byte
	doc                       releaseDoc
	checks, downloads, opened atomic.Int32
	ready                     atomic.Bool
}

func newWindowsFixture(t *testing.T, arch string) *windowsFixture {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "Installed app 应用")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	f := &windowsFixture{exe: filepath.Join(dir, "zwai.exe"), doc: windowsRelease("1.2.4", arch)}
	f.ready.Store(true)
	f.original = windowsPE(t, arch, pe.IMAGE_SUBSYSTEM_WINDOWS_GUI, "1.2.3")
	f.next = windowsPE(t, arch, pe.IMAGE_SUBSYSTEM_WINDOWS_GUI, "1.2.4")
	if err := os.WriteFile(f.exe, f.original, 0755); err != nil {
		t.Fatal(err)
	}
	f.archive = windowsArchive(t, f.next, 0755, "zwai.exe")
	f.doc.Assets[0].Digest = fmt.Sprintf("sha256:%x", sha256.Sum256(f.archive))
	f.service = &Service{OS: "windows", Arch: arch, Mock: true, Current: "v1.2.3", DataDir: filepath.Join(root, "profiles", "A B"),
		Exe: func() (string, error) { return f.exe, nil },
		Fetch: func(ctx context.Context, url string) (*http.Response, error) {
			if url == LatestURL() {
				f.checks.Add(1)
				data, err := json.Marshal(f.doc)
				return jsonResponse(string(data)), err
			}
			if url != f.doc.Assets[0].URL {
				return nil, fmt.Errorf("unexpected URL: %s", url)
			}
			f.downloads.Add(1)
			return &http.Response{StatusCode: 200, ContentLength: int64(len(f.archive)), Body: io.NopCloser(bytes.NewReader(f.archive))}, nil
		},
		verifyWindowsVersion: func(ctx context.Context, path, version string) error {
			reader, err := atomicfile.Open(path)
			if err != nil {
				return err
			}
			defer reader.Close()
			body, err := io.ReadAll(reader)
			if err != nil || !bytes.Equal(body, f.next) || version != "1.2.4" || filepath.Dir(filepath.Dir(path)) != filepath.Dir(f.exe) {
				return errors.New("unexpected staged Windows executable")
			}
			return ctx.Err()
		},
		Open: func(path string) error {
			if path != f.exe {
				return fmt.Errorf("opened the wrong path %s", path)
			}
			f.opened.Add(1)
			return nil
		},
	}
	t.Cleanup(func() { f.service.install.Unlock() })
	return f
}

func (f *windowsFixture) options(t *testing.T, s *Service) HostUpdateOptions {
	t.Helper()
	opts, ok := s.DesktopHostOptions(f.ready.Load, func() []int { t.Error("installer requested unverified desktop PIDs"); return nil })
	if !ok || opts.Protected {
		t.Fatalf("installed Windows host: %v, protected trial: %v", ok, opts.Protected)
	}
	return opts
}

func (f *windowsFixture) host(t *testing.T, s *Service) *HostService {
	t.Helper()
	h := NewHostService(t.Context(), s.DataDir, s.Current, f.options(t, s), func() (func(), error) { return func() {}, nil }, slog.New(slog.DiscardHandler))
	t.Cleanup(h.Close)
	return h
}

func (f *windowsFixture) nextEngine(exe string) *Service {
	return &Service{OS: "windows", Arch: f.service.Arch, Current: "1.2.4", DataDir: f.service.DataDir, Exe: func() (string, error) { return exe, nil }}
}

func (f *windowsFixture) installJob(t *testing.T) (HostUpdateOptions, *HostJob) {
	t.Helper()
	opts := f.options(t, f.service)
	if got := opts.Check(t.Context(), true); got.Status != "available" || got.Offer == nil || got.Offer.Version != "1.2.4" {
		t.Fatalf("paired check: %+v", got)
	}
	path, err := hostJobPath(f.service.DataDir, firstHostOperation)
	if err != nil {
		t.Fatal(err)
	}
	return opts, &HostJob{path: path, info: HostUpdate{OperationID: firstHostOperation, Version: "1.2.4", Stage: "checking"}}
}

func windowsStatus(t *testing.T, h *HostService, stage string) HostUpdate {
	t.Helper()
	info, err := h.Status(firstHostOperation)
	if err != nil || info.Stage != stage || info.Version != "1.2.4" {
		t.Fatalf("want %s: %+v, %v", stage, info, err)
	}
	return info
}

func checkWindowsBytes(t *testing.T, path string, want []byte) {
	t.Helper()
	file, err := atomicfile.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	body, err := io.ReadAll(file)
	if err != nil || !bytes.Equal(body, want) {
		t.Fatalf("wrong file %s, bytes=%d, err=%v", path, len(body), err)
	}
}

func TestPairedWindowsRequiresConfirmationAndExactReadyReplacement(t *testing.T) {
	for _, arch := range []string{"amd64", "arm64"} {
		t.Run(arch, func(t *testing.T) {
			f := newWindowsFixture(t, arch)
			s := f.service
			now := time.Now()
			s.Now = func() time.Time { return now }
			h := f.host(t, s)
			if !h.Supported() {
				t.Fatal("installed release not supported")
			}
			for _, fresh := range []bool{false, true} {
				r := h.Check(t.Context(), fresh)
				if r.Status != "available" || r.Current != "1.2.3" || r.Offer.Version != "1.2.4" || !r.Offer.DownloadOnly {
					t.Fatalf("Windows desktop checks lost their manual download: %+v", r)
				}
			}
			if err := s.Apply(t.Context(), "1.2.4", nil); err == nil || f.downloads.Load() != 0 || f.opened.Load() != 0 {
				t.Fatal("desktop applied a phone-only update")
			}
			open := s.Open
			s.Open = func(path string) error {
				j, err := OpenHostJob(s.DataDir, firstHostOperation)
				if err != nil || j.windows == nil || j.mac != nil || j.Snapshot().Stage != "pending" || !matchesWindowsFile(path, j.windows.Target) || !matchesWindowsFile(f.exe+".previous-"+firstHostOperation, j.windows.Previous) {
					return errors.New("launch preceded exact durable image identities")
				}
				return open(path)
			}
			if got := s.desktopArgs(); !reflect.DeepEqual(got, []string{"desktop", "--data-dir", s.DataDir, "--mock"}) {
				t.Fatalf("desktop arguments: %q", got)
			}
			start := func() (HostUpdate, error) {
				return h.StartFor(firstHostOperation, "1.2.4", "paired", func() bool { return true })
			}
			ack, err := start()
			if err != nil || ack.Stage != "checking" {
				t.Fatalf("ack: %+v %v", ack, err)
			}
			<-h.done
			receipt := windowsStatus(t, h, "restarting")
			if receipt.DownloadedBytes != int64(len(f.archive)) || receipt.TotalBytes != receipt.DownloadedBytes || h.Supported() {
				t.Fatalf("wrong download receipt or old engine still eligible: %+v", receipt)
			}
			if got := s.Progress(); got.Stage != "restarting" || got.RestartVersion != "1.2.4" {
				t.Fatalf("desktop cannot follow the paired launch: %+v", got)
			}
			public, err := json.Marshal(receipt)
			if err != nil || bytes.Contains(public, []byte("zwai.exe")) || bytes.Contains(public, []byte("restart\"")) {
				t.Fatalf("leaked installation identity %s: %v", public, err)
			}
			checkWindowsBytes(t, f.exe, f.next)
			backup := f.exe + ".previous-" + firstHostOperation
			checkWindowsBytes(t, backup, f.original)
			now = now.Add(2 * time.Minute)
			if got := windowsStatus(t, h, "pending"); got.Error == "" {
				t.Fatal("no explanation when the replacement has not connected")
			}
			if got := s.Progress(); got.Stage != "pending" || got.RestartVersion != "1.2.4" {
				t.Fatalf("open desktop cannot recover from the paired launch: %+v", got)
			}
			if got := s.CheckWindowsDesktop(t.Context(), true); got.Status != "pending" || got.RestartVersion != "1.2.4" || got.Offer != nil {
				t.Fatalf("reloaded desktop cannot recover from the paired launch: %+v", got)
			}
			if _, _, err := lockBundle(f.exe); !errors.Is(err, ErrBusy) {
				t.Fatalf("lost cross-engine install lock: %v", err)
			}
			h.Close()
			s.install.Unlock()
			s.install = nil
			// A copied image at the same canonical path is a different installation.
			saved := f.exe + ".saved"
			if err := os.Rename(f.exe, saved); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(f.exe, f.next, 0755); err != nil {
				t.Fatal(err)
			}
			other := f.host(t, f.nextEngine(f.exe))
			if got := windowsStatus(t, other, "failed"); got.Error == "" {
				t.Fatal("no identity mismatch explanation")
			}
			checkWindowsBytes(t, backup, f.original)
			if err := os.Remove(f.exe); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(saved, f.exe); err != nil {
				t.Fatal(err)
			}
			f.ready.Store(false)
			replacement := f.host(t, f.nextEngine(f.exe))
			windowsStatus(t, replacement, "restoring")
			checkWindowsBytes(t, backup, f.original)
			f.ready.Store(true)
			done := windowsStatus(t, replacement, "completed")
			if _, err := os.Lstat(backup); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("old executable remains: %v", err)
			}
			if replay, err := replacement.Start(firstHostOperation, done.Version, func() bool { return false }); err != nil || replay != done || f.opened.Load() != 1 || f.downloads.Load() != 1 || f.checks.Load() != 3 {
				t.Fatalf("unexpected replay: %+v %v, launches=%d downloads=%d checks=%d", replay, err, f.opened.Load(), f.downloads.Load(), f.checks.Load())
			}
		})
	}
}

func TestPairedWindowsRequiresAnInstalledGUIRelease(t *testing.T) {
	f := newWindowsFixture(t, "arm64")
	for _, change := range []func(*Service){
		func(s *Service) { s.OS = "linux" }, func(s *Service) { s.Arch = "386" }, func(s *Service) { s.Current = "dev" },
		func(s *Service) { s.DataDir = "relative" }, func(s *Service) { s.Arch = "amd64" },
		func(s *Service) { s.Exe = func() (string, error) { return "", os.ErrNotExist } },
		func(s *Service) { s.Exe = func() (string, error) { return "zwai.exe", nil } },
		func(s *Service) { s.Exe = func() (string, error) { return f.exe + ".other", nil } },
	} {
		s := f.nextEngine(f.exe)
		change(s)
		if _, ok := s.DesktopHostOptions(f.ready.Load, nil); ok {
			t.Fatal("accepted unsupported host")
		}
	}
	opts := f.options(t, f.service)
	f.ready.Store(false)
	if opts.Eligible() {
		t.Fatal("restoring host can install")
	}
	f.ready.Store(true)
	if err := os.Rename(f.exe, f.exe+".moved"); err != nil {
		t.Fatal(err)
	}
	if opts.Eligible() || windowsBuildAt(f.exe, "1.2.3").Ino != 0 {
		t.Fatal("missing executable is still eligible")
	}
	if err := os.WriteFile(f.exe, f.original, 0755); err != nil {
		t.Fatal(err)
	}
	if opts.Eligible() {
		t.Fatal("a new file stole the running identity")
	}
	f.service.Open = nil
	if err := f.service.openWindows(f.exe + ".absent"); err == nil {
		t.Fatal("started a missing executable")
	}
	if matchesWindowsFile(f.exe, lease.Build{}) {
		t.Fatal("accepted an empty identity")
	}
}

func TestPairedWindowsRefusesMissingAndChangedDigests(t *testing.T) {
	for _, digest := range []string{"", "sha256:bad", "sha256:" + strings.Repeat("x", 64), "sha1:" + strings.Repeat("a", 64)} {
		f := newWindowsFixture(t, "amd64")
		f.doc.Assets[0].Digest = digest
		h := f.host(t, f.service)
		r := h.Check(t.Context(), true)
		if r.Status != "error" || r.Offer != nil || r.Message == "" || f.downloads.Load() != 0 {
			t.Fatalf("offered an unverified download: %+v", r)
		}
	}
	for _, mode := range []string{"missing check", "changed digest", "changed version", "tampered zip", "bad PE", "different version", "cancel", "changed install", "staged image changed", "not ready", "backup collision", "write receipt", "launch failure"} {
		t.Run(mode, func(t *testing.T) {
			f := newWindowsFixture(t, "amd64")
			s := f.service
			if mode == "bad PE" {
				f.archive = windowsArchive(t, []byte("MZ"), 0755, "zwai.exe")
				f.doc.Assets[0].Digest = fmt.Sprintf("sha256:%x", sha256.Sum256(f.archive))
			}
			opts, job := f.installJob(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			backup := f.exe + ".previous-" + firstHostOperation
			switch mode {
			case "missing check":
				opts = f.options(t, s)
			case "changed digest":
				f.doc.Assets[0].Digest = "sha256:" + strings.Repeat("b", 64)
			case "changed version":
				f.doc = windowsRelease("1.2.5", "amd64")
			case "tampered zip":
				f.archive[len(f.archive)-1] ^= 1
			case "different version":
				s.verifyWindowsVersion = func(context.Context, string, string) error { return errors.New("version mismatch") }
			case "cancel":
				s.verifyWindowsVersion = func(context.Context, string, string) error { cancel(); return nil }
			case "changed install", "staged image changed", "write receipt", "not ready":
				s.verifyWindowsVersion = func(_ context.Context, path, _ string) error {
					if mode == "write receipt" {
						job.path = filepath.Join(f.exe, "unwritable")
						return nil
					}
					if mode == "not ready" {
						f.ready.Store(false)
						return nil
					}
					if mode == "changed install" {
						path = f.exe
					}
					if mode == "staged image changed" && runtime.GOOS == "windows" {
						if err := os.Rename(path, path+".original"); err == nil {
							t.Fatal("renamed protected staged executable")
						}
						if err := os.WriteFile(path, f.original, 0755); err == nil {
							t.Fatal("rewrote protected staged executable")
						}
						return errors.New("protected staged executable refused mutation")
					}
					if err := os.Rename(path, path+".original"); err != nil {
						t.Fatal(err)
					}
					return os.WriteFile(path, f.original, 0755)
				}
			case "backup collision":
				if err := os.WriteFile(backup, []byte("unrelated"), 0600); err != nil {
					t.Fatal(err)
				}
			case "launch failure":
				s.Open = func(string) error { return os.ErrPermission }
			}
			if err := opts.Install(ctx, job); err == nil {
				t.Fatal("unsafe installation succeeded")
			}
			if s.applying || s.install != nil || s.Progress().Stage != "error" || f.opened.Load() != 0 {
				t.Fatalf("installer remained active: %+v", s.Progress())
			}
			if (mode == "missing check" || strings.HasPrefix(mode, "changed ") && mode != "changed install") && f.downloads.Load() != 0 {
				t.Fatal("downloaded a changed release")
			}
			checkWindowsBytes(t, f.exe, f.original)
			if mode == "backup collision" {
				checkWindowsBytes(t, backup, []byte("unrelated"))
			}
			if mode == "launch failure" && !opts.Eligible() {
				t.Fatal("failed launch did not restore the running file identity")
			}
		})
	}
}
