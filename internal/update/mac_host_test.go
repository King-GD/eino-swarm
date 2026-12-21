//go:build unix

package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func macFixture(t *testing.T) (*Service, string, []byte, string) {
	t.Helper()
	s, bin := recoveryService(t)
	s.DataDir = t.TempDir()
	res, err := s.Fetch(t.Context(), "asset")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	archive, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("sha256:%x", sha256.Sum256(archive))
	doc := macFixtureDoc(digest)
	s.Fetch = func(_ context.Context, url string) (*http.Response, error) {
		if url == LatestURL() {
			return jsonResponse(doc), nil
		}
		if url != "https://github.com/"+ReleaseRepo+"/releases/download/v1.2.4/"+DarwinAssetName("1.2.4", "arm64") {
			return nil, fmt.Errorf("unexpected update request: %s", url)
		}
		return &http.Response{StatusCode: 200, ContentLength: int64(len(archive)), Body: io.NopCloser(bytes.NewReader(archive))}, nil
	}
	s.verifyMac = func(ctx context.Context, app, version, arch string) error {
		data, err := os.ReadFile(macBinary(app))
		if err != nil || string(data) != "new" || version != "1.2.4" || arch != "arm64" {
			return errors.New("incorrect staged executable, version or architecture")
		}
		return ctx.Err()
	}
	return s, bin, archive, digest
}

func macFixtureDoc(digest string) string {
	return strings.Replace(releaseJSON("1.2.4", false, false), `"assets":[{`, `"assets":[{"digest":"`+digest+`",`, 1)
}

func macService(t *testing.T, s *Service, ready func() bool, windows func() []int) *HostService {
	t.Helper()
	opts, ok := s.MacHostOptions(ready, windows)
	if !ok {
		t.Fatal("installed Mac did not bind the updater")
	}
	host := NewHostService(t.Context(), s.DataDir, s.Current, opts,
		func() (func(), error) { return func() {}, nil }, slog.New(slog.DiscardHandler))
	t.Cleanup(host.Close)
	return host
}

func authorizedMac() bool { return true }
func noMacWindows() []int { return nil }

func startMac(t *testing.T, host *HostService, id string) {
	t.Helper()
	got, err := host.StartFor(id, "1.2.4", "paired-device", authorizedMac)
	if err != nil || got.Stage != "checking" || got.OperationID != id {
		t.Fatalf("phone start: %+v %v", got, err)
	}
}

func waitMac(t *testing.T, host *HostService, id, stage string) HostUpdate {
	t.Helper()
	select {
	case <-host.done:
	case <-time.After(5 * time.Second):
		t.Fatal("Mac installation did not finish")
	}
	return macStatus(t, host, id, stage)
}

func macStatus(t *testing.T, host *HostService, id, stage string) HostUpdate {
	t.Helper()
	got, err := host.Status(id)
	if err != nil || got.Stage != stage || got.OperationID != id || got.Version != "1.2.4" {
		t.Fatalf("expected %s: got %+v, %v", stage, got, err)
	}
	return got
}

