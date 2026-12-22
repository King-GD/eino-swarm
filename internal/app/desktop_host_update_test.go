//go:build darwin || windows

package app

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/server"
)

// The engine is the process that owns the installed executable. Exercise
// production wiring with its own os.Executable, without launching a desktop.
func checkInstalledDesktopUpdate(t *testing.T, bin string, eligible bool) {
	t.Helper()
	const child = "ZWAI_TEST_INSTALLED_ENGINE"
	if os.Getenv(child) == "" {
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		src, err := os.Open(exe)
		if err != nil {
			t.Fatal(err)
		}
		defer src.Close()
		if err := os.MkdirAll(filepath.Dir(bin), 0755); err != nil {
			t.Fatal(err)
		}
		out, err := os.OpenFile(bin, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0755)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.Copy(out, src); err != nil {
			t.Fatal(err)
		}
		if err := out.Close(); err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), bin, "-test.run=^"+t.Name()+"$", "-test.v")
		cmd.Env = append(os.Environ(), child+"=1")
		raw, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("installed engine: %v\n%s", err, raw)
		}
		if !bytes.Contains(raw, []byte("--- PASS: "+t.Name()+"/engine ")) {
			t.Fatalf("installed engine did not run its admission checks:\n%s", raw)
		}
		return
	}
	for _, tc := range []struct {
		name, mode, addr, version string
		want                      bool
	}{
		{"engine", server.ModeEngine, "127.0.0.1:0", "1.2.3", eligible},
		{"web", server.ModeWeb, "127.0.0.1:0", "1.2.3", false},
		{"unversioned", server.ModeEngine, "127.0.0.1:0", "dev", false},
		{"public", server.ModeEngine, "0.0.0.0:0", "1.2.3", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, err := New(Options{DataDir: t.TempDir(), NoAssets: true, Mock: true, Mode: tc.mode, Addr: tc.addr, Version: tc.version, DeferRestore: true})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { a.Shutdown(context.Background()) })
			if a.hostUpdate.Supported() {
				t.Fatal("installation admitted before startup recovery")
			}
			if err := a.Restore(t.Context()); err != nil {
				t.Fatal(err)
			}
			if got := a.hostUpdate.Supported(); got != tc.want {
				t.Fatalf("paired desktop capability = %t, want %t", got, tc.want)
			}
			if got, want := a.updater.WindowsDesktopEnabled(), runtime.GOOS == "windows" && tc.want; got != want {
				t.Fatalf("Windows desktop capability = %t, want %t", got, want)
			}
		})
	}
}
