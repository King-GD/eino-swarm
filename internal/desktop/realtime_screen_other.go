//go:build !darwin || !cgo

package desktop

func nativeRealtimeScreen(action, token string) string { return "unavailable" }
