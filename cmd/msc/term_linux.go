//go:build linux

package main

import (
	"fmt"
	"os"
	"strings"
)

// isTerminal reports whether f is a terminal. The usual check is ioctl(TCGETS).
// Readlink of the fd matches it for a pipe, a file, /dev/null, and a pts, and
// it stays in the standard library: a pipe's target starts with "pipe:",
// /dev/null stays /dev/null, and a terminal is a pts or tty device.
func isTerminal(f *os.File) bool {
	target, err := os.Readlink(fmt.Sprintf("/proc/self/fd/%d", f.Fd()))
	if err != nil {
		return false
	}
	switch {
	case target == "/dev/console":
		return true
	case strings.HasPrefix(target, "/dev/pts/"):
		return true
	case strings.HasPrefix(target, "/dev/tty"):
		return true
	default:
		return false
	}
}
