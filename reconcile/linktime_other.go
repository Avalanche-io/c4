//go:build !darwin && !linux && !windows
// +build !darwin,!linux,!windows

package reconcile

import (
	"errors"
	"os"
	"time"
)

// errLinkTime is returned where this package has no standard-library call
// that sets a link's own time without following it. The release targets
// (darwin, linux and windows) all have one.
var errLinkTime = errors.New("setting a link's own time is not supported on this platform")

// setLinkTime reports that the link's time could not be set: the link is
// written, and the apply names it rather than claiming the tree matches.
func setLinkTime(path string, _ time.Time) error {
	return &os.PathError{Op: "set link time", Path: path, Err: errLinkTime}
}
