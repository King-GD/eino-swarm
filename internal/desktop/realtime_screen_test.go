package desktop

import (
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestRealtimeScreenOriginAndSession(t *testing.T) {
	const origin = "http://127.0.0.1:12345"
	const token = "1234567890abcdef1234567890abcdef"
	const body = `{"type":"zwai:realtime-screen","action":"frame","token":"` + token + `","requestId":"5"}`
	count := 0
	native := func(action, id string) string {
		count++
		if action != "frame" || id != token {
			t.Errorf("unexpected capture request %s %s", action, id)
		}
		return "data:image/jpeg;base64,AAA="
	}
	window := &directoryRecordingWindow{}
	for _, from := range []*application.OriginInfo{nil, {Origin: "https://elsewhere"}, {Origin: origin, TopOrigin: "https://elsewhere"}} {
		handleRealtimeScreen(directoryTestURL, window, body, from, native)
	}
	from := &application.OriginInfo{Origin: origin, TopOrigin: origin, IsMainFrame: true}
	handleRealtimeScreen(directoryTestURL, window, body, &application.OriginInfo{Origin: origin, TopOrigin: origin, IsMainFrame: false}, native)
	for _, invalid := range []string{strings.ReplaceAll(body, token, ""), strings.ReplaceAll(body, token, "invalid"), strings.ReplaceAll(body, "frame", "auto"), strings.ReplaceAll(body, "5\"}", "\"}")} {
		handleRealtimeScreen(directoryTestURL, window, invalid, from, native)
	}
	if count != 0 || window.script != "" {
		t.Fatal("invalid request accessed native content")
	}
	if !handleRealtimeScreen(directoryTestURL, window, body, from, native) || count != 1 {
		t.Fatal("valid request ignored")
	}
	if !strings.Contains(window.script, `window.location.origin==="`+origin+`"`) || !strings.Contains(window.script, "data:image/jpeg;base64,AAA=") || !strings.Contains(window.script, `"requestId":"5"`) {
		t.Fatal("missing second origin check or wrong reply")
	}
}
