package desktop

import (
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/w32"
)

func nativeCaptionMessageHandler(expectedURL string) func(application.Window, string, *application.OriginInfo) {
	// DWMWA_CAPTION_COLOR is available from the first Windows 11 release.
	if !w32.IsWindowsVersionAtLeast(10, 0, 22000) {
		return nil
	}
	return captionMessageHandler(expectedURL, application.InvokeAsync, func(window application.Window, colour [3]byte) {
		hwnd := uintptr(window.NativeWindow())
		if hwnd == 0 {
			return
		}
		caption := w32.RGB(colour[0], colour[1], colour[2])
		if w32.IsCurrentlyHighContrastMode() {
			caption = 0xffffffff // DWMWA_COLOR_DEFAULT
		}
		w32.SetTitleBarColour(hwnd, caption)
	})
}
