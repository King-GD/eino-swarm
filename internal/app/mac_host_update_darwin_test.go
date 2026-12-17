package app

import (
	"path/filepath"
	"testing"
)

func TestPairedMacUpdateIsAvailableOnlyOnTheInstalledEngine(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "zwai.app", "Contents", "MacOS", "zwai")
	checkInstalledDesktopUpdate(t, bin, true)
}
