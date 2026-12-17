//go:build darwin

package desktop

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa -framework WebKit
#include "recovery_snapshot_darwin.h"
#include <stdlib.h>
int zwaiPresentedCaptureAvailable(void);
*/
import "C"

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

var snapshotRequests sync.Map
var snapshotSequence atomic.Uint64

type recoverySnapshotRequest struct {
	challenge string
	verified  atomic.Bool
	reply     chan error
}

var requestRecoverySnapshot = func(ctx context.Context, window application.Window, id uint64) {
	application.InvokeAsync(func() {
		if ctx.Err() == nil {
			C.zwaiRecoverySnapshot(window.NativeWindow(), C.uint64_t(id))
		}
	})
}

func rendererRecoveryAvailable() bool { return true }

func executeRecoveryProbe(window application.Window, script string) {
	application.InvokeAsync(func() {
		text := C.CString(script)
		defer C.free(unsafe.Pointer(text))
		C.zwaiRecoveryEvaluate(window.NativeWindow(), text)
	})
}

func checkRecoverySnapshot(ctx context.Context, window application.Window, challenge string) error {
	id := snapshotSequence.Add(1)
	reply := make(chan error, 1)
	snapshotRequests.Store(id, &recoverySnapshotRequest{challenge: challenge, reply: reply})
	defer snapshotRequests.Delete(id)
	if ctx.Err() == nil {
		requestRecoverySnapshot(ctx, window, id)
	}
	select {
	case result := <-reply:
		return result
	case <-ctx.Done():
		return ctx.Err()
	}
}

//export desktopSnapshotPaint
func desktopSnapshotPaint(request C.uint64_t, edge, body *C.uchar) C.int {
	value, ok := snapshotRequests.Load(uint64(request))
	if !ok {
		return 0
	}
	pending := value.(*recoverySnapshotRequest)
	row := unsafe.Slice((*byte)(unsafe.Pointer(edge)), 256*4)
	if !matchesRecoveryPaint(pending.challenge, row) {
		return 0
	}
	const width, height = C.zwaiPresentedSampleWidth, C.zwaiPresentedSampleHeight
	samples := unsafe.Slice((*byte)(unsafe.Pointer(body)), width*height*4)
	if blank, known := frameBody(samples, width, height); blank || !known {
		return 0
	}
	pending.verified.Store(true)
	return 1
}

func verifyRecoveryPaint(request uint64, pixels []byte, width int) bool {
	if width < 1 || len(pixels) < width*4 || len(pixels)%(width*4) != 0 {
		return false
	}
	data := C.CBytes(pixels)
	defer C.free(data)
	space := C.CGColorSpaceCreateWithName(C.kCGColorSpaceSRGB)
	defer C.CGColorSpaceRelease(space)
	bitmap := C.CGBitmapContextCreate(data, C.size_t(width), C.size_t(len(pixels)/(width*4)), 8, C.size_t(width*4), space, C.kCGImageAlphaPremultipliedLast|C.kCGBitmapByteOrder32Big)
	if bitmap == 0 {
		return false
	}
	defer C.CGContextRelease(bitmap)
	image := C.CGBitmapContextCreateImage(bitmap)
	defer C.CGImageRelease(image)
	return C.zwaiVerifyRecoveryImage(C.uint64_t(request), image) != 0
}

//export desktopSnapshotResult
func desktopSnapshotResult(request C.uint64_t, status C.int) {
	deliverRecoverySnapshot(uint64(request), int(status))
}

//export presentedFrameStatus
func presentedFrameStatus(pixels *C.uchar, length C.int, width C.int, height C.int) C.int {
	if pixels == nil || length < 1 {
		return 0
	}
	view := unsafe.Slice((*byte)(unsafe.Pointer(pixels)), int(length))
	return C.int(presentedSampleStatus(view, int(width), int(height)))
}

func presentedCaptureAvailable() bool {
	return C.zwaiPresentedCaptureAvailable() != 0
}

func presentedFrameStatusFromSample(pixels []byte, width, height int) int {
	if len(pixels) == 0 {
		return int(presentedFrameStatus(nil, 0, C.int(width), C.int(height)))
	}
	buf := C.CBytes(pixels)
	defer C.free(buf)
	return int(presentedFrameStatus((*C.uchar)(buf), C.int(len(pixels)), C.int(width), C.int(height)))
}

func deliverRecoverySnapshot(request uint64, status int) {
	value, ok := snapshotRequests.LoadAndDelete(request)
	if !ok {
		return
	} // A timed-out snapshot can complete after replacement began.
	pending := value.(*recoverySnapshotRequest)
	var result error
	switch {
	case status == recoveryPresentationBlank:
		result = errPresentedFrameBlank
	case status != 0:
		result = fmt.Errorf("native renderer snapshot failed (code %d)", status)
	case !pending.verified.Load():
		result = errRecoveryPaintMismatch
	}
	pending.reply <- result
}
