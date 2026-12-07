package hostrecovery

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// CheckDataKernelSupport checks guarded path access without creating any files.
func CheckDataKernelSupport() error {
	fd, err := unix.Openat2(unix.AT_FDCWD, ".", &unix.OpenHow{
		Flags:   unix.O_PATH | unix.O_DIRECTORY | unix.O_CLOEXEC,
		Resolve: dataPathResolve,
	})
	if err == nil {
		return unix.Close(fd)
	}
	if !errors.Is(err, unix.ENOSYS) {
		return fmt.Errorf("check openat2 support for the systemd host service: %w", err)
	}
	fd, err = unix.Open(".", unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("check directory descriptors for the systemd host service: %w", err)
	}
	defer unix.Close(fd)
	if _, err := dataMountID(fd); err != nil {
		return fmt.Errorf("host service requires openat2 or readable kernel mount IDs: %w", err)
	}
	return nil
}

func openDataEntry(dir *os.File, name string, flags int, mode uint32) (*os.File, error) {
	// A single child name keeps lookup beneath the pinned parent on both paths.
	if name == "" || name == "." || name == ".." || strings.Contains(name, "/") {
		return nil, &os.PathError{Op: "open private data path", Path: name, Err: unix.EINVAL}
	}
	fd, err := unix.Openat2(int(dir.Fd()), name, &unix.OpenHow{
		Flags:   uint64(flags | unix.O_CLOEXEC | unix.O_NOFOLLOW),
		Mode:    uint64(mode),
		Resolve: dataPathResolve,
	})
	if errors.Is(err, unix.ENOSYS) {
		fd, err = openLegacyDataEntry(int(dir.Fd()), name, flags, mode)
	}
	if err != nil {
		return nil, &os.PathError{Op: "open private data path", Path: name, Err: err}
	}
	return os.NewFile(uintptr(fd), name), nil
}

func openLegacyDataEntry(parent int, name string, flags int, mode uint32) (int, error) {
	parentMount, err := dataMountID(parent)
	if err != nil {
		return -1, err
	}
	if flags&unix.O_CREAT != 0 {
		// Exclusive creation cannot follow or open a pre-existing object,
		// including symlinks and bind mounts. The new inode is on parent.
		if flags&unix.O_EXCL == 0 {
			return -1, unix.EINVAL
		}
		return unix.Openat(parent, name, flags|unix.O_CLOEXEC|unix.O_NOFOLLOW, mode)
	}
	pin, err := unix.Openat(parent, name, unix.O_PATH|unix.O_CLOEXEC|unix.O_NOFOLLOW|flags&unix.O_DIRECTORY, 0)
	if err != nil {
		return -1, err
	}
	var st unix.Stat_t
	if err = unix.Fstat(pin, &st); err == nil {
		if st.Mode&unix.S_IFMT == unix.S_IFLNK {
			err = unix.ELOOP
		} else {
			var childMount uint64
			childMount, err = dataMountID(pin)
			if err == nil && childMount != parentMount {
				err = unix.EXDEV
			}
		}
	}
	if err == nil && flags&unix.O_PATH != 0 {
		return pin, nil
	}
	defer unix.Close(pin)
	if err != nil {
		return -1, err
	}
	if kind := st.Mode & unix.S_IFMT; kind != unix.S_IFDIR && kind != unix.S_IFREG {
		return -1, unix.EINVAL
	}
	// Reopen the pinned inode after checking it, without a new name lookup.
	return unix.Open("/proc/self/fd/"+strconv.Itoa(pin), flags|unix.O_CLOEXEC, mode)
}

func dataMountID(fd int) (uint64, error) {
	info, err := os.Open("/proc/self/fdinfo/" + strconv.Itoa(fd))
	if err != nil {
		return 0, err
	}
	defer info.Close()
	var fs unix.Statfs_t
	if err := unix.Fstatfs(int(info.Fd()), &fs); err != nil {
		return 0, err
	}
	if fs.Type != unix.PROC_SUPER_MAGIC {
		return 0, errors.New("file descriptor metadata must come from procfs")
	}
	data, err := io.ReadAll(info)
	if err != nil {
		return 0, err
	}
	return parseDataMountID(string(data))
}

func parseDataMountID(data string) (uint64, error) {
	for _, line := range strings.Split(data, "\n") {
		if value, ok := strings.CutPrefix(line, "mnt_id:"); ok {
			id, err := strconv.ParseUint(strings.TrimSpace(value), 10, 64)
			if err == nil && id != 0 {
				return id, nil
			}
			break
		}
	}
	return 0, errors.New("the kernel did not provide a valid file descriptor mount ID")
}
