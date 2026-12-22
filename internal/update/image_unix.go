//go:build unix

package update

import (
	"os"
	"syscall"

	"github.com/LubyRuffy/eino-swarm/internal/lease"
)

// Use the native file identity in cross-platform installation tests.
func windowsBuildAt(path, version string) lease.Build { return lease.BuildAt(path, version) }

func windowsBuildAtFile(file *os.File, version string) lease.Build {
	info, err := file.Stat()
	if err != nil {
		return lease.Build{}
	}
	stat := info.Sys().(*syscall.Stat_t)
	return lease.Build{Version: version, Dev: uint64(stat.Dev), Ino: uint64(stat.Ino)}
}
