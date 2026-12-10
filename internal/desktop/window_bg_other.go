//go:build !darwin

package desktop

var systemPrefersDark = func() bool {
	return true
}
