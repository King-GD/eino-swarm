package desktop

import (
	"encoding/json"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func windowsCaptionHandler(expectedURL string, supported bool, dispatch func(func()), highContrast func() bool, setColour func(uintptr, uint32)) func(application.Window, string, *application.OriginInfo) {
	if !supported {
		return nil
	}
	return captionMessageHandler(expectedURL, dispatch, func(window application.Window, colour [3]byte) {
		hwnd := uintptr(window.NativeWindow())
		if hwnd == 0 {
			return
		}
		const defaultCaptionColour = 0xffffffff
		caption := uint32(colour[0]) | uint32(colour[1])<<8 | uint32(colour[2])<<16
		if highContrast() {
			caption = defaultCaptionColour
		}
		setColour(hwnd, caption)
	})
}

func captionMessageHandler(expectedURL string, dispatch func(func()), apply func(application.Window, [3]byte)) func(application.Window, string, *application.OriginInfo) {
	// Read and write on the native UI thread. Wails can deliver an older
	// message after a newer one when it dispatches raw messages concurrently.
	var appliedRevision int64
	return func(window application.Window, message string, origin *application.OriginInfo) {
		// WebView2's top-level message event supplies both URLs. Wails v3.1.0
		// leaves IsMainFrame unset on Windows.
		if window == nil || len(message) > 128 || origin == nil ||
			!sameDirectoryOrigin(expectedURL, origin.Origin) || !sameDirectoryOrigin(expectedURL, origin.TopOrigin) {
			return
		}
		var update struct {
			Type     string  `json:"type"`
			Colour   []*byte `json:"colour"`
			Revision int64   `json:"revision"`
		}
		if json.Unmarshal([]byte(message), &update) != nil || update.Type != "zwai:windows-caption" ||
			len(update.Colour) != 3 || update.Colour[0] == nil || update.Colour[1] == nil || update.Colour[2] == nil || update.Revision <= 0 {
			return
		}
		colour := [3]byte{*update.Colour[0], *update.Colour[1], *update.Colour[2]}
		dispatch(func() {
			if update.Revision > appliedRevision {
				appliedRevision = update.Revision
				apply(window, colour)
			}
		})
	}
}
