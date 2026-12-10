package desktop

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestWindowBackgroundRoundTripAndValidation(t *testing.T) {
	dir := t.TempDir()
	if _, ok := loadWindowBackground(""); ok {
		t.Fatal("empty dataDir must not report a saved background")
	}
	if _, ok := loadWindowBackground(dir); ok {
		t.Fatal("missing background file must not report saved")
	}
	want := [3]byte{16, 30, 45}
	if err := saveWindowBackground(dir, want); err != nil {
		t.Fatalf("saveWindowBackground: %v", err)
	}
	got, ok := loadWindowBackground(dir)
	if !ok || got != want {
		t.Fatalf("loadWindowBackground = (%v, %v), want (%v, true)", got, ok, want)
	}
	// Saving the same value again is a no-op.
	path := filepath.Join(dir, windowBackgroundFileName)
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := saveWindowBackground(dir, want); err != nil {
		t.Fatalf("idempotent save failed: %v", err)
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) {
		t.Fatal("unchanged colour rewrote window-bg.json")
	}
	if err := saveWindowBackground("", want); err != nil {
		t.Fatalf("empty dataDir save should no-op: %v", err)
	}
	rgba := launchBackground(dir)
	if rgba != application.NewRGB(want[0], want[1], want[2]) {
		t.Fatalf("launchBackground = %+v, want %+v", rgba, want)
	}
}

func TestWindowBackgroundRejectsCorruptAndSymlinkFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, windowBackgroundFileName)
	for _, bad := range []string{
		`{`,
		`{"rgb":[1,2]}`,
		`{"rgb":[1,2,256]}`,
		`{"rgb":[-1,2,3]}`,
		`{"rgb":[null,2,3]}`,
	} {
		if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, ok := loadWindowBackground(dir); ok {
			t.Fatalf("accepted corrupt record %s", bad)
		}
	}
	target := filepath.Join(dir, "target.json")
	if err := os.WriteFile(target, []byte(`{"rgb":[1,2,3]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(path)
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if _, ok := loadWindowBackground(dir); ok {
		t.Fatal("symlinked window-bg.json must be rejected")
	}
	if err := saveWindowBackground(dir, [3]byte{9, 9, 9}); err == nil {
		t.Fatal("save must refuse symlinked window-bg.json")
	}
}

func TestLaunchBackgroundFallsBackToSystemAppearance(t *testing.T) {
	prev := systemPrefersDark
	t.Cleanup(func() { systemPrefersDark = prev })
	systemPrefersDark = func() bool { return false }
	if got := launchBackground(t.TempDir()); got != application.NewRGB(255, 255, 255) {
		t.Fatalf("light default = %+v", got)
	}
	systemPrefersDark = func() bool { return true }
	if got := launchBackground(t.TempDir()); got != application.NewRGB(14, 14, 17) {
		t.Fatalf("dark default = %+v", got)
	}
}

func TestWindowBackgroundMessageHandlerEnforcesOriginAndBounds(t *testing.T) {
	const expected = "http://127.0.0.1:8080/?shell=desktop"
	validOrigin := &application.OriginInfo{IsMainFrame: true, Origin: "http://127.0.0.1:8080"}
	var saved [][3]byte
	save := func(_ string, rgb [3]byte) error {
		saved = append(saved, rgb)
		return nil
	}
	windowBackgroundMessageHandler(expected, "/tmp/data", `{"type":"zwai:window-bg","colour":[4,11,31]}`, validOrigin, save)
	if len(saved) != 1 || saved[0] != [3]byte{4, 11, 31} {
		t.Fatalf("valid message not saved: %+v", saved)
	}
	// Reject wrong origin, iframe, bad type, out-of-range, empty dataDir, oversized.
	for _, tc := range []struct {
		dir    string
		msg    string
		origin *application.OriginInfo
	}{
		{"", `{"type":"zwai:window-bg","colour":[1,2,3]}`, validOrigin},
		{"/tmp/data", `{"type":"zwai:window-bg","colour":[1,2,3]}`, nil},
		{"/tmp/data", `{"type":"zwai:window-bg","colour":[1,2,3]}`, &application.OriginInfo{IsMainFrame: false, Origin: "http://127.0.0.1:8080"}},
		{"/tmp/data", `{"type":"zwai:window-bg","colour":[1,2,3]}`, &application.OriginInfo{IsMainFrame: true, Origin: "http://127.0.0.1:9999"}},
		{"/tmp/data", `{"type":"zwai:window-bg","colour":[1,2,3]}`, &application.OriginInfo{IsMainFrame: true, Origin: "http://127.0.0.1:8080", TopOrigin: "https://evil.example"}},
		{"/tmp/data", `{"type":"zwai:other","colour":[1,2,3]}`, validOrigin},
		{"/tmp/data", `{"type":"zwai:window-bg","colour":[1,2,300]}`, validOrigin},
		{"/tmp/data", `{"type":"zwai:window-bg","colour":[1,null,3]}`, validOrigin},
		{"/tmp/data", `{"type":"zwai:window-bg","colour":[1,2]}`, validOrigin},
	} {
		windowBackgroundMessageHandler(expected, tc.dir, tc.msg, tc.origin, save)
	}
	if len(saved) != 1 {
		t.Fatalf("invalid messages triggered save: %+v", saved)
	}
}
