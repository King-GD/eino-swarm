package app

import (
	"debug/pe"
	"os"
	"path/filepath"
	"testing"
)

// Run both the default console test binary and the release-style GUI binary
// (go test -ldflags=-H=windowsgui). Both run from the installed file name.
func TestPairedWindowsUpdateIsAvailableOnlyOnTheInstalledEngine(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	image, err := pe.Open(self)
	if err != nil {
		t.Fatal(err)
	}
	defer image.Close()
	header, ok := image.OptionalHeader.(*pe.OptionalHeader64)
	if !ok {
		t.Skip("requires a 64-bit Windows executable")
	}
	gui := header.Subsystem == pe.IMAGE_SUBSYSTEM_WINDOWS_GUI
	t.Logf("checking paired update admission for GUI=%t", gui)
	checkInstalledDesktopUpdate(t, filepath.Join(t.TempDir(), "Installed app", "zwai.exe"), gui)
}
