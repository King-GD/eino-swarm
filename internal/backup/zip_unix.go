//go:build unix

package backup

import "golang.org/x/sys/unix"

// A regular file can turn into a pipe or link between the walk and the copy.
// Check the opened descriptor without waiting for a pipe writer.
const archiveReadFlags = unix.O_NONBLOCK | unix.O_NOFOLLOW
