package main

import (
	"os"
	"syscall"
)

// fileIsTerminal reports whether f is a console. NUL is a character device
// but not a console.
func fileIsTerminal(f *os.File) bool {
	conn, err := f.SyscallConn()
	if err != nil {
		return false
	}
	var cerr error
	err = conn.Control(func(fd uintptr) {
		var mode uint32
		cerr = syscall.GetConsoleMode(syscall.Handle(fd), &mode)
	})
	return err == nil && cerr == nil
}
