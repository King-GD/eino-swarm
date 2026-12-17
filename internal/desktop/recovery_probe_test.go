package desktop

import (
	"strings"
	"testing"
)

func recoveryPaintFixture(challenge string) []byte {
	pixels := solidFrame(256, 1, 160, 160, 160, 255)
	for index, bit := range recoveryPaintCode(challenge) {
		blue := index*8 + int(bit-'0')*4
		pixels[blue+2] += 2
		pixels[blue^4] += 2
	}
	return pixels
}

func TestRecoveryPaintRequiresCurrentChallengeAndOpaquePairs(t *testing.T) {
	const challenge = "a53c9e1172d4b608"
	frame := recoveryPaintFixture(challenge)
	for name, pixels := range map[string][]byte{
		"truncated":   frame[:len(frame)-1],
		"blank":       solidFrame(256, 1, 255, 255, 255, 255),
		"transparent": make([]byte, len(frame)),
		"previous":    recoveryPaintFixture("a53c9e1172d4b609"),
	} {
		if matchesRecoveryPaint(challenge, pixels) {
			t.Errorf("%s image accepted", name)
		}
	}
	if matchesRecoveryPaint("", recoveryPaintFixture("")) {
		t.Fatal("missing challenge accepted")
	}
	clear(frame[:16*8])
	if !matchesRecoveryPaint(challenge, frame) {
		t.Fatal("sparse interference rejected a current frame")
	}
	clear(frame[16*8 : 17*8])
	if matchesRecoveryPaint(challenge, frame) {
		t.Fatal("insufficient pairs accepted")
	}
}

func TestLivenessProbeScriptRunsDoubleRAFWithoutCornerMarker(t *testing.T) {
	script := recoveryProbeScript("http://127.0.0.1:1234", "session", 2, "a53c9e1172d4b608", 0)
	for _, want := range []string{"location.origin", "requestAnimationFrame", "a53c9e1172d4b608", "zwai:recovery-location", "wails:runtime:ready"} {
		if !strings.Contains(script, want) {
			t.Fatalf("probe omits %q", want)
		}
	}
	for _, forbidden := range []string{"zwai-native-render-probe", "repeat(8,2px)", "rgb(", "svg"} {
		if strings.Contains(strings.ToLower(script), strings.ToLower(forbidden)) {
			t.Fatalf("unexpected corner marker: found %q", forbidden)
		}
	}
}
