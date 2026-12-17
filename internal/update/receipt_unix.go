//go:build unix

package update

import "os"

// CreateTemp already uses mode 0600.
func protectHostReceipt(*os.File) error { return nil }
