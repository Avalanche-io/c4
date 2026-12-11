//go:build linux
// +build linux

package reconcile

import (
	"os"
	"syscall"
	"time"
	"unsafe"
)

// The kernel ABI values of utimensat's flags, the same on every Linux
// architecture. The syscall package exports SYS_UTIMENSAT but not these.
const (
	atFDCWD           = -0x64 // AT_FDCWD: a path relative to the working directory
	atSymlinkNofollow = 0x100 // AT_SYMLINK_NOFOLLOW: act on a link, not its target
)

// setLinkTime sets the symbolic link at path's own access and modification
// times to t, without following it (utimensat with AT_SYMLINK_NOFOLLOW).
func setLinkTime(path string, t time.Time) error {
	p, err := syscall.BytePtrFromString(path)
	if err != nil {
		return &os.PathError{Op: "set link time", Path: path, Err: err}
	}
	ts := [2]syscall.Timespec{syscall.NsecToTimespec(t.UnixNano()), syscall.NsecToTimespec(t.UnixNano())}
	dirfd := atFDCWD
	_, _, errno := syscall.Syscall6(syscall.SYS_UTIMENSAT, uintptr(dirfd), uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&ts[0])), atSymlinkNofollow, 0, 0)
	if errno != 0 {
		return &os.PathError{Op: "set link time", Path: path, Err: errno}
	}
	return nil
}
