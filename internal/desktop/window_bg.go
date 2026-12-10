package desktop

import (
	"github.com/LubyRuffy/eino-swarm/internal/windowbackground"
	"github.com/wailsapp/wails/v3/pkg/application"
)

var (
	defaultLightWindowBG = [3]byte{255, 255, 255}
	defaultDarkWindowBG  = [3]byte{14, 14, 17}
)

// launchBackground picks the initial native window fill for dataDir.
// A valid cache wins, otherwise the shell uses its platform default.
func launchBackground(dataDir string) application.RGBA {
	if rgb, ok := windowbackground.Load(dataDir); ok {
		return application.NewRGB(rgb[0], rgb[1], rgb[2])
	}
	rgb := defaultWindowBackground()
	return application.NewRGB(rgb[0], rgb[1], rgb[2])
}

func defaultWindowBackground() [3]byte {
	if systemPrefersDark() {
		return defaultDarkWindowBG
	}
	return defaultLightWindowBG
}
