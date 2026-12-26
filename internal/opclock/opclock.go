// Package opclock is the clock an operation reads for the time of the
// folders it makes or changes.
package opclock

import "time"

// Now is the clock. Tests set it.
var Now = time.Now

// Hold reads the clock once and makes that the answer until the returned
// function is called, so an operation made of several steps has one time.
// It is for a command, which runs one operation at a time: two holds at
// once, or a read from another goroutine meanwhile, would share the clock.
func Hold() (release func()) {
	saved, now := Now, Now()
	Now = func() time.Time { return now }
	return func() { Now = saved }
}
