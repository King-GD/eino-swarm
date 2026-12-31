package main

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/desktop"
	"github.com/LubyRuffy/eino-swarm/internal/lease"
	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

// Run only on an isolated interactive Windows desktop with UAC enabled.
// Reject the first system prompt and accept the second on the secure desktop.
func TestWindowsInteractiveStopConsent(t *testing.T) {
	if os.Getenv("ZWAI_TEST_WINDOWS_UAC") != "1" {
		t.Skip("requires two interactive UAC decisions")
	}
	if windows.GetCurrentProcessToken().IsElevated() {
		t.Fatal("launcher must be ordinary")
	}
	t.Setenv("ZWAI_TEST_WINDOWS_RESTART_DIALOG", "1")
	t.Setenv("ZWAI_ENGINE_RESTORE_HELPER", "1")
	dir, cmd, wait := oldDesktopEngine(t)
	r, err := lease.Discover(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	r.StartedAt = r.StartedAt.Add(time.Second) // emulate an older build without an exit event
	if err := lease.Publish(dir, r); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.UI.Locale = config.LocaleZh
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	if err := limitHolderAccess(r.PID, "0x1000", "(A;;GA;;;BA)"); err != nil {
		t.Fatal(err)
	}
	// Keep the process object alive after the helper observes exit. The
	// ordinary launcher still lacks SYNCHRONIZE on that object.
	retained, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(r.PID))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(retained)
	if target, err := lease.OpenReplacement(r.PID); !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		if target != nil {
			target.Close()
		}
		t.Fatalf("expected access denial, got %v", err)
	}
	t.Logf("ordinary launcher pid=%d, old pid=%d, terminate denied", os.Getpid(), r.PID)
	saved := launchEngine
	launchEngine = spawnEngineContext
	defer func() { launchEngine = saved }()
	start := time.Now()
	finish := make(chan error, 1)
	go func() {
		_, held, _, err := ensureDesktopEngine(dir, true)
		if err == nil {
			held.release()
		}
		finish <- err
	}()
	defer func() {
		_ = cmd.Process.Kill()
		select {
		case err := <-finish:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(20 * time.Second):
			t.Error("launcher stuck")
		}
		if next, e := lease.Discover(dir, true); e == nil && next.Version == version && next.PID != r.PID && next.PID != os.Getpid() {
			if e := lease.Kill(next.PID); e != nil {
				t.Error(e)
			}
		}
	}()
	var dlg, btn w32.HWND
	waitRestartCondition(t, 12*time.Second, "update prompt", func() bool {
		dlg = w32.FindWindowW(nil, windows.StringToUTF16Ptr(desktop.DisplayName+" 正在更新"))
		_, pid := w32.GetWindowThreadProcessId(dlg)
		return pid == os.Getpid() && w32.IsWindowVisible(dlg)
	})
	btn = w32.GetDlgItem(dlg, restartForce)
	waitRestartCondition(t, 36*time.Second, "permission choice", func() bool { return w32.IsWindowVisible(btn) && w32.IsWindowEnabled(btn) })
	if time.Since(start) < restartBudget {
		t.Fatal("early force")
	}
	read := func() string { return w32.GetWindowText(w32.GetDlgItem(dlg, restartText)) }
	t.Log("before consent", read())
	w32.SendMessage(btn, 0xf5, 0, 0)
	waitRestartCondition(t, 50*time.Second, "cancelled consent", func() bool { return w32.IsWindowEnabled(btn) && strings.Contains(read(), "取消") })
	if s := httpGet(t, r.URL+"/api/engine/restart"); strings.Contains(s, "\"ready\":true") {
		t.Fatal("old engine frozen after denial")
	}
	t.Log("after decline", read())
	time.Sleep(time.Second)
	w32.SendMessage(btn, 0xf5, 0, 0)
	var next lease.Record
	waitRestartCondition(t, 75*time.Second, "new engine after approval", func() bool {
		next, err = lease.Discover(dir, true)
		return err == nil && next.PID != r.PID && next.Version == version && next.Startup == "ready"
	})
	if wait() == nil || next.PID == os.Getpid() {
		t.Fatal("not a real replacement")
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(next.PID))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	var token windows.Token
	if err := windows.OpenProcessToken(h, windows.TOKEN_QUERY, &token); err != nil {
		t.Fatal(err)
	}
	defer token.Close()
	if windows.GetCurrentProcessToken().IsElevated() || token.IsElevated() {
		t.Fatal("elevated successor")
	}
	t.Logf("old process exited, launcher and replacement pid=%d both non-elevated", next.PID)
}
