package desktop

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"image/color"
	"regexp"
	"runtime"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type recordedProbe struct {
	challenge     string
	first, second color.NRGBA
}

var (
	probeChallengePattern = regexp.MustCompile(`"challenge":"([a-f0-9]+)"`)
	probeColourPattern    = regexp.MustCompile(`rgb\((\d+),(\d+),(\d+)\)`)
)

func parseRecordedProbe(t *testing.T, script string) recordedProbe {
	t.Helper()
	match := probeChallengePattern.FindStringSubmatch(script)
	colours := probeColourPattern.FindAllStringSubmatch(script, -1)
	if len(match) != 2 || len(colours) != 2 {
		t.Fatalf("invalid render challenge: %s", script)
	}
	inks := [2]color.NRGBA{{A: 255}, {A: 255}}
	for i := range inks {
		r, _ := strconv.Atoi(colours[i][1])
		g, _ := strconv.Atoi(colours[i][2])
		b, _ := strconv.Atoi(colours[i][3])
		inks[i].R, inks[i].G, inks[i].B = byte(r), byte(g), byte(b)
	}
	return recordedProbe{challenge: match[1], first: inks[0], second: inks[1]}
}

func flatProbePixels(ink color.NRGBA) []byte {
	pixels := make([]byte, recoverySnapshotSide*recoverySnapshotSide*4)
	for i := 0; i < len(pixels); i += 4 {
		copy(pixels[i:], []byte{ink.R, ink.G, ink.B, 255})
	}
	return pixels
}

// scaledProbePixels paints the current challenge with larger cells, as a page
// zoom does before the snapshot is taken.
func scaledProbePixels(challenge string, first, second color.NRGBA, cell int) []byte {
	nonce, _ := hex.DecodeString(challenge)
	pixels := flatProbePixels(color.NRGBA{R: 250, G: 250, B: 250, A: 255})
	for bit := 0; bit < 64; bit++ {
		ink := first
		if nonce[bit/8]&(1<<uint(7-bit%8)) != 0 {
			ink = second
		}
		for y := 0; y < cell; y++ {
			for x := 0; x < cell; x++ {
				i := (((bit/8)*cell+y)*recoverySnapshotSide + (bit%8)*cell + x) * 4
				copy(pixels[i:], []byte{ink.R, ink.G, ink.B, 255})
			}
		}
	}
	return pixels
}

func invertProbeCell(pixels []byte) []byte {
	for y := 0; y < recoveryProbeCellSide; y++ {
		for x := 0; x < recoveryProbeCellSide; x++ {
			i := (y*recoverySnapshotSide + x) * 4
			for channel := 0; channel < 3; channel++ {
				pixels[i+channel] = 255 - pixels[i+channel]
			}
		}
	}
	return pixels
}

func drainRecoveryPhases(h *recoveryHarness) []RecoveryDiagnostic {
	var events []RecoveryDiagnostic
	for {
		select {
		case event := <-h.phases:
			events = append(events, event)
		default:
			return events
		}
	}
}

