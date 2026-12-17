package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/desktop"
)

// Use the same app writer and signature as the release packer. Only the
// version probe executes here, never a native window on the build host.
func TestPairedMacVerifiesTheSignedApplicationItWillInstall(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "probe.go")
	const probe = `package main
import ("fmt"; "os")
func main(){
  if len(os.Args)!=2 || os.Args[1]!="--version" { os.Exit(1) }
  fmt.Println("zwai 1.2.4")
}`
	if err := os.WriteFile(source, []byte(probe), 0600); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "probe")
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", exe, source).CombinedOutput(); err != nil {
		t.Fatalf("build fixture: %v %s", err, out)
	}
	app := filepath.Join(dir, "zwai.app")
	if err := desktop.WriteMacApp(exe, app, "1.2.4"); err != nil {
		t.Fatal(err)
	}
	sign := func(identifier string) {
		t.Helper()
		if out, err := exec.CommandContext(t.Context(), "codesign", "--force", "--sign", "-", "--identifier", identifier, app).CombinedOutput(); err != nil {
			t.Fatalf("sign: %v %s", err, out)
		}
	}
	check := func(target, version, arch string, want bool) {
		t.Helper()
		if err := verifyMacRelease(t.Context(), target, version, arch); (err == nil) != want {
			t.Fatalf("verify %q %s %s: %v", target, version, arch, err)
		}
	}
	sign("test.other.app")
	check(app, "1.2.4", runtime.GOARCH, false)
	sign("app.zwai.desktop")
	check(app, "1.2.4", runtime.GOARCH, true)
	check(app, "1.2.5", runtime.GOARCH, false)
	check(app, "1.2.4", "386", false)
	check(dir, "1.2.4", runtime.GOARCH, false)
	archive := filepath.Join(dir, "desktop.zip")
	if err := ZipApp(app, archive); err != nil {
		t.Fatal(err)
	}
	payload, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("sha256:%x", sha256.Sum256(payload))
	s, bin := recoveryService(t)
	s.DataDir, s.Arch = t.TempDir(), runtime.GOARCH
	s.Fetch = func(_ context.Context, url string) (*http.Response, error) {
		if url == LatestURL() {
			return jsonResponse(strings.ReplaceAll(macFixtureDoc(digest), "arm64", runtime.GOARCH)), nil
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(payload))}, nil
	}
	host := macService(t, s, authorizedMac, noMacWindows)
	startMac(t, host, firstHostOperation)
	waitMac(t, host, firstHostOperation, "restarting")
	installed, err := InstalledApp(bin)
	if err != nil {
		t.Fatal(err)
	}
	check(installed, "1.2.4", runtime.GOARCH, true)
	if err := os.WriteFile(filepath.Join(app, "Contents", "Resources", "AppIcon.icns"), []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	check(app, "1.2.4", runtime.GOARCH, false)
	if err := os.Chmod(macBinary(app), 0644); err != nil {
		t.Fatal(err)
	}
	sign("app.zwai.desktop")
	if err := verifyMacRelease(t.Context(), app, "1.2.4", runtime.GOARCH); err == nil {
		t.Fatal("non-executable release accepted")
	}
}
