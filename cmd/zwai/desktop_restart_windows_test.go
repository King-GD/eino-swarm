package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/desktop"
	"github.com/LubyRuffy/eino-swarm/internal/lease"
	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

func oldDesktopEngine(t *testing.T) (string, *exec.Cmd, func() error) {
	t.Helper()
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0], "engine", "--data-dir", dir, "--mock")
	cmd.Env = append(os.Environ(), "ZWAI_ENGINE_RESTORE_HELPER=1", "ZWAI_RESTORE_OLD=1", "GORACE=atexit_sleep_ms=0")
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	var exit error
	go func() { exit = cmd.Wait(); close(done) }()
	t.Cleanup(func() { _ = cmd.Process.Kill(); <-done })
	waitRestartCondition(t, 20*time.Second, "old engine ready", func() bool {
		r, err := lease.Discover(dir, true)
		return err == nil && r.Startup == "ready" && r.PID == cmd.Process.Pid && r.Version != version
	})
	t.Cleanup(stopTestEngine)
	return dir, cmd, func() error { <-done; return exit }
}

// Exercise the actual desktop attach, HTTP checkpoint and engine exit.
// No terminate access is available to the launching shell.
func TestWindowsDesktopUpgradeCooperative(t *testing.T) {
	dir, cmd, wait := oldDesktopEngine(t)
	if err := restrictHolder(cmd.Process.Pid, "0x100000"); err != nil {
		t.Fatal(err)
	}
	if target, err := lease.OpenReplacement(cmd.Process.Pid); err == nil {
		target.Close()
		t.Fatal("child must deny termination")
	}
	raw, held, _, err := ensureDesktopEngine(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer held.release()
	exit := wait()
	rec, err := lease.Discover(dir, true)
	if exit != nil || err != nil || raw != rec.URL || rec.PID == cmd.Process.Pid || rec.Version != version {
		t.Fatalf("old exit=%v new=%+v discover=%v", exit, rec, err)
	}
}

// Give the engine a different event from the one its watcher consumes. This
// models a hang after a real durable checkpoint without suspending the VM.
func stalledDesktop(t *testing.T, dir string) lease.Record {
	t.Helper()
	r, err := lease.Discover(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	r.StartedAt = r.StartedAt.Add(time.Nanosecond)
	_, closeSignal := listenForRestartExit(r)
	t.Cleanup(closeSignal)
	if err := lease.Publish(dir, r); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestWindowsDesktopUpgradeDialog(t *testing.T) {
	if os.Getenv("ZWAI_TEST_WINDOWS_RESTART_DIALOG") != "1" {
		t.Skip("requires a private Windows desktop")
	}
	dir, cmd, wait := oldDesktopEngine(t)
	rec := stalledDesktop(t, dir)
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.UI.Locale = config.LocaleZh
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	started := time.Now()
	go func() {
		raw, held, _, err := ensureDesktopEngine(dir, true)
		if err == nil {
			defer held.release()
			r, probe := lease.Discover(dir, true)
			if probe != nil || r.URL != raw || r.PID == rec.PID || r.Version != version {
				err = errors.New("successor was not validated")
			}
		}
		result <- err
	}()
	defer func() {
		_ = cmd.Process.Kill()
		select {
		case err := <-result:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(15 * time.Second):
			t.Error("launcher never resumed")
		}
	}()
	var hwnd, btn w32.HWND
	// WinRM session zero has a hidden parent desktop. Check the native
	// control styles there, and effective visibility on an interactive desktop.
	var session uint32
	if err := windows.ProcessIdToSessionId(uint32(os.Getpid()), &session); err != nil {
		t.Fatal(err)
	}
	shown := func(h w32.HWND) bool {
		return w32.GetWindowLongPtr(h, w32.GWL_STYLE)&w32.WS_VISIBLE != 0 && (session == 0 || w32.IsWindowVisible(h))
	}
	waitRestartCondition(t, 8*time.Second, "native restart dialog", func() bool {
		hwnd = w32.FindWindowW(nil, windows.StringToUTF16Ptr(desktop.DisplayName+" 正在更新"))
		_, pid := w32.GetWindowThreadProcessId(hwnd)
		return pid == os.Getpid() && shown(hwnd)
	})
	btn = w32.GetDlgItem(hwnd, restartForce)
	if btn == 0 || shown(btn) {
		t.Fatal("force button missing or available too early")
	}
	t.Log("waiting", w32.GetWindowText(w32.GetDlgItem(hwnd, restartText)))
	w32.SendMessage(hwnd, w32.WM_CLOSE, 0, 0)
	w32.ShowWindow(hwnd, w32.SW_RESTORE)
	w32.SendMessage(hwnd, w32.WM_COMMAND, restartMinimize, 0)
	w32.ShowWindow(hwnd, w32.SW_RESTORE)
	w32.SendMessage(hwnd, w32.WM_COMMAND, restartForce, 0)
	waitRestartCondition(t, 35*time.Second, "force button", func() bool {
		return shown(btn) && w32.IsWindowEnabled(btn)
	})
	elapsed := time.Since(started)
	time.Sleep(350 * time.Millisecond)
	if elapsed < restartBudget || !lease.Busy(dir) {
		t.Fatalf("premature stop or action after %s", elapsed)
	}
	t.Log("offered after", elapsed, w32.GetWindowText(btn), w32.GetWindowText(w32.GetDlgItem(hwnd, restartText)))
	w32.SendMessage(btn, 0x00f5, 0, 0) // BM_CLICK
	waitRestartCondition(t, 7*time.Second, "old process exit", func() bool {
		r, err := lease.Published(dir)
		return err == nil && r.PID != rec.PID
	})
	if exit := wait(); exit == nil {
		t.Fatal("stalled child was not force stopped")
	}
}

func TestWindowsDesktopUpgradeText(t *testing.T) {
	_ = restartChinese("")
	for _, locale := range []string{config.LocaleEn, config.LocaleZh} {
		d := restartDialog{restartWait: &restartWait{start: time.Now()}, zh: restartChinese(locale)}
		if d.zh != (locale == config.LocaleZh) || len(d.template()) == 0 || !strings.Contains(d.status(restartBudget-1), "1") {
			t.Fatal(locale)
		}
		seen := map[string]bool{}
		for _, phase := range []restartPhase{waitingExit, stoppingOld, needPermission, needCheckpoint, consentCancelled, consentUnavailable} {
			d.phase.Store(int32(phase))
			s := d.status(restartBudget)
			if s == "" || seen[s] || strings.Contains(s, "restart Windows") {
				t.Fatal(s)
			}
			seen[s] = true
		}
	}
}

func TestWindowsDesktopUpgradeRefusesChangedHolder(t *testing.T) {
	dir, _, _ := oldDesktopEngine(t)
	rec := stalledDesktop(t, dir)
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	w := restartWait{start: time.Now().Add(-restartBudget), force: make(chan struct{})}
	done := make(chan error, 1)
	go func() { done <- w.run(ctx, dir, rec) }()
	waitRestartCondition(t, 3*time.Second, "checkpoint", func() bool { return strings.Contains(httpGet(t, rec.URL+"/api/engine/restart"), "\"ready\":true") })
	rec.StartedAt = rec.StartedAt.Add(time.Second)
	if err := lease.Publish(dir, rec); err != nil {
		t.Fatal(err)
	}
	select {
	case w.force <- struct{}{}:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := <-done; err != nil || !lease.Busy(dir) {
		t.Fatalf("changed target stopped: %v", err)
	}
}

func TestWindowsDesktopUpgradeEvent(t *testing.T) {
	rec := lease.Record{PID: os.Getpid(), StartedAt: time.Now()}
	poll, closeSignal := listenForRestartExit(rec)
	defer closeSignal()
	if poll == nil || poll() {
		t.Fatal("unexpected initial signal")
	}
	other, closeOther := listenForRestartExit(rec)
	closeOther()
	if other != nil {
		t.Fatal("duplicate listener")
	}
	h, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, restartExitName(rec))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	if err := windows.SetEvent(h); err != nil || !poll() || poll() {
		t.Fatal("signal not consumed once", err)
	}
}

func TestWindowsDesktopUpgradeLegacyPermission(t *testing.T) {
	dir, cmd, wait := oldDesktopEngine(t)
	rec, err := lease.Discover(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	// Older builds have no cooperative event. Denial must leave work running.
	rec.StartedAt = rec.StartedAt.Add(time.Millisecond)
	if err := lease.Publish(dir, rec); err != nil {
		t.Fatal(err)
	}
	if err := restrictHolder(cmd.Process.Pid, "0x100000"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	w := restartWait{start: time.Now().Add(-restartBudget), force: make(chan struct{})}
	done := make(chan error, 1)
	go func() { done <- w.run(ctx, dir, rec) }()
	waitRestartCondition(t, 3*time.Second, "permission", func() bool { return restartPhase(w.phase.Load()) == needPermission })
	if s := httpGet(t, rec.URL+"/api/engine/restart"); strings.Contains(s, "\"ready\":true") {
		t.Fatal("froze before reserving stop access")
	}
	if err := restrictHolder(cmd.Process.Pid, "0x100001"); err != nil {
		t.Fatal(err)
	}
	select {
	case w.force <- struct{}{}:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := wait(); err == nil {
		t.Fatal("legacy process not terminated after permission restored")
	}
}

func TestWindowsDesktopUpgradeRefusesFailedCheckpoint(t *testing.T) {
	dir, _, _ := oldDesktopEngine(t)
	rec := stalledDesktop(t, dir)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }))
	defer srv.Close()
	rec.URL = srv.URL
	if err := lease.Publish(dir, rec); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	w := restartWait{start: time.Now().Add(-restartBudget), force: make(chan struct{})}
	done := make(chan error, 1)
	go func() { done <- w.run(ctx, dir, rec) }()
	for i := 0; i < 2; i++ {
		waitRestartCondition(t, 3*time.Second, "failed checkpoint", func() bool { return restartPhase(w.phase.Load()) == needCheckpoint })
		if !lease.Busy(dir) {
			t.Fatal("stopped despite failed checkpoint")
		}
		if i == 0 {
			w.phase.Store(int32(stoppingOld))
			select {
			case w.force <- struct{}{}:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) || !lease.Busy(dir) {
		t.Fatalf("on cancel: %v", err)
	}
}