// The user's 2026-12-16 journal: JavaScript answered and WebKit returned a
// fresh snapshot in about 100ms, yet every probe was snapshot_mismatch and the
// shell reloaded and replaced itself twice. A live renderer whose snapshot only
// hides the pattern must stay put and leave one explanatory journal row.
func TestUnverifiablePatternKeepsALiveRendererWithoutRecovery(t *testing.T) {
	cases := []struct {
		name  string
		paint func(recordedProbe) []byte
	}{
		{"top_layer_cover", func(recordedProbe) []byte { return flatProbePixels(color.NRGBA{R: 250, G: 250, B: 250}) }},
		{"page_zoom", func(p recordedProbe) []byte { return scaledProbePixels(p.challenge, p.first, p.second, 3) }},
		{"one_cell", func(p recordedProbe) []byte {
			return invertProbeCell(probePixels(p.challenge, p.first, p.second, 0, 0, false))
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			var last recordedProbe
			verified := false
			captured := make(chan bool, 64)
			h := newRecoveryHarness(t, 0, func(h *recoveryHarness) {
				probe := h.c.probe
				h.c.probe = func(script string) {
					mu.Lock()
					last = parseRecordedProbe(t, script)
					mu.Unlock()
					probe(script)
				}
				h.c.capture = func(context.Context) ([]byte, error) {
					mu.Lock()
					defer mu.Unlock()
					captured <- verified
					if verified {
						return probePixels(last.challenge, last.first, last.second, 0, 0, false), nil
					}
					return tc.paint(last), nil
				}
			})
			h.advance(1)
			event := h.phase(t, RecoveryPhaseUnverified)
			if event.Reason != "snapshot_mismatch" || event.Probe == nil || event.Probe.MatchedCells >= 64 || event.SessionID != "session" || event.Generation != 2 {
				t.Fatalf("unverified probe lost its category, count or lineage: %+v probe=%+v", event, event.Probe)
			}
			if event.Navigation != "" || !event.JournalOnly() {
				t.Fatalf("unverified probe is not a journal-only liveness record: %+v", event)
			}
			h.phase(t, "ready")
			<-captured
			for round := 0; round < 18; round++ {
				h.advance(int(recoveryProbeInterval / time.Second))
				settleCapture(t, h, captured)
			}
			select {
			case action := <-h.actions:
				t.Fatalf("live renderer with an unverifiable pattern was recovered: %s", action)
			default:
			}
			for _, later := range drainRecoveryPhases(h) {
				t.Fatalf("a lasting unverifiable pattern produced another phase: %+v", later)
			}
			// A verified probe ends the streak; the next unverifiable one reports again.
			mu.Lock()
			verified = true
			mu.Unlock()
			h.advance(int(recoveryProbeInterval / time.Second))
			if !settleCapture(t, h, captured) {
				t.Fatal("the verified probe was not captured")
			}
			mu.Lock()
			verified = false
			mu.Unlock()
			h.advance(int(recoveryProbeInterval / time.Second))
			settleCapture(t, h, captured)
			if again := h.phase(t, RecoveryPhaseUnverified); again.Probe == nil {
				t.Fatalf("new unverified streak was not reported: %+v", again)
			}
		})
	}
}

// settleCapture waits for one probe capture and for the actor to consume its
// result, so virtual time cannot outrun a live renderer's acknowledgement.
func settleCapture(t *testing.T, h *recoveryHarness, captured <-chan bool) bool {
	t.Helper()
	var verified bool
	select {
	case verified = <-captured:
	case <-time.After(time.Second):
		t.Fatal("probe capture missing")
	}
	deadline := time.Now().Add(100 * time.Millisecond)
	for len(h.c.in) == 0 && time.Now().Before(deadline) {
		runtime.Gosched()
	}
	flushRecoveryLocations(t, h)
	return verified
}

func TestUnverifiablePatternStillCommitsALiveSuccessor(t *testing.T) {
	h := newRecoveryHarness(t, 1, func(h *recoveryHarness) {
		h.c.opts.Ready = func(context.Context) error { h.actions <- "commit"; return nil }
		h.c.opts.Relaunch = func(context.Context, RecoveryAttempt) error { h.actions <- "replace"; return nil }
		h.c.capture = func(context.Context) ([]byte, error) { return flatProbePixels(color.NRGBA{R: 30, G: 30, B: 30}), nil }
	})
	h.advance(1)
	h.phase(t, RecoveryPhaseUnverified)
	if event := h.phase(t, "ready"); event.Attempt != 1 {
		t.Fatalf("successor readiness changed its inherited budget: %+v", event)
	}
	h.action(t, "commit")
}

// The previous challenge's complete pattern after a newer acknowledgement is a
// stale frame, which keeps the bounded reload path.
func TestPreviousChallengeFrameIsStaleAndStillReloads(t *testing.T) {
	var mu sync.Mutex
	var frozen []byte
	h := newRecoveryHarness(t, 0, func(h *recoveryHarness) {
		capture := h.c.capture
		h.c.capture = func(ctx context.Context) ([]byte, error) {
			pixels, err := capture(ctx)
			mu.Lock()
			defer mu.Unlock()
			if frozen == nil {
				frozen = pixels
			}
			return append([]byte(nil), frozen...), err
		}
	})
	h.advance(1)
	h.phase(t, "ready")
	h.advance(int(recoveryProbeInterval / time.Second))
	if failure := h.phase(t, "probe_failed"); failure.Reason != "snapshot_stale" || failure.Probe != nil {
		t.Fatalf("stale frame lost its category: %+v", failure)
	}
	h.advance(30)
	if reload := h.phase(t, "reloading"); reload.Reason != "renderer_unresponsive" {
		t.Fatalf("stale frame left the bounded reload path: %+v", reload)
	}
	h.action(t, "reload")
}

