package desktop

import (
	"strings"
	"testing"
)

func TestLivenessProbeScriptRunsDoubleRAFWithoutDOMOrCoverMutations(t *testing.T) {
	script := recoveryProbeScript("http://127.0.0.1:1234", "session", 2, "a53c9e1172d4b608", 0)
	for _, want := range []string{"location.origin", "requestAnimationFrame", "a53c9e1172d4b608", "zwai:recovery-location", "wails:runtime:ready"} {
		if !strings.Contains(script, want) {
			t.Fatalf("probe omits %q", want)
		}
	}
	for _, forbidden := range []string{"zwai-native-render-probe", "createElement", "appendChild", "repeat(8,2px)", "rgb(", "svg"} {
		if strings.Contains(strings.ToLower(script), strings.ToLower(forbidden)) {
			t.Fatalf("liveness probe must not paint DOM elements or colours: found %q", forbidden)
		}
	}
}
