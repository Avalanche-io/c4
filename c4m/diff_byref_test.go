package c4m

import (
	"errors"
	"strings"
	"testing"
)

// PatchDiff and Diff, given a folder carried by reference (its line and C4
// ID, no children listed) on either side: a folder both sides carry with one
// C4 ID is the same folder, and nothing under it differs; a folder whose C4
// IDs differ can't be compared without its listing, and the diff is refused,
// naming the folder (PatchDiff panics, having no error to return). Through
// 1.0.27 the folder was taken for empty, and every file of the other side's
// folder was named as added or removed.

func TestDiffOfAFolderCarriedByReference(t *testing.T) {
	a := byrefTree(t, map[string]string{"one.txt": "a", "sub/s.txt": "s", "other/x.txt": "x"})
	b := byrefTree(t, map[string]string{"one.txt": "changed", "sub/s.txt": "s", "sub/new.txt": "n", "other/x.txt": "x"})
	want := string(marshal(t, PatchDiff(a, b).Patch))

	// other/: one C4 ID on both sides, carried by reference on one.
	for _, pair := range [][2]*Manifest{
		{byRefOnly(t, a, "other/"), b},
		{a, byRefOnly(t, b, "other/")},
	} {
		if got := string(marshal(t, PatchDiff(pair[0], pair[1]).Patch)); got != want {
			t.Errorf("PatchDiff with other/ by reference:\n%swant\n%s", got, want)
		}
		d, err := Diff(ManifestSource{pair[0]}, ManifestSource{pair[1]})
		if err != nil {
			t.Fatalf("Diff with other/ by reference: %v", err)
		}
		for _, part := range []*Manifest{d.Added, d.Removed} {
			for _, e := range part.Entries {
				if e.Name == "x.txt" {
					t.Errorf("Diff names other/x.txt as added or removed")
				}
			}
		}
	}

	// sub/: two C4 IDs, carried by reference on one side or both.
	sub := subOf(t, a).C4ID.String()
	for _, pair := range [][2]*Manifest{
		{byRefOnly(t, a, "sub/"), b},
		{a, byRefOnly(t, b, "sub/")},
		{byRefOnly(t, a, "sub/"), byRefOnly(t, b, "sub/")},
	} {
		err := panics(func() { PatchDiff(pair[0], pair[1]) })
		if err == nil || !errors.Is(err, ErrUnresolvedBase) || !strings.Contains(err.Error(), "sub/") {
			t.Errorf("PatchDiff with sub/ by reference: %v; want a refusal naming sub/", err)
		}
		_, err = Diff(ManifestSource{pair[0]}, ManifestSource{pair[1]})
		if err == nil || !errors.Is(err, ErrUnresolvedBase) || !strings.Contains(err.Error(), "sub/") {
			t.Errorf("Diff with sub/ by reference: %v; want a refusal naming sub/", err)
		}
	}
	if err := panics(func() { PatchDiff(byRefOnly(t, a, "sub/"), b) }); err == nil || !strings.Contains(err.Error(), sub) {
		t.Errorf("the refusal does not name sub/'s C4 ID %s: %v", sub, err)
	}
}
