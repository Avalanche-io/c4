package c4m

import "fmt"

// A c4m whose first line is a bare C4 ID is a fragment: the section after
// that base, a message fragment, not a description of a tree. It is made
// whole by constructing its base (DecodeResolved, ResolveBase,
// ResolveBaseID), or it is refused, naming what is missing: a fragment
// describes no tree until its base chain is constructed in full (the
// maintainer's ruling of 2026-12-16; SPECIFICATION.md, "First-Line Bare
// C4 ID (External Base Reference)").
//
// Only what concerns a fragment as a fragment takes one: the decoder, the
// encoder (which writes the base line first, so it round-trips), the Base
// field, Validate (which says it is a fragment), the functions that
// construct the base, and navigating or editing its own lines (AddEntry,
// Children, GetEntry and the rest, which describe the section's lines and
// nothing more). Every function that reads the entries as a tree refuses
// one with the error of fragmentOf, naming the base: through 1.0.27 they
// took the section for the whole tree (ComputeC4ID gave the section's ID,
// Validate passed it, the filters and diffs answered for it).

// fragmentOf returns nil for a manifest with no base, and for one that
// names a base the error that refuses it as a tree: it wraps
// ErrUnresolvedBase and names the base.
func fragmentOf(m *Manifest) error {
	if m == nil || m.Base.IsNil() {
		return nil
	}
	return fmt.Errorf("%w %s: this c4m is a fragment, the section after that base, and describes no tree until the base is constructed (DecodeResolved, ResolveBase)",
		ErrUnresolvedBase, m.Base)
}

// mustBeWhole panics with fragmentOf's error, for the functions that read
// a manifest as a tree and have no error to return (as ApplyPatch panics
// on a malformed manifest).
func mustBeWhole(ms ...*Manifest) {
	for _, m := range ms {
		if err := fragmentOf(m); err != nil {
			panic(err)
		}
	}
}
