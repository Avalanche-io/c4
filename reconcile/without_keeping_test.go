package reconcile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Apply refuses, before changing anything, a plan that would remove or
// overwrite a file whose bytes the target holds nowhere, unless the caller
// keeps them (WithStoreRemovals) or says to go on without (WithoutKeeping).
// Bytes the target still holds at another path are not lost. Through 1.0.27
// Apply removed and overwrote without keeping whenever WithStoreRemovals
// was not given.
func TestApplyLosesBytesOnlyWhenTold(t *testing.T) {
	root := t.TempDir()
	tgt := filepath.Join(root, "tgt")
	mcTree(t, tgt, map[string]string{"a.txt": "same\n", "b.txt": "new-b\n"})
	target := mcScan(t, tgt)
	prior := map[string]string{"a.txt": "same\n", "b.txt": "old-b\n", "extra.txt": "mine-only\n"}

	t.Run("refused with neither option", func(t *testing.T) {
		dest := filepath.Join(root, "refused")
		mcTree(t, dest, prior)
		r := New(WithSource(NewDirSource(target, tgt)))
		plan, err := r.Plan(target, dest)
		if err != nil {
			t.Fatal(err)
		}
		_, err = r.Apply(plan, dest)
		if err == nil || !strings.Contains(err.Error(), "b.txt") || !strings.Contains(err.Error(), "extra.txt") {
			t.Fatalf("Apply: %v, want a refusal naming b.txt and extra.txt", err)
		}
		if got := mcFiles(t, dest); len(got) != 3 || got["b.txt"] != "old-b\n" {
			t.Errorf("the destination changed: %v", got)
		}
	})

	t.Run("WithoutKeeping goes on", func(t *testing.T) {
		dest := filepath.Join(root, "without")
		mcTree(t, dest, prior)
		r := New(WithSource(NewDirSource(target, tgt)), WithoutKeeping())
		plan, err := r.Plan(target, dest)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.Apply(plan, dest); err != nil {
			t.Fatal(err)
		}
		if got := mcFiles(t, dest); len(got) != 2 || got["b.txt"] != "new-b\n" {
			t.Errorf("the destination is %v, want the target", got)
		}
	})

	t.Run("bytes the target holds elsewhere are not lost", func(t *testing.T) {
		// dest holds a twice; the target keeps one: removing the other
		// loses nothing.
		dest := filepath.Join(root, "dup")
		mcTree(t, dest, map[string]string{"a.txt": "same\n", "copy.txt": "same\n"})
		only := filepath.Join(root, "onlya")
		mcTree(t, only, map[string]string{"a.txt": "same\n"})
		ta := mcScan(t, only)
		r := New(WithSource(NewDirSource(ta, only)))
		plan, err := r.Plan(ta, dest)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.Apply(plan, dest); err != nil {
			t.Fatalf("Apply: %v", err)
		}
		if _, err := os.Stat(filepath.Join(dest, "copy.txt")); !os.IsNotExist(err) {
			t.Errorf("copy.txt is still there: %v", err)
		}
	})
}
