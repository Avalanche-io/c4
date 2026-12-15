package c4m

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// A chain whose patches c4 1.0.26 wrote over a top-level folder with a null
// time (testdata/legacy-checkpoint/README.md) is refused: its first
// checkpoint names the state as 1.0.26 computed it, with the folder given
// its newest entry's time, and the state the scan above it makes has
// another C4 ID, the one c4 1.0.27 wrote at the same line of the same chain.
// The chain 1.0.27 wrote wholly resolves. Through 1.0.27 neither was
// checked, and both resolved.
func TestLegacyCheckpointOverNullTimeFolder(t *testing.T) {
	dir := filepath.Join("testdata", "legacy-checkpoint")
	refused, err := os.ReadFile(filepath.Join(dir, "refused-1.0.26-diffs.c4m"))
	if err != nil {
		t.Fatal(err)
	}
	resolves, err := os.ReadFile(filepath.Join(dir, "resolves-1.0.27.c4m"))
	if err != nil {
		t.Fatal(err)
	}

	old, err := DecodePatchChain(bytes.NewReader(refused))
	if err != nil {
		t.Fatalf("DecodePatchChain reads the sections without resolving them: %v", err)
	}
	cur, err := DecodePatchChain(bytes.NewReader(resolves))
	if err != nil {
		t.Fatal(err)
	}
	if len(old) != 3 || len(cur) != 3 {
		t.Fatalf("sections: %d and %d, want 3 and 3", len(old), len(cur))
	}
	for i := range old {
		if len(old[i].Entries) != len(cur[i].Entries) {
			t.Fatalf("section %d: %d and %d entries, want the same entries", i+1, len(old[i].Entries), len(cur[i].Entries))
		}
		for j := range old[i].Entries {
			if a, b := old[i].Entries[j].Canonical(), cur[i].Entries[j].Canonical(); a != b {
				t.Fatalf("section %d entry %d: %q and %q, want the same entries", i+1, j+1, a, b)
			}
		}
	}

	_, err = DecodeResolved(bytes.NewReader(refused), nil)
	wantMismatch(t, "DecodeResolved, 1.0.26's patches", err, old[1].BaseID, cur[1].BaseID)

	m, err := DecodeResolved(bytes.NewReader(resolves), nil)
	if err != nil {
		t.Fatalf("DecodeResolved, 1.0.27's chain: %v", err)
	}
	if len(m.Entries) != 6 {
		t.Errorf("1.0.27's chain resolves to %d entries, want 6", len(m.Entries))
	}
}
