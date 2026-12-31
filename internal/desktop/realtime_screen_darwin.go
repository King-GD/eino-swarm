//go:build darwin && cgo

package desktop

/*
#cgo LDFLAGS: -framework CoreMedia -framework CoreImage -framework CoreVideo
#include <stdlib.h>
char *zwaiRealtimeScreen(const char *action, const char *token);
*/
import "C"
import "unsafe"

func nativeRealtimeScreen(action, token string) string {
	a, t := C.CString(action), C.CString(token)
	defer C.free(unsafe.Pointer(a))
	defer C.free(unsafe.Pointer(t))
	result := C.zwaiRealtimeScreen(a, t)
	defer C.free(unsafe.Pointer(result))
	return C.GoString(result)
}
