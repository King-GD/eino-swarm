//go:build unix

package atomicfile

import (
	"errors"
	"os"
)

// Open allows atomic replacement while the reader holds a complete version.
func Open(path string) (*os.File, error) { return os.Open(path) }

// Replace atomically publishes a same-volume file, preserving open readers.
func Replace(source, target string) error { return os.Rename(source, target) }

// Unix staging uses file identity checks in place of Windows share modes.
func CreateProtected(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0700)
}

func OpenProtected(path string) (*os.File, error) { return os.Open(path) }

// ReplaceHandle checks that the staging name still denotes the open file.
func ReplaceHandle(source *os.File, target string) error {
	held, err := source.Stat()
	if err != nil {
		return err
	}
	named, err := os.Lstat(source.Name())
	if err != nil {
		return err
	}
	if !os.SameFile(held, named) {
		return errors.New("staged update changed before replacement")
	}
	return Replace(source.Name(), target)
}
