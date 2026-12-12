//go:build !windows
// +build !windows

package store

import "syscall"

// extraNotFiles adds the non-files only a Unix host can make: a named pipe.
func extraNotFiles() map[string]func(p string) error {
	return map[string]func(p string) error{
		"named pipe": func(p string) error { return syscall.Mkfifo(p, 0o644) },
	}
}
