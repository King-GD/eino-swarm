// Package atomicfile publishes complete files without invalidating open readers.
package atomicfile

import "io"

// ReadFile returns the contents of one version, including during a replacement.
func ReadFile(path string) ([]byte, error) {
	f, err := Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}
