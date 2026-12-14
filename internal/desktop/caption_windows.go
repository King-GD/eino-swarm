package desktop

import (
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/w32"
)

func nativeCaptionMessageHandler(expectedURL string) func(application.Window, string, *application.OriginInfo) {
	// DWMWA_CAPTION_COLOR is available from the first Windows 11 release.
	return windowsCaptionHandler(expectedURL, w32.IsWindowsVersionAtLeast(10, 0, 22000),
		application.InvokeAsync, w32.IsCurrentlyHighContrastMode, w32.SetTitleBarColour)
}
