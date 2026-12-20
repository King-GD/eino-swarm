package update

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/lease"
)

// TemporaryMacApp is the check reason and install error code for a copy
// that cannot be updated in place.
const TemporaryMacApp = "temporary_mac_app"

var ErrTemporaryMacApp = errors.New("This temporary copy cannot be updated. Quit and open the app from Applications. If it is missing, drag the downloaded app there first.")

// Capture the running build once. After a swap, statting os.Executable again
// would identify the replacement even in the process that is still exiting.
type macHost struct {
	service *Service
	app     string
	running lease.Build
	ready   func() bool
	windows func() []int
	offered atomic.Pointer[Offer]
}

type macAttempt struct {
	*macHost
	job *HostJob
}

type macRestart struct {
	Target lease.Build `json:"target"`
	At     time.Time   `json:"at"`
}

// MacHostOptions reuses the installed desktop updater for paired phones.
// A closed window does not prevent a still-connected engine from relaunching.
func (s *Service) MacHostOptions(ready func() bool, windows func() []int) (HostUpdateOptions, bool) {
	current := Canonical(s.Current)
	if s.os() != "darwin" || archFor("darwin", s.arch()) == "" || current == "" || !filepath.IsAbs(s.DataDir) {
		return HostUpdateOptions{}, false
	}
	app, err := s.macUpdateBundle()
	if err != nil {
		return HostUpdateOptions{}, false
	}
	m := &macHost{service: s, app: app, running: lease.BuildAt(macBinary(app), current), ready: ready, windows: windows}
	if !m.installed() {
		return HostUpdateOptions{}, false
	}
	return HostUpdateOptions{
		Eligible:  func() bool { return ready() && m.installed() },
		Check:     m.check,
		Install:   m.install,
		reconcile: m.reconcile,
	}, true
}

func (s *Service) macUpdateBundle() (string, error) {
	exe, err := s.executable()
	if err != nil {
		return "", err
	}
	app, err := InstalledApp(exe)
	if err != nil || !filepath.IsAbs(exe) || macBinary(app) != exe {
		return "", errNotInstalled
	}
	return bundlePath(app)
}

func macBinary(app string) string {
	return filepath.Join(app, "Contents", "MacOS", "zwai")
}

// Never replace a go-run bundle, a renderer recovery copy or a translocated
// application. Check the resolved path, including aliases of these directories.
func temporaryMacApp(app string) bool {
	if strings.Contains(filepath.ToSlash(app), "/AppTranslocation/") {
		return true
	}
	parent := filepath.Dir(app)
	if strings.HasPrefix(filepath.Base(parent), "desktop-recovery-") {
		return true
	}
	root := filepath.Dir(parent)
	return filepath.Base(root) == "bundles" && filepath.Base(filepath.Dir(root)) == "zwai"
}

func (m *macHost) installed() bool {
	exe := macBinary(m.app)
	file, err := os.Lstat(exe)
	return err == nil && file.Mode().IsRegular() && file.Mode().Perm()&0111 != 0 &&
		m.running.Ino != 0 && lease.BuildAt(exe, m.running.Version) == m.running
}

func (m *macHost) check(ctx context.Context, fresh bool) Result {
	result := m.service.Check(ctx, fresh)
	if result.Status == "available" {
		if !verifiedMacOffer(result.Offer) {
			return Result{Current: result.Current, Status: "error", Message: "missing macOS release digest"}
		}
		m.offered.Store(result.Offer)
	}
	return result
}

func verifiedMacOffer(offer *Offer) bool {
	return offer != nil && !offer.DownloadOnly && verifiedHostDigest(offer.digest)
}

func (m *macHost) install(ctx context.Context, job *HostJob) error {
	return m.service.apply(ctx, job.Snapshot().Version, m.windows, &macAttempt{macHost: m, job: job})
}

func (m *macHost) accepts(offer *Offer) bool {
	known := m.offered.Load()
	return verifiedMacOffer(offer) && (known == nil || known.Version != offer.Version || known.digest == offer.digest)
}

func (m *macHost) verify(ctx context.Context, src, app, version string) error {
	verify := m.service.verifyMac
	if verify == nil {
		verify = verifyMacRelease
	}
	if err := verify(ctx, src, version, m.service.arch()); err != nil {
		return err
	}
	if !m.ready() || app != m.app || !m.installed() {
		return errors.New("the running Mac installation is no longer available")
	}
	// The desktop swap uses these two temporary names. A remote request
	// must not discard an earlier recovery copy or unrelated directory.
	for _, suffix := range []string{".previous", ".incoming"} {
		if _, err := os.Lstat(app + suffix); !errors.Is(err, os.ErrNotExist) {
			return errors.New("the Mac installation has an existing backup or incoming bundle")
		}
	}
	return nil
}

// Record the installed inode before open can cause an engine handoff. A failed
// write still permits rollback, while a lost launch reply stays uncertain.
func (a *macAttempt) recordTarget(app, version string) error {
	build := lease.BuildAt(macBinary(app), version)
	if build.Ino == 0 {
		return errBadArchive
	}
	a.job.mu.Lock()
	defer a.job.mu.Unlock()
	return a.job.saveLocked("pending", nil, &macRestart{Target: build, At: a.service.now()}, nil)
}

// The host service serializes this readback with starts and replays. Only a
// ready engine running the exact installed file can finish the operation.
func (m *macHost) reconcile(job *HostJob) (HostUpdate, error) {
	info := job.Snapshot()
	if job.mac == nil {
		return HostUpdate{}, errors.New("missing Mac restart identity")
	}
	target := job.mac.Target
	if target.Ino == 0 || target.Version != info.Version || job.mac.At.IsZero() {
		return HostUpdate{}, errors.New("invalid Mac restart identity")
	}
	if target != m.running {
		if m.service.Progress().Stage == "restarting" {
			info.Stage = "restarting"
			if m.service.now().Sub(job.mac.At) >= time.Minute {
				info.Stage = "pending"
				info.Error = "Open the updated app on your Mac to finish restarting."
			}
			return info, nil
		}
		info.Stage = "failed"
		info.Error = "The Mac started a different copy of the app. Check for updates again."
		return info, nil
	}
	if !m.ready() {
		info.Stage = "restoring"
		return info, nil
	}
	if err := job.SetStage("completed"); err != nil {
		return HostUpdate{}, err
	}
	return job.Snapshot(), nil
}
