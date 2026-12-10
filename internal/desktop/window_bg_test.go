package desktop

import (
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/windowbackground"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestWindowOptionsReadTheSavedWindowBackground(t *testing.T) {
	dir := t.TempDir()
	want := windowbackground.RGB{16, 30, 45}
	if err := windowbackground.Save(dir, want); err != nil {
		t.Fatal(err)
	}
	got := windowOptions(Options{DataDir: dir}).BackgroundColour
	if expected := application.NewRGB(want[0], want[1], want[2]); got != expected {
		t.Fatalf("native window color = %+v, want %+v", got, expected)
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
