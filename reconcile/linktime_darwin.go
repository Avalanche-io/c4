//go:build darwin
// +build darwin

package reconcile

import (
	"os"
	"syscall"
	"time"
)

// setLinkTime sets the symbolic link at path's own access and modification
// times to t, without following it: the link itself is opened (O_SYMLINK)
// and its times set through that descriptor (futimes). Darwin's syscall
// package has no lutimes or utimensat.
func setLinkTime(path string, t time.Time) error {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_SYMLINK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return &os.PathError{Op: "set link time", Path: path, Err: err}
	}
	defer syscall.Close(fd)
	tv := syscall.NsecToTimeval(t.UnixNano())
	if err := syscall.Futimes(fd, []syscall.Timeval{tv, tv}); err != nil {
		return &os.PathError{Op: "set link time", Path: path, Err: err}
	}
	return nil
}
