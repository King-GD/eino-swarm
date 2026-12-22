package update

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/lease"
)

func TestPairedWindowsReservationAndStagingRefuseExistingFiles(t *testing.T) {
	f := newWindowsFixture(t, "amd64")
	opts, job := f.installJob(t)
	s := f.service
	s.applying = true
	if err := opts.Install(t.Context(), job); !errors.Is(err, ErrBusy) || !s.applying {
		t.Fatalf("did not preserve another installer's reservation: %v", err)
	}
	s.applying = false
	_, held, err := lockBundle(f.exe)
	if err != nil {
		t.Fatal(err)
	}
	err = opts.Install(t.Context(), job)
	held.Unlock()
	if !errors.Is(err, ErrBusy) || s.applying || f.downloads.Load() != 0 {
		t.Fatalf("ignored cross-engine lock: %v", err)
	}
	f.ready.Store(false)
	if err := opts.Install(t.Context(), job); !errors.Is(err, ErrHostUpdateUnsupported) || f.downloads.Load() != 0 {
		t.Fatalf("accepted a restoring engine: %v", err)
	}
	f.ready.Store(true)
	// A lock-only reservation never owns a published engine record.
	record := filepath.Join(f.exe+".update-lock", "engine.json")
	if err := os.WriteFile(record, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	s.Open = func(string) error { return os.ErrPermission }
	if err := opts.Install(t.Context(), job); !errors.Is(err, os.ErrPermission) {
		t.Fatal(err)
	}
	checkWindowsBytes(t, record, []byte("keep"))
	dest := filepath.Join(t.TempDir(), "update.zip")
	if err := os.WriteFile(dest, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.download(t.Context(), opts.Check(t.Context(), true).Offer, dest, nil); !errors.Is(err, os.ErrExist) {
		t.Fatalf("truncated an occupied staging path: %v", err)
	}
	checkWindowsBytes(t, dest, []byte("original"))
}

func TestPairedWindowsExplainsUnwritableInstallWithoutDisclosingPath(t *testing.T) {
	f := newWindowsFixture(t, "arm64")
	h := f.host(t, f.service)
	if err := os.WriteFile(f.exe+".update-lock", []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	if result := h.Check(t.Context(), true); result.Status != "available" {
		t.Fatal(result)
	}
	if _, err := h.Start(firstHostOperation, "1.2.4", func() bool { return true }); err != nil {
		t.Fatal(err)
	}
	<-h.done
	got := windowsStatus(t, h, "failed")
	if !strings.Contains(got.Error, "writable") || strings.Contains(got.Error, filepath.Dir(f.exe)) || f.downloads.Load() != 0 {
		t.Fatalf("missing safe installation guidance: %+v", got)
	}
	checkWindowsBytes(t, f.exe+".update-lock", []byte("existing"))
	checkWindowsBytes(t, f.exe, f.original)
}

func TestPairedWindowsRecoversLostLaunchAcknowledgementAndPreservesForeignBackup(t *testing.T) {
	f := newWindowsFixture(t, "arm64")
	opts, job := f.installJob(t)
	f.service.Open = func(path string) error {
		job.path = filepath.Join(path, "missing")
		return nil
	}
	if err := opts.Install(t.Context(), job); err != nil {
		t.Fatal(err)
	}
	j, err := OpenHostJob(f.service.DataDir, firstHostOperation)
	if err != nil || j.Snapshot().Stage != "pending" || j.windows == nil {
		t.Fatalf("lost the pending target when the launch reply failed: %+v, %v", j, err)
	}
	if got, err := opts.reconcile(j); err != nil || got.Stage != "restarting" {
		t.Fatalf("launcher did not remember its start: %+v %v", got, err)
	}
	backup := f.exe + ".previous-" + firstHostOperation
	if err := os.Rename(backup, backup+".original"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(backup, []byte("unrelated"), 0600); err != nil {
		t.Fatal(err)
	}
	replacement := f.host(t, f.nextEngine(f.exe))
	windowsStatus(t, replacement, "completed")
	checkWindowsBytes(t, backup, []byte("unrelated"))
	checkWindowsBytes(t, backup+".original", f.original)
}

func TestPairedWindowsWillNotRollBackOverAnotherInstallation(t *testing.T) {
	for _, which := range []string{"backup", "installed"} {
		t.Run(which, func(t *testing.T) {
			if runtime.GOOS == "windows" && which == "installed" {
				t.Skip("the running protection denies replacement while launch is in progress")
			}
			f := newWindowsFixture(t, "amd64")
			opts, job := f.installJob(t)
			changed := f.exe
			if which == "backup" {
				changed += ".previous-" + firstHostOperation
			}
			f.service.Open = func(string) error {
				if err := os.Rename(changed, changed+".original"); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(changed, []byte("unrelated"), 0600); err != nil {
					t.Fatal(err)
				}
				return os.ErrPermission
			}
			err := opts.Install(t.Context(), job)
			if !errors.Is(err, os.ErrPermission) || !strings.Contains(err.Error(), "refused rollback") {
				t.Fatalf("unsafe rollback: %v", err)
			}
			checkWindowsBytes(t, changed, []byte("unrelated"))
		})
	}
}

func TestPairedWindowsFailedReplacementKeepsTheOriginalReachable(t *testing.T) {
	for _, mode := range []string{"staging disappeared", "staged identity changed", "installation changed"} {
		t.Run(mode, func(t *testing.T) {
			f := newWindowsFixture(t, "arm64")
			_, job := f.installJob(t)
			w := &windowsHost{service: f.service, exe: f.exe, running: windowsBuildAt(f.exe, "1.2.3")}
			staged := filepath.Join(filepath.Dir(f.exe), "stage.exe")
			if err := os.WriteFile(staged, f.next, 0700); err != nil {
				t.Fatal(err)
			}
			candidate := protectStagedWindowsFixture(t, staged, f.next)
			switch mode {
			case "staging disappeared":
				if err := candidate.file.Close(); err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(staged); err != nil {
					t.Fatal(err)
				}
			case "staged identity changed":
				candidate.build.Ino++
			case "installation changed":
				w.running.Ino++
			}
			if err := w.replace(t.Context(), job, candidate); err == nil || f.opened.Load() != 0 || job.windows != nil {
				t.Fatalf("unexpected launch or restart record: %v", err)
			}
			if _, err := os.Lstat(w.backup(firstHostOperation)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("retained backup without publishing an image: %v", err)
			}
			checkWindowsBytes(t, f.exe, f.original)
		})
	}
}

func TestPairedWindowsRestartRequiresCompletePrivateIdentity(t *testing.T) {
	f := newWindowsFixture(t, "amd64")
	opts, job := f.installJob(t)
	if err := opts.Install(t.Context(), job); err != nil {
		t.Fatal(err)
	}
	record := *job.windows
	if err := writeHostJob(job.path, hostJobRecord{HostUpdate: job.Snapshot(), Mac: &macRestart{}, Windows: &record}); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenHostJob(f.service.DataDir, firstHostOperation); err == nil {
		t.Fatal("mixed receipt accepted")
	}
	replacement := f.options(t, f.nextEngine(f.exe))
	for _, change := range []func(*windowsRestart){
		func(w *windowsRestart) { w.Path = "relative" },
		func(w *windowsRestart) { w.Target.Version = "1.2.5" },
		func(w *windowsRestart) { w.At = time.Time{} },
		func(w *windowsRestart) { w.Target.Ino = 0 },
		func(w *windowsRestart) { w.Previous = lease.Build{} },
		func(w *windowsRestart) { w.Previous.Version = w.Target.Version },
	} {
		bad := record
		change(&bad)
		job.windows = &bad
		if _, err := replacement.reconcile(job); err == nil {
			t.Fatalf("accepted invalid restart record %+v", bad)
		}
	}
	job.windows = nil
	if _, err := replacement.reconcile(job); err == nil {
		t.Fatal("accepted a missing Windows restart record")
	}
	job.windows = &record
	job.path = filepath.Join(f.exe, "missing")
	if _, err := replacement.reconcile(job); err == nil || job.Snapshot().Stage == "completed" {
		t.Fatal("reported completion without saving durable status")
	}
	checkWindowsBytes(t, f.exe+".previous-"+firstHostOperation, f.original)
}
