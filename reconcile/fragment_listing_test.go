package reconcile

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Avalanche-io/c4/c4m"
)

// A folder carried by reference whose C4 ID names a stored fragment (a
// patch over a base, as c4 diff writes it) has no listing: the fragment
// describes nothing until its base is constructed. Plan refuses it, naming
// the folder and its C4 ID, before anything is planned or written. Through
// 1.0.27 the expander took the fragment's own entries for the folder's
// listing, and Apply built them.
func TestPlanRefusesAFolderWhoseIDNamesAFragment(t *testing.T) {
	st, _, _, d1 := basedFixture(t)
	fragID, err := st.Put(bytes.NewReader(d1))
	if err != nil {
		t.Fatal(err)
	}
	keepID, err := st.Put(strings.NewReader("kept"))
	if err != nil {
		t.Fatal(err)
	}
	desc := c4m.NewManifest()
	desc.AddEntry(&c4m.Entry{Name: "keep.txt", Mode: 0o644, Timestamp: byrefTime, Size: 4, C4ID: keepID})
	desc.AddEntry(&c4m.Entry{Name: "odd/", Mode: os.ModeDir | 0o755, Timestamp: byrefTime, Size: -1, C4ID: fragID})

	out := filepath.Join(t.TempDir(), "out")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	r := New(WithSource(st), WithStoreRemovals(st))
	plan, err := r.Plan(desc, out)
	if err == nil {
		res, aerr := r.Apply(plan, out)
		t.Fatalf("planned %d operations (apply %v %v) for a folder whose C4 ID names a fragment", len(plan.Operations), res, aerr)
	}
	for _, want := range []string{"odd/", fragID.String(), "is a patch over a base, not a listing"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Plan's refusal does not say %q: %v", want, err)
		}
	}
	if ents, _ := os.ReadDir(out); len(ents) != 0 {
		t.Errorf("the destination holds %d entries", len(ents))
	}
}
