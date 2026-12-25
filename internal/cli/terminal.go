package cli

import (
	"os"
	"syscall"
	"unsafe"
)

// terminal reports whether f is a terminal: only one has terminal settings to
// read. /dev/null is a character device too, so the file's mode does not tell.
func terminal(f *os.File) bool {
	var settings syscall.Termios
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), uintptr(termiosRequest), uintptr(unsafe.Pointer(&settings)))
	return errno == 0
}
