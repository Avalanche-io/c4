//go:build !darwin && !freebsd && !linux && !windows
// +build !darwin,!freebsd,!linux,!windows

package main

import "os"

// fileIsTerminal reports whether f is a character device. Here a
// terminal's settings are not read, so /dev/null counts as one too.
func fileIsTerminal(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}
