//go:build windows
// +build windows

package reconcile

import (
	"os"
	"syscall"
	"time"
)

// Win32 values, written here because the syscall package of the oldest Go
// this module builds with need not export them.
const (
	fileWriteAttributes      = 0x00000100 // FILE_WRITE_ATTRIBUTES
	fileFlagOpenReparsePoint = 0x00200000 // FILE_FLAG_OPEN_REPARSE_POINT: open the link, not its target
	fileFlagBackupSemantics  = 0x02000000 // FILE_FLAG_BACKUP_SEMANTICS: needed to open a directory link
)

// setLinkTime sets the symbolic link at path's own access and modification
// times to t, without following it: the link itself is opened
// (FILE_FLAG_OPEN_REPARSE_POINT) and its times set on that handle.
func setLinkTime(path string, t time.Time) error {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return &os.PathError{Op: "set link time", Path: path, Err: err}
	}
	h, err := syscall.CreateFile(p, fileWriteAttributes,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE,
		nil, syscall.OPEN_EXISTING, fileFlagOpenReparsePoint|fileFlagBackupSemantics, 0)
	if err != nil {
		return &os.PathError{Op: "set link time", Path: path, Err: err}
	}
	defer syscall.CloseHandle(h)
	ft := syscall.NsecToFiletime(t.UnixNano())
	if err := syscall.SetFileTime(h, nil, &ft, &ft); err != nil {
		return &os.PathError{Op: "set link time", Path: path, Err: err}
	}
	return nil
}
