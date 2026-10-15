//go:build !linux && !darwin && !windows

package main

import "os"

// isTerminal is the fallback where this file has no ioctl wrapper. A pipe is
// not a character device. /dev/null is one, so auto stays text there.
func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}
