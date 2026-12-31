package cli

import (
	"fmt"
	"syscall"
)

// fileID is what stays of a folder across restarts: its inode and when it was
// made. The device number does not.
func fileID(stat *syscall.Stat_t) string {
	return fmt.Sprintf("%d:%d.%09d", stat.Ino, stat.Birthtimespec.Sec, stat.Birthtimespec.Nsec)
}
