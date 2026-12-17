//go:build !windows

package atomicfile

import "os"

// SyncDir flushes a directory after publishing a durable record.
func SyncDir(path string) error {
	directory, err := os.Open(path)
	if err != nil {
		return err
	}
	defer directory.Close()
	return directory.Sync()
}
