package desktop

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"regexp"
	"strconv"
	"strings"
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
				h.c.capture = func(ctx context.Context) ([]byte, error) {
					mu.Lock()
					defer mu.Unlock()
					signalWhenDelivered(ctx, captured, verified)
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
			if ready := h.phase(t, "ready"); ready.Reason != RecoveryReadyUnverified {
				t.Fatalf("liveness-only ready claimed verified pixels: %+v", ready)
			}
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

// signalWhenDelivered reports after the controller has queued or consumed this
// capture's result: the capture context ends only after the result send, or
// when the actor clears the probe that consumed it.
func signalWhenDelivered[T any](ctx context.Context, delivered chan<- T, value T) {
	go func() {
		<-ctx.Done()
		delivered <- value
	}()
}

// settleCapture waits for one delivered capture result and for the actor to
// consume it, so virtual time cannot outrun a live renderer's acknowledgement.
func settleCapture(t *testing.T, h *recoveryHarness, captured <-chan bool) bool {
	t.Helper()
	var verified bool
	select {
	case verified = <-captured:
	case <-time.After(time.Second):
		t.Fatal("probe capture result missing")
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
	if event := h.phase(t, "ready"); event.Attempt != 1 || event.Reason != RecoveryReadyUnverified {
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
	if ready := h.phase(t, "ready"); ready.Reason != "" {
		t.Fatalf("verified ready carried a liveness reason: %+v", ready)
	}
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

// A challenge the page drew but whose own capture failed is still history: a
// frame frozen on it must fail as stale rather than pass as unverified.
func TestFrameFrozenOnAChallengeWhoseCaptureFailedIsStale(t *testing.T) {
	var mu sync.Mutex
	var calls int
	var frozen []byte
	h := newRecoveryHarness(t, 0, func(h *recoveryHarness) {
		capture := h.c.capture
		h.c.capture = func(ctx context.Context) ([]byte, error) {
			pixels, err := capture(ctx)
			mu.Lock()
			defer mu.Unlock()
			calls++
			switch {
			case calls == 1:
				return pixels, err
			case calls == 2:
				frozen = pixels
				return nil, errors.New("capture failed")
			default:
				return append([]byte(nil), frozen...), nil
			}
		}
	})
	h.advance(1)
	h.phase(t, "ready")
	h.advance(int(recoveryProbeInterval / time.Second))
	if failure := h.phase(t, "probe_failed"); failure.Reason != "snapshot_error" {
		t.Fatalf("failed capture lost its category: %+v", failure)
	}
	h.advance(int(recoveryProbeInterval / time.Second))
	if failure := h.phase(t, "probe_failed"); failure.Reason != "snapshot_stale" {
		t.Fatalf("frame frozen on a drawn challenge passed as live: %+v", failure)
	}
	h.advance(30)
	h.phase(t, "reloading")
	h.action(t, "reload")
}

func TestChallengeHistoryKeepsVerifiedAndBoundedRecentDraws(t *testing.T) {
	first := color.NRGBA{R: 50, G: 70, B: 90, A: 255}
	second := color.NRGBA{R: 205, G: 185, B: 165, A: 255}
	token := func(i int) string { return fmt.Sprintf("a53c9e1172d4b6%02x", i) }
	var history recoveryChallengeHistory
	history.verified = recoveryChallenge{token: token(0), first: first, second: second}
	for i := 1; i <= recoveryStaleHistory+1; i++ {
		history.drawn(recoveryChallenge{token: token(i), first: first, second: second})
	}
	shows := func(i int) bool {
		return history.shows(probePixels(token(i), first, second, 0, 0, false), "ffffffffffffffff")
	}
	if !shows(0) || !shows(2) || !shows(recoveryStaleHistory+1) {
		t.Fatal("history lost the verified or a recent drawn challenge")
	}
	if shows(1) {
		t.Fatal("history kept more than its bound")
	}
	if history.shows(probePixels(token(5), first, second, 0, 0, false), token(5)) {
		t.Fatal("the current challenge counted as its own stale frame")
	}
}

// A failure or a reload ends an unverified streak, so the next document's
// first unverifiable probe is recorded again.
func TestUnverifiedStreakEndsOnFailureAndReload(t *testing.T) {
	var mu sync.Mutex
	mode := "flat"
	h := newRecoveryHarness(t, 0, func(h *recoveryHarness) {
		h.c.capture = func(context.Context) ([]byte, error) {
			mu.Lock()
			defer mu.Unlock()
			if mode == "error" {
				return nil, errors.New("capture failed")
			}
			return flatProbePixels(color.NRGBA{R: 250, G: 250, B: 250}), nil
		}
	})
	setMode := func(next string) { mu.Lock(); mode = next; mu.Unlock() }
	h.advance(1)
	h.phase(t, RecoveryPhaseUnverified)
	setMode("error")
	h.advance(int(recoveryProbeInterval / time.Second))
	h.phase(t, "probe_failed")
	setMode("flat")
	h.advance(int(recoveryProbeInterval / time.Second))
	h.phase(t, RecoveryPhaseUnverified)
	// The renderer stops answering; reload starts a new document.
	h.responsive.Store(false)
	h.advance(25)
	h.phase(t, "reloading")
	h.action(t, "reload")
	h.responsive.Store(true)
	body := strings.Replace(recoveryLocationBody(t, recoveryLocation{ThreadID: "th_real", ProjectID: "pr_real", DraftKey: "thread:th_real"}), `"document":0`, `"document":1`, 1)
	h.c.raw(h.c.window, body, &application.OriginInfo{Origin: h.c.origin, IsMainFrame: true})
	flushRecoveryLocations(t, h)
	h.advance(int(recoveryProbeInterval / time.Second))
	h.phase(t, RecoveryPhaseUnverified)
}

// Location restore discards the first challenge's receipt after the page drew
// it. A successor whose next snapshot is frozen on that challenge must fail as
// stale and must not commit on liveness.
func TestFrameFrozenOnAChallengeDiscardedByLocationRestoreIsStale(t *testing.T) {
	want := recoveryLocation{ThreadID: "th_selected", ProjectID: "pr_selected", DraftKey: "thread:th_selected"}
	var mu sync.Mutex
	var frozen []byte
	h := newRecoveryHarness(t, 1, func(h *recoveryHarness) {
		h.c.windowURL = want.windowURL(h.c.origin + "?shell=desktop&pid=42")
		h.c.opts.Ready = func(context.Context) error { h.actions <- "commit"; return nil }
		probe := h.c.probe
		h.c.probe = func(script string) {
			probe(script) // paints this challenge into h.pixels and acknowledges it
			mu.Lock()
			defer mu.Unlock()
			if frozen == nil {
				h.mu.Lock()
				frozen = append([]byte(nil), h.pixels...)
				h.mu.Unlock()
			}
		}
		h.c.capture = func(context.Context) ([]byte, error) {
			mu.Lock()
			defer mu.Unlock()
			return append([]byte(nil), frozen...), nil
		}
	})
	h.advance(1) // challenge A: drawn, receipt discarded while the scope is pending
	h.c.raw(h.c.window, recoveryLocationBody(t, want), &application.OriginInfo{Origin: h.c.origin, IsMainFrame: true})
	flushRecoveryLocations(t, h)
	h.advance(1) // challenge B: acknowledged, but the snapshot still shows A
	if failure := h.phase(t, "probe_failed"); failure.Reason != "snapshot_stale" {
		t.Fatalf("frame frozen on the restore-discarded challenge passed: %+v", failure)
	}
	h.advance(10)
	select {
	case action := <-h.actions:
		t.Fatalf("successor committed on a stale frame: %s", action)
	default:
	}
	for _, event := range drainRecoveryPhases(h) {
		if event.Phase == "ready" || event.Phase == RecoveryPhaseUnverified {
			t.Fatalf("stale frame reached readiness: %+v", event)
		}
	}
}

// Ordinary launch plays a modal brand splash that hides the first probe for a
// couple of seconds. Defer ready while a top-layer cover hides an unverified
// startup probe so native acceptance still sees a reason-free verified ready
// once the splash closes, while a recovery successor still commits immediately.
func TestStartupTopLayerDefersReadyUntilCoverCloses(t *testing.T) {
	var mu sync.Mutex
	coverOpen := true
	var last recordedProbe
	captured := make(chan bool, 16)
	h := newRecoveryHarness(t, 0, func(h *recoveryHarness) {
		window := h.c.window
		h.c.probe = func(script string) {
			probe := parseRecordedProbe(t, script)
			mu.Lock()
			last = probe
			open := coverOpen
			mu.Unlock()
			payload := map[string]any{"type": "zwai:recovery", "session": "session", "generation": 2, "challenge": probe.challenge,
				"dpr": 2, "viewport_scale": 1, "probe_width": 16, "root_zoom": 1, "thread_id": "th_real", "turn_id": "tn_real"}
			if open {
				payload["top_layer"] = true
			}
			body, _ := json.Marshal(payload)
			h.c.raw(window, string(body), &application.OriginInfo{Origin: h.c.origin, IsMainFrame: true})
		}
		h.c.capture = func(ctx context.Context) ([]byte, error) {
			mu.Lock()
			defer mu.Unlock()
			signalWhenDelivered(ctx, captured, !coverOpen)
			if coverOpen {
				return flatProbePixels(color.NRGBA{R: 250, G: 250, B: 250}), nil
			}
			return probePixels(last.challenge, last.first, last.second, 0, 0, false), nil
		}
	})
	h.advance(1)
	if unverified := h.phase(t, RecoveryPhaseUnverified); unverified.Probe == nil || !unverified.Probe.TopLayer {
		t.Fatalf("startup cover did not log top-layer probe_unverified: %+v", unverified)
	}
	settleCapture(t, h, captured)
	for _, event := range drainRecoveryPhases(h) {
		if event.Phase == "ready" {
			t.Fatalf("ordinary launch emitted pattern_unverified ready during top-layer cover: %+v", event)
		}
	}
	// While the splash stays open the renderer remains healthy and never reloads.
	for round := 0; round < 6; round++ {
		h.advance(int(recoveryProbeInterval / time.Second))
		settleCapture(t, h, captured)
	}
	select {
	case action := <-h.actions:
		t.Fatalf("top-layer cover triggered recovery: %s", action)
	default:
	}
	// Once the splash closes, the verified probe emits the sole reason-free ready.
	mu.Lock()
	coverOpen = false
	mu.Unlock()
	h.advance(int(recoveryProbeInterval / time.Second))
	if !settleCapture(t, h, captured) {
		t.Fatal("verified probe after cover close was not captured")
	}
	if ready := h.phase(t, "ready"); ready.Reason != "" {
		t.Fatalf("ready after splash close was not verified: %+v", ready)
	}

	// A recovery successor with a top-layer cover must still commit immediately.
	s := newRecoveryHarness(t, 1, func(h *recoveryHarness) {
		window := h.c.window
		h.c.opts.Ready = func(context.Context) error { h.actions <- "commit"; return nil }
		h.c.probe = func(script string) {
			probe := parseRecordedProbe(t, script)
			body, _ := json.Marshal(map[string]any{"type": "zwai:recovery", "session": "session", "generation": 2, "challenge": probe.challenge, "top_layer": true})
			h.c.raw(window, string(body), &application.OriginInfo{Origin: h.c.origin, IsMainFrame: true})
		}
		h.c.capture = func(context.Context) ([]byte, error) {
			return flatProbePixels(color.NRGBA{R: 250, G: 250, B: 250}), nil
		}
	})
	s.advance(1)
	s.phase(t, RecoveryPhaseUnverified)
	if ready := s.phase(t, "ready"); ready.Reason != RecoveryReadyUnverified {
		t.Fatalf("successor top-layer ready lost its reason: %+v", ready)
	}
	s.action(t, "commit")
}
