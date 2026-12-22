package update

import (
	"os"

	"github.com/LubyRuffy/eino-swarm/internal/atomicfile"
	"github.com/LubyRuffy/eino-swarm/internal/lease"
	"golang.org/x/sys/windows"
)

func windowsBuildAt(path, version string) lease.Build {
	file, err := atomicfile.Open(path)
	if err != nil {
		return lease.Build{}
	}
	defer file.Close()
	return windowsBuildAtFile(file, version)
}

func windowsBuildAtFile(file *os.File, version string) lease.Build {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(windows.Handle(file.Fd()), &info); err != nil {
		return lease.Build{}
	}
	return lease.Build{Version: version, Dev: uint64(info.VolumeSerialNumber), Ino: uint64(info.FileIndexHigh)<<32 | uint64(info.FileIndexLow)}
}
