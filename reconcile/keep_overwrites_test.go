package reconcile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/store"
)

// With WithStoreRemovals, Apply keeps the bytes of a file it overwrites, as
// it keeps those of a file it removes: an overwrite with other bytes loses
// them as surely. That covers a file whose bytes the target changes, and a
// file the target turns into a link. Through 1.0.27 only removals were
// stored, and an overwritten file's bytes were kept nowhere.
func TestStoreRemovalsKeepsOverwrites(t *testing.T) {
	root := t.TempDir()
	dest, tgt := filepath.Join(root, "dest"), filepath.Join(root, "tgt")
	mcTree(t, dest, map[string]string{"a.txt": "same\n", "b.txt": "old-b\n", "c.txt": "old-c\n"})
	mcTree(t, tgt, map[string]string{"a.txt": "same\n", "b.txt": "new-b\n"})
	if err := os.Symlink("a.txt", filepath.Join(tgt, "c.txt")); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}

	saver := store.NewRAM()
	r := New(WithSource(NewDirSource(mcScan(t, tgt), tgt)), WithSource(NewDirSource(mcScan(t, dest), dest)), WithStoreRemovals(saver))
	plan, err := r.Plan(mcScan(t, tgt), dest)
	if err != nil {
		t.Fatal(err)
	}
	res, err := r.Apply(plan, dest)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Errors) > 0 {
		t.Fatalf("apply: %v", res.Errors)
	}
	if b, _ := os.ReadFile(filepath.Join(dest, "b.txt")); string(b) != "new-b\n" {
		t.Fatalf("b.txt holds %q, want the target's bytes", b)
	}
	if l, err := os.Readlink(filepath.Join(dest, "c.txt")); err != nil || l != "a.txt" {
		t.Fatalf("c.txt is not the target's link: %q, %v", l, err)
	}
	for _, old := range []string{"old-b\n", "old-c\n"} {
		if id := c4.Identify(strings.NewReader(old)); !saver.Has(id) {
			t.Errorf("the overwritten bytes %q are not in the store", old)
		}
	}
}
