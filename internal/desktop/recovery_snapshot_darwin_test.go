//go:build darwin

package desktop

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func webkitImageFixture(challenge string) []byte {
	frame := solidFrame(256, 120, 255, 255, 255, 255)
	copy(frame, recoveryPaintFixture(challenge))
	paintRect(frame, 256, 45, 52, 88, 60, 24, 24, 24, 255)
	return frame
}

func TestUnverifiedNativeSuccessCannotCommitSuccessor(t *testing.T) {
	previous := requestRecoverySnapshot
	t.Cleanup(func() { requestRecoverySnapshot = previous })
	requestRecoverySnapshot = func(_ context.Context, _ application.Window, id uint64) {
		deliverRecoverySnapshot(id, 0)
	}
	committed := make(chan struct{}, 1)
	harness := newRecoveryHarness(t, 0, func(harness *recoveryHarness) {
		harness.c.opts.Ready = func(context.Context) error { committed <- struct{}{}; return nil }
		harness.c.capture = func(ctx context.Context, challenge string) error {
			return checkRecoverySnapshot(ctx, nil, challenge)
		}
	})
	harness.advance(1)
	select {
	case event := <-harness.phases:
		if event.Phase != "probe_failed" || event.Reason != "snapshot_mismatch" {
			t.Fatalf("unverified WebKit frame: %+v", event)
		}
	case <-committed:
		t.Fatal("successor accepted an unverified image")
	case <-time.After(time.Second):
		t.Fatal("missing capture decision")
	}
}

