//go:build unix

package atomicfile

import "os"

// Open allows atomic replacement while the reader holds a complete version.
func Open(path string) (*os.File, error) { return os.Open(path) }

// Replace atomically publishes a same-volume file, preserving open readers.
func Replace(source, target string) error { return os.Rename(source, target) }
