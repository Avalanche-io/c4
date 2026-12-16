package c4m

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// A fragment (a c4m whose first line is a bare C4 ID: the section after a
// base, as `c4 diff A.c4m B/` writes it) round-trips through the decoder
// and the encoder, base line first, and every function that reads entries
// as a tree refuses it, naming the base. Through 1.0.27 the encoder dropped
// the base line, so the section read back as a whole c4m, and each of
// these answered for the section as if it were the tree.

// fragmentFixture is d1 decoded (Base = A's C4 ID, the section's entries),
// with A and B.
func fragmentFixture(t *testing.T) (frag, a, b *Manifest, d1 []byte) {
	t.Helper()
	a, b, _, d1 = fixtureD1(t)
	frag, err := Unmarshal(d1)
	if err != nil {
		t.Fatal(err)
	}
	if frag.Base != a.ComputeC4ID() {
		t.Fatalf("decoded base %s, want A's %s", frag.Base, a.ComputeC4ID())
	}
	return frag, a, b, d1
}

func wantFragment(t *testing.T, what string, err error, frag *Manifest) {
	t.Helper()
	if err == nil {
		t.Errorf("%s: took the fragment as a tree", what)
		return
	}
	if !errors.Is(err, ErrUnresolvedBase) || !strings.Contains(err.Error(), frag.Base.String()) {
		t.Errorf("%s: the refusal does not wrap ErrUnresolvedBase naming %s: %v", what, frag.Base, err)
	}
}

// panics runs fn and returns the error it panicked with, or nil.
func panics(fn func()) (err error) {
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(error); ok {
				err = e
			} else {
				err = fmt.Errorf("%v", r)
			}
		}
	}()
	fn()
	return nil
}

func TestAFragmentRoundTripsBaseLineFirst(t *testing.T) {
	frag, _, _, d1 := fragmentFixture(t)
	out := marshal(t, frag)
	if !bytes.Equal(out, d1) {
		t.Errorf("Marshal of the decoded fragment:\n%swant the fragment as read:\n%s", out, d1)
	}
	formatted, err := Format(d1)
	if err != nil || !bytes.Equal(formatted, d1) {
		t.Errorf("Format: %v\n%s", err, formatted)
	}
	back, err := Unmarshal(out)
	if err != nil || back.Base != frag.Base || !bytes.Equal(marshal(t, back), out) {
		t.Errorf("Unmarshal(Marshal(fragment)): %v, base %s", err, back.Base)
	}
}

func TestEveryTreeReaderRefusesAFragment(t *testing.T) {
	frag, a, b, d1 := fragmentFixture(t)
	sub := subOf(t, b)

	wantFragment(t, "ComputeC4ID", panics(func() { frag.ComputeC4ID() }), frag)
	wantFragment(t, "Canonical", panics(func() { _ = frag.Canonical() }), frag)
	wantFragment(t, "GetEntry", panics(func() { frag.GetEntry("sub/") }), frag)
	wantFragment(t, "WriteCanonical", frag.WriteCanonical(&bytes.Buffer{}), frag)
	wantFragment(t, "Validate", frag.Validate(), frag)
	if err := frag.Validate(); err != nil && !strings.Contains(err.Error(), "fragment") {
		t.Errorf("Validate does not say it is a fragment: %v", err)
	}
	_, err := Diff(ManifestSource{frag}, ManifestSource{b})
	wantFragment(t, "Diff, old side", err, frag)
	_, err = Diff(ManifestSource{b}, ManifestSource{frag})
	wantFragment(t, "Diff, new side", err, frag)
	wantFragment(t, "PatchDiff, old side", panics(func() { PatchDiff(frag, b) }), frag)
	wantFragment(t, "PatchDiff, new side", panics(func() { PatchDiff(b, frag) }), frag)
	_, _, err = Merge(nil, frag, b)
	wantFragment(t, "Merge, local", err, frag)
	_, _, err = Merge(nil, b, frag)
	wantFragment(t, "Merge, remote", err, frag)
	_, _, err = Merge(frag, b, b)
	wantFragment(t, "Merge, base", err, frag)
	wantFragment(t, "FilterByPath", panics(func() { frag.FilterByPath("*.txt") }), frag)
	wantFragment(t, "FilterByPrefix", panics(func() { frag.FilterByPrefix("sub/") }), frag)
	wantFragment(t, "PathList", panics(func() { frag.PathList() }), frag)
	wantFragment(t, "DetectSequences", panics(func() { DetectSequences(frag) }), frag)
	wantFragment(t, "SequenceDetector.DetectSequences", panics(func() { NewSequenceDetector(2).DetectSequences(frag) }), frag)
	_, _, err = NewSequenceExpander(SequenceEmbedded).ExpandManifest(frag)
	wantFragment(t, "ExpandManifest", err, frag)
	_, err = NewSequenceExpander(SequenceEmbedded).ExpandRange(frag, frag.Entries[0])
	wantFragment(t, "ExpandRange", err, frag)
	_, err = frag.ExtractSubtree("sub/")
	wantFragment(t, "ExtractSubtree", err, frag)
	_, err = frag.InjectSubtree("sub/", b)
	wantFragment(t, "InjectSubtree, receiver", err, frag)
	_, err = b.InjectSubtree(b.EntryPath(sub), frag)
	wantFragment(t, "InjectSubtree, the subtree", err, frag)
	wantFragment(t, "ApplyPatch, the base a fragment", panics(func() { ApplyPatch(frag, b) }), frag)

	sections, err := DecodePatchChain(bytes.NewReader(d1))
	if err != nil {
		t.Fatal(err)
	}
	wantFragment(t, "ResolvePatchChain of a fragment's sections", panics(func() { ResolvePatchChain(sections, 0) }), frag)

	src := newListingSource()
	id := src.put(d1)
	_, err = NewManifestCache(src).Get(id)
	wantFragment(t, "ManifestCache.Get", err, frag)

	// A fragment applied to the state its base names gives B; applied to
	// any other, it is refused, naming both.
	if got := ApplyPatch(a, frag); !bytes.Equal(marshal(t, got), marshal(t, b)) {
		t.Errorf("ApplyPatch(A, fragment):\n%swant B:\n%s", marshal(t, got), marshal(t, b))
	}
	err = panics(func() { ApplyPatch(b, frag) })
	if !errors.Is(err, ErrPatchIDMismatch) || !strings.Contains(err.Error(), frag.Base.String()) {
		t.Errorf("ApplyPatch(B, fragment over A): %v", err)
	}
}