func TestNativeSnapshotCancellationDropsLateCallbacksWithoutRetainingRequests(t *testing.T) {
	previous := requestRecoverySnapshot
	defer func() { requestRecoverySnapshot = previous }()
	const challenge = "a53c9e1172d4b608"
	for _, status := range []int{0, 1, 2, 3, 4, 5} {
		requestRecoverySnapshot = func(_ context.Context, _ application.Window, id uint64) {
			if status == 0 && !verifyRecoveryPaint(id, webkitImageFixture(challenge), 256) {
				t.Fatal("current WebKit pixels rejected")
			}
			deliverRecoverySnapshot(id, status)
			deliverRecoverySnapshot(id, recoveryPresentationBlank)
		}
		err := checkRecoverySnapshot(context.Background(), nil, challenge)
		if status == 0 {
			if err != nil {
				t.Fatalf("valid snapshot missing: %v", err)
			}
		} else if err == nil || errors.Is(err, errPresentedFrameBlank) {
			t.Fatal("native snapshot failure was accepted")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := checkRecoverySnapshot(ctx, nil, challenge); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
	deliverRecoverySnapshot(snapshotSequence.Load(), 0)
	if verifyRecoveryPaint(snapshotSequence.Load(), webkitImageFixture(challenge), 256) {
		t.Fatal("late paint accepted")
	}
	count := 0
	snapshotRequests.Range(func(_, _ any) bool { count++; return true })
	if count != 0 {
		t.Fatalf("timed out snapshots retained %d requests", count)
	}
}

// The framework is loaded by name at runtime. A missed lookup would leave a
// flat window marked healthy, and the compiler cannot see that.
func TestCurrentProcessWindowCaptureIsAvailable(t *testing.T) {
	if !presentedCaptureAvailable() {
		t.Fatal("current-process window capture is not available")
	}
}

func TestStaleOrBlankWebKitPixelsFailWithoutWindowCapture(t *testing.T) {
	previous := requestRecoverySnapshot
	defer func() { requestRecoverySnapshot = previous }()
	host := wailsRecoveryHost{}
	const challenge = "a53c9e1172d4b608"
	for name, pixels := range map[string][]byte{
		"missing": nil,
		"blank":   solidFrame(256, 120, 255, 255, 255, 255),
		"stale":   webkitImageFixture("a53c9e1172d4b609"),
	} {
		requestRecoverySnapshot = func(_ context.Context, _ application.Window, id uint64) {
			if verifyRecoveryPaint(id, pixels, 256) {
				t.Errorf("%s snapshot passed verification", name)
			}
			deliverRecoverySnapshot(id, 0)
		}
		if err := host.Snapshot(context.Background(), challenge); !errors.Is(err, errRecoveryPaintMismatch) {
			t.Fatalf("%s snapshot produced %v", name, err)
		}
	}
}

func TestReplayingLastWebKitImageCannotRenewHealth(t *testing.T) {
	previous := requestRecoverySnapshot
	t.Cleanup(func() { requestRecoverySnapshot = previous })
	var frozen []byte
	requestRecoverySnapshot = func(_ context.Context, _ application.Window, id uint64) {
		verifyRecoveryPaint(id, frozen, 256)
		deliverRecoverySnapshot(id, 0)
	}
	harness := newRecoveryHarness(t, 0, func(harness *recoveryHarness) {
		harness.c.capture = func(ctx context.Context, challenge string) error {
			if frozen == nil {
				frozen = webkitImageFixture(challenge)
			}
			return checkRecoverySnapshot(ctx, nil, challenge)
		}
	})
	harness.advance(1)
	harness.phase(t, "ready")
	for round := 0; round < 3; round++ {
		harness.advance(int(recoveryProbeInterval / time.Second))
		if failure := harness.phase(t, "probe_failed"); failure.Reason != "snapshot_mismatch" {
			t.Fatalf("stale image: %+v", failure)
		}
	}
	harness.advance(int(recoveryProbeInterval / time.Second))
	harness.action(t, "reload")
}

func TestFreshEdgeCannotApproveBlankWebKitBody(t *testing.T) {
	const challenge = "a53c9e1172d4b608"
	previous := requestRecoverySnapshot
	defer func() { requestRecoverySnapshot = previous }()
	for _, alpha := range []byte{0, 255} {
		frame := solidFrame(256, 120, alpha, alpha, alpha, alpha)
		copy(frame, recoveryPaintFixture(challenge))
		requestRecoverySnapshot = func(_ context.Context, _ application.Window, id uint64) {
			verifyRecoveryPaint(id, frame, 256)
			deliverRecoverySnapshot(id, 0)
		}
		if err := checkRecoverySnapshot(context.Background(), nil, challenge); !errors.Is(err, errRecoveryPaintMismatch) {
			t.Fatalf("fresh edge with blank body (alpha=%d) returned %v", alpha, err)
		}
	}
}

func TestRecoverySamplesTheSameImageAcrossBackingWidths(t *testing.T) {
	const challenge = "9c38746aef80df12"
	previous := requestRecoverySnapshot
	defer func() { requestRecoverySnapshot = previous }()
	edge := recoveryPaintFixture(challenge)
	for _, width := range []int{420, 981, 1280, 1962, 2560} {
		frame := solidFrame(width, 120, 255, 255, 255, 255)
		paintRect(frame, width, 45, 52, 88, 60, 24, 24, 24, 255)
		for column := range width {
			offset := (2*column + 1) * 256 / (2 * width) * 4
			copy(frame[column*4:column*4+4], edge[offset:offset+4])
		}
		requestRecoverySnapshot = func(_ context.Context, _ application.Window, id uint64) {
			verifyRecoveryPaint(id, frame, width)
			deliverRecoverySnapshot(id, 0)
		}
		if err := checkRecoverySnapshot(context.Background(), nil, challenge); err != nil {
			t.Fatalf("width %d: %v", width, err)
		}
	}
}

func TestPresentedFrameExportMatchesTheSampleDecision(t *testing.T) {
	const width, height = 80, 60
	flat := solidFrame(width, height, 249, 250, 251, 255)
	if presentedFrameStatusFromSample(nil, width, height) != 0 || presentedFrameStatusFromSample(flat, width, height) != recoveryPresentationBlank {
		t.Fatal("export did not preserve the blank decision")
	}
	content := append([]byte(nil), flat...)
	x0, y0, x1, y1 := presentationCellBounds(width, height, 3, 2)
	paintRect(content, width, x0, y0, x1, y1, 32, 36, 48, 255)
	if presentedFrameStatusFromSample(content, width, height) != 0 {
		t.Fatal("export reported readable content as blank")
	}
}

func TestBlankPresentationIsNotAGenericSnapshotFailure(t *testing.T) {
	previous := requestRecoverySnapshot
	defer func() { requestRecoverySnapshot = previous }()
	requestRecoverySnapshot = func(_ context.Context, _ application.Window, id uint64) {
		deliverRecoverySnapshot(id, recoveryPresentationBlank)
	}
	err := checkRecoverySnapshot(context.Background(), nil, "a53c9e1172d4b608")
	if !errors.Is(err, errPresentedFrameBlank) {
		t.Fatalf("blank frame became %v", err)
	}
}
