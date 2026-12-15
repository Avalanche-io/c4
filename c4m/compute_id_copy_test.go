package c4m

import (
	"bytes"
	"testing"

	"github.com/Avalanche-io/c4"
)

// ComputeC4ID gives the C4 ID of the canonical listing of a canonicalised
// copy, and never modifies the manifest, whether or not a directory size is
// null (with none null it reads the manifest itself, without the copy).
func TestComputeC4IDIsTheCanonicalisedCopysID(t *testing.T) {
	full := chainState(t, "f000.txt", "f001.txt")
	nulled := chainState(t, "f000.txt", "f001.txt")
	for _, e := range nulled.Entries {
		if e.IsDir() {
			e.Size = -1
		}
	}
	for name, m := range map[string]*Manifest{"sizes known": full, "folder sizes null": nulled} {
		t.Run(name, func(t *testing.T) {
			before, err := Marshal(m)
			if err != nil {
				t.Fatal(err)
			}
			cp := m.Copy()
			cp.Canonicalize()
			var buf bytes.Buffer
			if err := cp.WriteCanonical(&buf); err != nil {
				t.Fatal(err)
			}
			if got, want := m.ComputeC4ID(), c4.Identify(&buf); got != want {
				t.Errorf("ComputeC4ID = %s, want %s", got, want)
			}
			after, err := Marshal(m)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(before, after) {
				t.Errorf("ComputeC4ID modified the manifest:\n%s\nbecame\n%s", before, after)
			}
		})
	}
}
