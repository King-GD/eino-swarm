package desktop

import (
	"strings"
	"testing"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type captionTestWindow struct {
	application.Window
	handle unsafe.Pointer
}

func (window *captionTestWindow) NativeWindow() unsafe.Pointer { return window.handle }

func TestWindowsCaptionAppliesSidebarColourOnlyToSupportedWindows(t *testing.T) {
	const url = "http://127.0.0.1:1234"
	const message = `{"type":"zwai:windows-caption","colour":[18,52,86],"revision":1}`
	origin := &application.OriginInfo{Origin: url, TopOrigin: url}
	handle := unsafe.Pointer(new(byte))
	for _, test := range []struct {
		name         string
		supported    bool
		handle       unsafe.Pointer
		highContrast bool
		wantCalls    int
		wantColour   uint32
	}{
		{"older Windows", false, handle, false, 0, 0},
		{"missing window handle", true, nil, false, 0, 0},
		{"Windows COLORREF byte order", true, handle, false, 1, 0x00563412},
		{"system default in high contrast", true, handle, true, 1, 0xffffffff},
	} {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			handler := windowsCaptionHandler(url, test.supported, func(run func()) { run() },
				func() bool { return test.highContrast }, func(hwnd uintptr, colour uint32) {
					calls++
					if hwnd != uintptr(test.handle) || colour != test.wantColour {
						t.Fatalf("got handle %x and colour %#x, want %p and %#x", hwnd, colour, test.handle, test.wantColour)
					}
				})
			if (handler != nil) != test.supported {
				t.Fatalf("handler installed=%t, supported=%t", handler != nil, test.supported)
			}
			if handler != nil {
				handler(&captionTestWindow{handle: test.handle}, message, origin)
			}
			if calls != test.wantCalls {
				t.Fatalf("got %d caption writes, want %d", calls, test.wantCalls)
			}
		})
	}
}

func TestWindowsCaptionReceivesOnlyTrustedColours(t *testing.T) {
	const expected = "http://127.0.0.1:1234/?shell=desktop"
	const valid = `{"type":"zwai:windows-caption","colour":[247,247,248],"revision":1}`
	window := &captionTestWindow{}
	trusted := &application.OriginInfo{Origin: expected, TopOrigin: expected}
	for _, tc := range []struct {
		name    string
		window  application.Window
		message string
		origin  *application.OriginInfo
		accept  bool
	}{
		{"WebView2 top-level message", window, valid, trusted, true},
		{"no window", nil, valid, trusted, false},
		{"no origin", window, valid, nil, false},
		{"no top-level URL", window, valid, &application.OriginInfo{Origin: expected}, false},
		{"unrelated frame", window, valid, &application.OriginInfo{Origin: "https://other.invalid", TopOrigin: expected}, false},
		{"unrelated navigation", window, valid, &application.OriginInfo{Origin: expected, TopOrigin: "https://other.invalid"}, false},
		{"large receipt", window, valid + strings.Repeat(" ", 128), trusted, false},
		{"other message", window, strings.Replace(valid, "windows-caption", "directory", 1), trusted, false},
		{"malformed message", window, `{`, trusted, false},
		{"short RGB", window, strings.Replace(valid, "247,247,248", "247,247", 1), trusted, false},
		{"transparent colour", window, strings.Replace(valid, "247,247,248", "247,247,248,0", 1), trusted, false},
		{"null blue channel", window, strings.Replace(valid, "248", "null", 1), trusted, false},
		{"invalid RGB", window, strings.Replace(valid, "248", "256", 1), trusted, false},
		{"invalid revision", window, strings.Replace(valid, `"revision":1`, `"revision":0`, 1), trusted, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dispatched := false
			handle := captionMessageHandler(expected, func(fn func()) {
				dispatched = true
				fn()
			}, func(got application.Window, colour [3]byte) {
				if got != window || colour != [3]byte{247, 247, 248} {
					t.Fatalf("applied %v to the wrong window or with the wrong colour", colour)
				}
			})
			handle(tc.window, tc.message, tc.origin)
			if dispatched != tc.accept {
				t.Fatalf("dispatched=%t, want %t", dispatched, tc.accept)
			}
		})
	}
}

func TestLateWindowsCaptionMessageCannotRestoreAnOldTheme(t *testing.T) {
	const url = "http://127.0.0.1:1234"
	window := &captionTestWindow{}
	origin := &application.OriginInfo{Origin: url, TopOrigin: url}
	var pending []func()
	var applied [][3]byte
	handle := captionMessageHandler(url, func(fn func()) { pending = append(pending, fn) }, func(_ application.Window, colour [3]byte) {
		applied = append(applied, colour)
	})
	handle(window, `{"type":"zwai:windows-caption","colour":[247,247,248],"revision":1}`, origin)
	handle(window, `{"type":"zwai:windows-caption","colour":[19,19,22],"revision":2}`, origin)
	if len(pending) != 2 {
		t.Fatalf("queued %d updates, want 2", len(pending))
	}
	pending[1]()
	pending[0]()
	if len(applied) != 1 || applied[0] != [3]byte{19, 19, 22} {
		t.Fatalf("updates applied in delivery order: %v", applied)
	}
}
