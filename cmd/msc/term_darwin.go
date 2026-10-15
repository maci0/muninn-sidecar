//go:build darwin

package main

import (
	"os"
	"syscall"
	"unsafe"
)

// tiocgeta is Darwin's TIOCGETA. It succeeds only on a terminal, so a pipe
// and /dev/null both fail it.
const tiocgeta = 0x40487413

func isTerminal(f *os.File) bool {
	var termios syscall.Termios
	_, _, errno := syscall.Syscall6(syscall.SYS_IOCTL, f.Fd(), tiocgeta, uintptr(unsafe.Pointer(&termios)), 0, 0, 0)
	return errno == 0
}