func TestUnverifiedDiagnosticCarriesOnlyBoundedPageGeometry(t *testing.T) {
	window := &directoryRecordingWindow{}
	h := newRecoveryHarness(t, 0, func(h *recoveryHarness) {
		h.c.window = window
		h.c.probe = func(script string) {
			probe := parseRecordedProbe(t, script)
			body, _ := json.Marshal(map[string]any{"type": "zwai:recovery", "session": "session", "generation": 2, "challenge": probe.challenge,
				"dpr": 2, "viewport_scale": 1, "probe_width": 17.6, "root_zoom": 1.1, "top_layer": true, "thread_id": "th_real", "turn_id": "tn_real"})
			h.c.raw(window, string(body), &application.OriginInfo{Origin: h.c.origin, IsMainFrame: true})
		}
		h.c.capture = func(context.Context) ([]byte, error) {
			return flatProbePixels(color.NRGBA{R: 250, G: 250, B: 250}), nil
		}
	})
	h.advance(1)
	event := h.phase(t, RecoveryPhaseUnverified)
	want := RecoveryProbe{MatchedCells: 0, DevicePixelRatio: 2, ViewportScale: 1, ProbeWidth: 17.6, RootZoom: 1.1, TopLayer: true}
	if event.Probe == nil || *event.Probe != want || event.ThreadID != "th_real" || event.TurnID != "tn_real" {
		t.Fatalf("page geometry or attribution did not reach the journal: %+v probe=%+v", event, event.Probe)
	}
}

func TestRecoveryProbeGeometryIsOptionalAndBounded(t *testing.T) {
	for _, tc := range []struct {
		message string
		want    recoveryProbeGeometry
	}{
		{`{"dpr":2,"viewport_scale":1.23456,"probe_width":16,"root_zoom":1.25,"top_layer":true}`, recoveryProbeGeometry{DevicePixelRatio: 2, ViewportScale: 1.235, ProbeWidth: 16, RootZoom: 1.25, TopLayer: true}},
		{`{"dpr":1e9,"viewport_scale":-1,"probe_width":5000,"root_zoom":0}`, recoveryProbeGeometry{}},
		{`{"dpr":"2","top_layer":true}`, recoveryProbeGeometry{}},
		{`{}`, recoveryProbeGeometry{}},
		{`not json`, recoveryProbeGeometry{}},
	} {
		if got := readRecoveryProbeGeometry(tc.message); got != tc.want {
			t.Fatalf("%s: got %+v want %+v", tc.message, got, tc.want)
		}
	}
}

func TestProbeMatchedCellsExplainsWithoutDecidingHealth(t *testing.T) {
	first := color.NRGBA{R: 50, G: 70, B: 90, A: 255}
	second := color.NRGBA{R: 205, G: 185, B: 165, A: 255}
	const challenge = "a53c9e1172d4b608"
	if got := probeMatchedCells(probePixels(challenge, first, second, 9, 13, true), first, second, challenge); got != 64 {
		t.Fatalf("complete pattern counted %d cells", got)
	}
	if got := probeMatchedCells(invertProbeCell(probePixels(challenge, first, second, 0, 0, false)), first, second, challenge); got != 63 {
		t.Fatalf("one changed cell counted %d cells", got)
	}
	if got := probeMatchedCells(scaledProbePixels(challenge, first, second, 3), first, second, challenge); got <= 0 || got >= 64 {
		t.Fatalf("zoomed pattern counted %d cells", got)
	}
	for _, pixels := range [][]byte{nil, flatProbePixels(color.NRGBA{R: 250, G: 250, B: 250})} {
		if got := probeMatchedCells(pixels, first, second, challenge); got != 0 {
			t.Fatalf("missing pattern counted %d cells", got)
		}
	}
	if got := probeMatchedCells(probePixels(challenge, first, second, 0, 0, false), first, second, "zz"); got != 0 {
		t.Fatalf("invalid challenge counted %d cells", got)
	}
}

func TestOnlyUnverifiedProbesStayOutOfTheTrace(t *testing.T) {
	for _, phase := range []string{"probe_failed", "reloading", "replacing", "ready", "recovered", "exhausted", "replacement_failed", "suspended", "resumed"} {
		if (RecoveryDiagnostic{Phase: phase}).JournalOnly() {
			t.Fatalf("%s left the Trace", phase)
		}
	}
	if !(RecoveryDiagnostic{Phase: RecoveryPhaseUnverified}).JournalOnly() {
		t.Fatal("unverified liveness entered the Trace")
	}
}
