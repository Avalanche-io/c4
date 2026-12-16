package c4m

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Avalanche-io/c4"
)

// identifyCanonical is what ComputeC4ID computed through 1.0.27's earlier
// work, kept here as the reference: the manifest copied and canonicalised,
// its canonical text written out, and c4.Identify of those bytes; the nil
// ID where the manifest names a path.
func identifyCanonical(m *Manifest) c4.ID {
	if refusePathNames(m) != nil {
		return c4.ID{}
	}
	cp := m.Copy()
	cp.Canonicalize()
	var buf bytes.Buffer
	if err := cp.WriteCanonical(&buf); err != nil {
		return c4.ID{}
	}
	return c4.Identify(&buf)
}

// ComputeC4ID is c4.Identify of the canonical text, on every c4m file in
// testdata that decodes whole (flat and nested trees, folded ranges, nulls,
// links, chains resolved; not a fragment), on the empty manifest, and on a manifest that
// names a path, which gets the nil ID.
func TestComputeC4IDIsTheIDOfItsCanonicalText(t *testing.T) {
	n := 0
	err := filepath.Walk("testdata", func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() || !strings.HasSuffix(p, ".c4m") {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		m, err := Unmarshal(b)
		if err != nil {
			return nil // a vector of malformed input
		}
		if !m.Base.IsNil() {
			return nil // a fragment has no C4 ID (TestEveryTreeReaderRefusesAFragment)
		}
		n++
		if got, want := m.ComputeC4ID(), identifyCanonical(m); got != want {
			t.Errorf("%s: ComputeC4ID %s, c4.Identify of its canonical text %s", p, got, want)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if n < 50 {
		t.Fatalf("only %d c4m files decoded under testdata", n)
	}
	if got, want := NewManifest().ComputeC4ID(), c4.Identify(strings.NewReader("")); got != want {
		t.Errorf("empty manifest: %s, want the empty text's %s", got, want)
	}
	m := NewManifest()
	m.AddEntry(&Entry{Mode: 0o644, Name: "a/b.txt", Size: 1})
	if got := m.ComputeC4ID(); !got.IsNil() {
		t.Errorf("a manifest naming a path: %s, want the nil ID", got)
	}
}