func TestPairedMacTracksLiveBytesAndRequiresTheExactRestoredReplacement(t *testing.T) {
	s, bin, zip, _ := macFixture(t)
	now := time.Now()
	s.Now = func() time.Time { return now }
	reader, writer := io.Pipe()
	fetch := s.Fetch
	var checks, installs atomic.Int32
	s.Fetch = func(ctx context.Context, raw string) (*http.Response, error) {
		if raw == LatestURL() {
			checks.Add(1)
			return fetch(ctx, raw)
		}
		installs.Add(1)
		return &http.Response{StatusCode: 200, ContentLength: int64(len(zip)), Body: reader}, nil
	}
	var signalled []int
	s.Signal = func(pid int) { signalled = append(signalled, pid) }
	var attached atomic.Int32
	attached.Store(44)
	windows := func() []int { return []int{int(attached.Load()), 0, int(attached.Load()), -1, os.Getpid()} }
	resolvedBin, err := filepath.EvalSymlinks(bin)
	if err != nil {
		t.Fatal(err)
	}
	s.Open = func(app string) error {
		receipt, err := OpenHostJob(s.DataDir, firstHostOperation)
		if err != nil || receipt.mac == nil || receipt.Snapshot().Stage != "pending" ||
			macBinary(app) != resolvedBin || s.Progress().Stage != "installing" || len(signalled) > 0 {
			return errors.New("launch preceded identity recording or followed window shutdown")
		}
		return nil
	}
	host := macService(t, s, authorizedMac, windows)
	t.Cleanup(func() { _ = writer.Close() })
	t.Cleanup(func() { _ = reader.Close() })
	for _, fresh := range []bool{false, false, true} {
		got := host.Check(t.Context(), fresh)
		if got.Status != "available" || got.Current != "1.2.3" || got.Offer.Version != "1.2.4" {
			t.Fatalf("Mac offer: %+v", got)
		}
	}
	if checks.Load() != 2 || installs.Load() != 0 {
		t.Fatal("an automatic check ignored the cache or started installation")
	}
	startMac(t, host, firstHostOperation)
	if _, err := writer.Write(zip[:19]); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		progress := macStatus(t, host, firstHostOperation, "downloading")
		if progress.DownloadedBytes == 19 && progress.TotalBytes == int64(len(zip)) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no live download counters: %+v", progress)
		}
		time.Sleep(time.Millisecond)
	}
	if err := s.Apply(t.Context(), "1.2.4", nil); !errors.Is(err, ErrBusy) {
		t.Fatalf("desktop replaced a phone installation: %v", err)
	}
	if _, err := host.Start(secondHostOperation, "1.2.4", authorizedMac); !errors.Is(err, ErrBusy) {
		t.Fatalf("second phone replaced an existing installation: %v", err)
	}
	if replay, err := host.Start(firstHostOperation, "1.2.4", authorizedMac); err != nil || replay.DownloadedBytes != 19 {
		t.Fatalf("same operation should report progress: %+v %v", replay, err)
	}
	attached.Store(55)
	if _, err := writer.Write(zip[19:]); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	done := waitMac(t, host, firstHostOperation, "restarting")
	if done.DownloadedBytes != int64(len(zip)) || done.TotalBytes != done.DownloadedBytes ||
		len(signalled) != 1 || signalled[0] != 55 || checks.Load() != 3 || installs.Load() != 1 {
		t.Fatalf("download/launch: %+v, signals=%v, checks=%d, installs=%d", done, signalled, checks.Load(), installs.Load())
	}
	assertInstalledBytes(t, bin, "new")
	if host.Supported() {
		t.Fatal("old process still offered its replaced installation")
	}
	// The phone has handed off to LaunchServices. An old window may
	// still check its own service before the successor takes over.
	for _, fresh := range []bool{false, true} {
		got := s.Check(t.Context(), fresh)
		if got.Status != "restarting" || got.Offer != nil || got.Current != s.Current || checks.Load() != 3 {
			t.Errorf("old window fresh=%t: %+v checks=%d", fresh, got, checks.Load())
		}
	}
	now = now.Add(2 * time.Minute)
	if got := macStatus(t, host, firstHostOperation, "pending"); got.Error == "" {
		t.Fatal("no explanation when the old process has not been replaced")
	}
	host.Close()
	s.install.Release()

	// A different release copy can have the same version, path suffix and
	// data directory. It is not proof that the confirmed archive took over.
	other, _, _, _ := macFixture(t)
	other.Current, other.DataDir = "1.2.4", s.DataDir
	wrong := macService(t, other, authorizedMac, noMacWindows)
	macStatus(t, wrong, firstHostOperation, "failed")
	wrong.Close()

	next := &Service{OS: s.OS, Arch: s.Arch, Current: "1.2.4", DataDir: s.DataDir, Exe: s.Exe}
	ready := false
	successor := macService(t, next, func() bool { return ready }, noMacWindows)
	macStatus(t, successor, firstHostOperation, "restoring")
	ready = true
	finished := macStatus(t, successor, firstHostOperation, "completed")
	next.Fetch = fetch
	if got := next.Check(t.Context(), false); got.Status != "current" || got.Offer != nil {
		t.Fatalf("new window after phone completion: %+v", got)
	}
	wire, err := json.Marshal(finished)
	if err != nil || strings.Contains(string(wire), "mac_restart") || strings.Contains(string(wire), "Ino") ||
		strings.Contains(string(wire), s.DataDir) || finished.DownloadedBytes != done.DownloadedBytes {
		t.Fatalf("public receipt: %s, %v", wire, err)
	}
	receipt, err := OpenHostJob(s.DataDir, firstHostOperation)
	if err != nil || receipt.Snapshot() != finished {
		t.Fatalf("final result was not durable: %+v, %v", receipt, err)
	}
	if replay, err := successor.Start(firstHostOperation, "1.2.4", authorizedMac); err != nil || replay != finished {
		t.Fatalf("replayed confirmation did not retain completion: %+v %v", replay, err)
	}
}

