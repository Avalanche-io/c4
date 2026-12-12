//go:build windows
// +build windows

package store

// extraNotFiles adds nothing on Windows, which has no named pipes in a
// filesystem.
func extraNotFiles() map[string]func(p string) error { return nil }
