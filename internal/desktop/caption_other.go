//go:build !windows

package desktop

import "github.com/wailsapp/wails/v3/pkg/application"

func nativeCaptionMessageHandler(string) func(application.Window, string, *application.OriginInfo) {
	return nil
}