func TestPairedMacRefusesNonInstalledAndTransientBundles(t *testing.T) {
	s, bin, _, _ := macFixture(t)
	for _, tc := range []struct{ name, os, arch, version, exe string }{
		{"linux", "linux", "arm64", "1.2.3", bin},
		{"windows", "windows", "amd64", "1.2.3", bin},
		{"development", "darwin", "arm64", "dev", bin},
		{"wrong cpu", "darwin", "386", "1.2.3", bin},
		{"loose binary", "darwin", "arm64", "1.2.3", filepath.Join(t.TempDir(), "zwai")},
		{"missing", "darwin", "arm64", "1.2.3", macBinary(filepath.Join(t.TempDir(), "missing.app"))},
		{"relative", "darwin", "arm64", "1.2.3", macBinary("zwai.app")},
		{"unavailable", "darwin", "arm64", "1.2.3", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exe := func() (string, error) {
				if tc.exe == "" {
					return "", os.ErrPermission
				}
				return tc.exe, nil
			}
			svc := Service{DataDir: s.DataDir, OS: tc.os, Arch: tc.arch, Current: tc.version, Exe: exe}
			if _, ok := svc.MacHostOptions(authorizedMac, noMacWindows); ok {
				t.Fatal("non-installed desktop admitted")
			}
		})
	}
	for _, dir := range []string{"zwai/bundles/abc", "zwai/desktop-recovery-123", "AppTranslocation/abc/d"} {
		root := t.TempDir()
		exe := macBinary(filepath.Join(root, dir, "zwai.app"))
		if err := os.MkdirAll(filepath.Dir(exe), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(exe, []byte("run"), 0755); err != nil {
			t.Fatal(err)
		}
		alias := filepath.Join(root, "Alias.app")
		if err := os.Symlink(filepath.Join(root, dir, "zwai.app"), alias); err != nil {
			t.Fatal(err)
		}
		s.Exe = func() (string, error) { return macBinary(alias), nil }
		if _, ok := s.MacHostOptions(authorizedMac, noMacWindows); ok {
			t.Fatalf("transient bundle through alias admitted: %s", dir)
		}
	}
}

