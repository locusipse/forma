//go:build !darwin

package cli

import (
	"strconv"
	"syscall"
)

// fileID is what stays of a folder across restarts: its inode, where the system
// gives no time it was made. The device number does not stay.
func fileID(stat *syscall.Stat_t) string {
	return strconv.FormatUint(uint64(stat.Ino), 10)
}
