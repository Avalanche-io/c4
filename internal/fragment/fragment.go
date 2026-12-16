// Package fragment refuses a fragment where a tree is read, for core's
// packages outside c4m: a manifest whose Base is set is the section after
// that base, and describes no tree until the base is constructed.
package fragment

import "github.com/Avalanche-io/c4/c4m"

// Whole returns nil for a manifest that names no base, and for a fragment
// (a manifest whose Base is set: the section after that base) the c4m
// package's own refusal of it as a tree, the error Validate gives for one:
// it wraps c4m.ErrUnresolvedBase and names the base. The listing
// expander's, the reconciler's and the scanner's functions that read a
// manifest as a tree ask it first.
func Whole(m *c4m.Manifest) error {
	if m == nil || m.Base.IsNil() {
		return nil
	}
	return m.Validate()
}

// MustBeWhole panics with Whole's error, for a function that reads a
// manifest as a tree and has no error to return.
func MustBeWhole(m *c4m.Manifest) {
	if err := Whole(m); err != nil {
		panic(err)
	}
}