func TestPairedMacRejectsUnverifiedReleasesAndLeavesTheInstalledAppAlone(t *testing.T) {
	for _, name := range []string{"digest missing", "digest invalid", "digest changed", "damaged zip", "length", "unknown total", "invalid signature", "transfer started", "bundle replaced", "backup present", "incoming present", "context stopped"} {
		t.Run(name, func(t *testing.T) {
			s, bin, payload, digest := macFixture(t)
			ready := true
			var opens, signals atomic.Int32
			s.Open = func(string) error { opens.Add(1); return nil }
			s.Signal = func(int) { signals.Add(1) }
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			opts, ok := s.MacHostOptions(func() bool { return ready }, func() []int { return []int{33} })
			if !ok {
				t.Fatal("no Mac service")
			}
			host := NewHostService(ctx, s.DataDir, s.Current, opts, func() (func(), error) { return func() {}, nil }, slog.New(slog.DiscardHandler))
			t.Cleanup(host.Close)
			if got := host.Check(t.Context(), true); got.Status != "available" {
				t.Fatalf("original offer: %+v", got)
			}
			fetch := s.Fetch
			stageDir, _ := InstalledApp(bin)
			var retained string
			want := "old"
			switch name {
			case "digest missing", "digest invalid", "digest changed":
				bad := map[string]string{"digest missing": "", "digest invalid": "sha256:" + strings.Repeat("g", 64), "digest changed": "sha256:" + strings.Repeat("b", 64)}[name]
				s.Fetch = func(context.Context, string) (*http.Response, error) { return jsonResponse(macFixtureDoc(bad)), nil }
				if name != "digest changed" {
					if got := host.Check(t.Context(), true); got.Status != "error" || got.Offer != nil || strings.Contains(got.Message, "Linux") {
						t.Fatalf("bad offer sent to phone: %+v", got)
					}
				}
			case "damaged zip", "length", "unknown total":
				s.Fetch = func(ctx context.Context, url string) (*http.Response, error) {
					if url == LatestURL() {
						return jsonResponse(macFixtureDoc(digest)), nil
					}
					res, err := fetch(ctx, url)
					if err != nil {
						return res, err
					}
					switch name {
					case "damaged zip":
						payload[len(payload)-1] ^= 1
					case "length":
						res.ContentLength++
					case "unknown total":
						res.ContentLength = -1
					}
					return res, nil
				}
			case "invalid signature":
				s.verifyMac = func(context.Context, string, string, string) error { return errors.New("private signature diagnostic") }
			case "transfer started", "bundle replaced", "context stopped":
				if name == "bundle replaced" {
					want = "different"
				}
				s.verifyMac = func(context.Context, string, string, string) error {
					switch name {
					case "transfer started":
						ready = false
					case "context stopped":
						cancel()
					case "bundle replaced":
						if err := os.Rename(bin, bin+".old"); err != nil {
							return err
						}
						return os.WriteFile(bin, []byte("different"), 0755)
					}
					return nil
				}
			case "backup present", "incoming present":
				retained = stageDir + ".previous"
				if name == "incoming present" {
					retained = stageDir + ".incoming"
				}
				if err := os.WriteFile(retained, []byte("unrelated"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			startMac(t, host, firstHostOperation)
			if name == "unknown total" {
				got := waitMac(t, host, firstHostOperation, "restarting")
				if got.TotalBytes != 0 || got.DownloadedBytes != int64(len(payload)) {
					t.Fatalf("fabricated size: %+v", got)
				}
				return
			}
			got := waitMac(t, host, firstHostOperation, "failed")
			if got.Error == "" || strings.Contains(got.Error, "private") || strings.Contains(got.Error, "Linux") ||
				opens.Load() != 0 || signals.Load() != 0 {
				t.Fatalf("unexpected install: %+v opens %d signals %d", got, opens.Load(), signals.Load())
			}
			assertInstalledBytes(t, bin, want)
			if retained != "" {
				assertInstalledBytes(t, retained, "unrelated")
			}
		})
	}
}

func TestPairedMacRestoresAfterLaunchRefusalAndAllowsOnlyAnExplicitNewAttempt(t *testing.T) {
	s, bin, _, _ := macFixture(t)
	opens, signals := 0, 0
	s.Open = func(string) error {
		opens++
		if opens == 1 {
			return errors.New("private launch error")
		}
		return nil
	}
	s.Signal = func(int) { signals++ }
	host := macService(t, s, authorizedMac, func() []int { return []int{41} })
	startMac(t, host, firstHostOperation)
	refusal := waitMac(t, host, firstHostOperation, "failed")
	assertInstalledBytes(t, bin, "old")
	if signals != 0 || strings.Contains(refusal.Error, "private") || !host.Supported() {
		t.Fatalf("old app lost after refusal: %+v", refusal)
	}
	if replay, err := host.Start(firstHostOperation, "1.2.4", authorizedMac); err != nil || replay != refusal || opens != 1 {
		t.Fatalf("failed operation retried automatically: %+v, %v", replay, err)
	}
	startMac(t, host, secondHostOperation)
	waitMac(t, host, secondHostOperation, "restarting")
	assertInstalledBytes(t, bin, "new")
	if signals != 1 || opens != 2 {
		t.Fatalf("opens=%d, signals=%d", opens, signals)
	}
}

func TestPairedMacRequiresOneExactReleaseAssetAndFallsBackAcrossPlatforms(t *testing.T) {
	for _, arch := range []string{"amd64", "arm64"} {
		s, _, _, digest := macFixture(t)
		s.Arch = arch
		doc := strings.ReplaceAll(macFixtureDoc(digest), "arm64", arch)
		var row releaseDoc
		if err := json.Unmarshal([]byte(doc), &row); err != nil {
			t.Fatal(err)
		}
		url := row.Assets[0].URL
		for _, u := range []string{strings.Replace(url, "/v1.2.4/", "/v1.2.3/", 1), url + "?mirror=1", strings.Replace(url, ReleaseRepo, "other/project", 1), url} {
			candidate := row
			candidate.Assets = []releaseAsset{{Name: row.Assets[0].Name, URL: u, Digest: digest}}
			if u == url {
				candidate.Assets = append(candidate.Assets, candidate.Assets[0])
			}
			if s.pickAsset("1.2.4", candidate) != nil {
				t.Fatalf("accepted mismatched or duplicate %s", u)
			}
		}
		s.Fetch = func(_ context.Context, url string) (*http.Response, error) {
			if url == LatestURL() {
				return jsonResponse(`{"tag_name":"v2.0.0","assets":[]}`), nil
			}
			return jsonResponse("[" + doc + "]"), nil
		}
		host := macService(t, s, authorizedMac, noMacWindows)
		if got := host.Check(t.Context(), true); got.Status != "available" || got.Offer.AssetURL != url || got.Offer.Version != "1.2.4" {
			t.Fatalf("no verified %s fallback: %+v", arch, got)
		}
	}
	if verifiedMacOffer(nil) || verifiedMacOffer(&Offer{DownloadOnly: true}) {
		t.Fatal("manual download offered as installer")
	}
}

func TestPairedMacRequiresDurableIdentityBeforeLaunchAndCompletion(t *testing.T) {
	s, bin, _, _ := macFixture(t)
	app, err := InstalledApp(bin)
	if err != nil {
		t.Fatal(err)
	}
	m := &macHost{service: s, app: app, ready: authorizedMac, windows: noMacWindows}
	job := &HostJob{path: filepath.Join(t.TempDir(), "receipt"), info: HostUpdate{
		Version: "1.2.4", OperationID: firstHostOperation, Stage: "installing",
	}}
	attempt := &macAttempt{macHost: m, job: job}
	if err := attempt.recordTarget(filepath.Join(t.TempDir(), "missing.app"), job.info.Version); !errors.Is(err, errBadArchive) {
		t.Fatalf("a missing target was recorded: %v", err)
	}
	if err := attempt.recordTarget(app, job.info.Version); err != nil {
		t.Fatal(err)
	}
	m.running = job.mac.Target
	job.mac.Target.Version = "9.9.9"
	if _, err := m.reconcile(job); err == nil {
		t.Fatal("a receipt for another version authorized completion")
	}
	job.mac.Target = m.running
	job.path = filepath.Join(bin, "unwritable")
	if _, err := m.reconcile(job); err == nil || job.Snapshot().Stage != "pending" {
		t.Fatal("uncommitted completion was visible")
	}
}

func TestPairedMacRollsBackIfTheInstalledIdentityCannotBeSaved(t *testing.T) {
	s, bin, _, _ := macFixture(t)
	s.Open = func(string) error { t.Fatal("launch without a receipt"); return nil }
	verify := s.verifyMac
	job := &HostJob{path: filepath.Join(t.TempDir(), "receipt"), info: HostUpdate{
		Version: "1.2.4", OperationID: firstHostOperation, Stage: "checking",
	}}
	s.verifyMac = func(ctx context.Context, staged, version, arch string) error {
		// Everything through staging succeeded. Force just the next receipt
		// write to fail, after the destination has changed.
		job.path = filepath.Join(bin, "unwritable")
		return verify(ctx, staged, version, arch)
	}
	options, ok := s.MacHostOptions(authorizedMac, noMacWindows)
	if !ok {
		t.Fatal("no installed app")
	}
	if err := options.Install(t.Context(), job); err == nil || job.mac != nil || job.Snapshot().Stage != "installing" {
		t.Fatalf("replacement was published without its identity: %+v %v", job.Snapshot(), err)
	}
	assertInstalledBytes(t, bin, "old")
}

func TestPairedMacDoesNotInterruptDesktopInstallation(t *testing.T) {
	s, bin, _, _ := macFixture(t)
	host := macService(t, s, authorizedMac, noMacWindows)
	fetch := s.Fetch
	entered, resume := make(chan struct{}), make(chan struct{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s.Fetch = func(ctx context.Context, raw string) (*http.Response, error) {
		if raw == LatestURL() {
			close(entered)
			select {
			case <-resume:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return fetch(ctx, raw)
	}
	done := make(chan error, 1)
	go func() { done <- s.Apply(ctx, "1.2.4", nil) }()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("desktop installer did not reach its metadata check")
	}
	startMac(t, host, firstHostOperation)
	refused := waitMac(t, host, firstHostOperation, "failed")
	if refused.Error != ErrBusy.Error() || s.Progress().Stage != "checking" {
		t.Fatalf("phone interrupted desktop update: %+v", refused)
	}
	assertInstalledBytes(t, bin, "old")
	close(resume)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	assertInstalledBytes(t, bin, "new")
}

// After LaunchServices accepts the app the old engine cannot safely undo
// the swap, even if the acknowledgement cannot be committed to disk.
func TestPairedMacRecoversTheRecordedTargetAfterALostLaunchAcknowledgement(t *testing.T) {
	s, bin, _, _ := macFixture(t)
	path, err := hostJobPath(s.DataDir, firstHostOperation)
	if err != nil {
		t.Fatal(err)
	}
	job := &HostJob{path: path, info: HostUpdate{
		Version: "1.2.4", OperationID: firstHostOperation, Stage: "checking",
	}}
	launched := 0
	s.Open = func(string) error {
		launched++
		job.path = filepath.Join(bin, "cannot-save-ack")
		return nil
	}
	opts, ok := s.MacHostOptions(authorizedMac, noMacWindows)
	if !ok {
		t.Fatal("no installed app")
	}
	if err := opts.Install(t.Context(), job); err != nil || launched != 1 || s.Progress().Stage != "restarting" {
		t.Fatalf("accepted app was rolled back: launches=%d %v", launched, err)
	}
	s.install.Release()
	assertInstalledBytes(t, bin, "new")
	readback, err := OpenHostJob(s.DataDir, firstHostOperation)
	if err != nil || readback.Snapshot().Stage != "pending" || readback.mac == nil {
		t.Fatalf("lost the pre-launch receipt: %v", err)
	}
	next := &Service{OS: s.OS, Arch: s.Arch, Current: "1.2.4", DataDir: s.DataDir, Exe: s.Exe}
	host := macService(t, next, authorizedMac, noMacWindows)
	macStatus(t, host, firstHostOperation, "completed")
}

func TestPairedMacStopsAtAnUnwritableStageBeforeChangingTheApp(t *testing.T) {
	for _, phase := range []string{"checking", "downloading"} {
		t.Run(phase, func(t *testing.T) {
			s, bin, _, _ := macFixture(t)
			s.Open = func(string) error { t.Fatal("launch without durable progress"); return nil }
			opts, ok := s.MacHostOptions(authorizedMac, noMacWindows)
			if !ok {
				t.Fatal("no installed app")
			}
			job := &HostJob{path: filepath.Join(t.TempDir(), "receipt"), info: HostUpdate{
				Version: "1.2.4", OperationID: firstHostOperation, Stage: "checking",
			}}
			fetch := s.Fetch
			s.Fetch = func(ctx context.Context, url string) (*http.Response, error) {
				if job.Snapshot().Stage == phase {
					job.path = filepath.Join(bin, "cannot-save-progress")
				}
				return fetch(ctx, url)
			}
			if err := opts.Install(t.Context(), job); err == nil || job.Snapshot().Stage != phase || s.Progress().Stage != "error" {
				t.Fatalf("installer ignored lost progress: %+v, %v", job.Snapshot(), err)
			}
			assertInstalledBytes(t, bin, "old")
		})
	}
}
