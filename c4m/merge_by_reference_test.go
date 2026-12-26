package c4m

import (
	"errors"
	"strings"
	"testing"
)

// byRef is m one level deep: its top-level lines, folders by their C4 IDs.
func byRef(m *Manifest) *Manifest {
	out := NewManifest()
	for _, e := range m.Entries {
		if e.Depth == 0 {
			cp := *e
			out.AddEntry(&cp)
		}
	}
	return out
}

// Merge reads no store, so where its answer depends on a folder it can't
// see into it refuses, naming the folder. Through 1.0.28 it took the folder
// for an empty one and left out everything in it, without a word.
func TestMergeOfAFolderCarriedByReference(t *testing.T) {
	d := func(files ...string) *Manifest {
		es := []*Entry{mfDir("d/", 0, mfL)}
		for _, f := range files {
			es = append(es, mfFile(f, 1, mfL, f))
		}
		return mfTree(es...)
	}
	a, ab, ac, none := d("a"), d("a", "b"), d("a", "c"), NewManifest()

	for _, tc := range []struct {
		name                string
		base, local, remote *Manifest
		want                string // the files under d/, or "refused"
	}{
		{"no base, remote by reference", nil, a, byRef(ab), "refused"},
		{"no base, local by reference", nil, byRef(ab), a, "refused"},
		{"no base, both by reference", nil, byRef(ab), byRef(ac), "refused"},
		{"no base, the same folder in both forms", nil, ab, byRef(ab), "a b"},
		{"no base, the same folder, the other way", nil, byRef(ab), ab, "a b"},
		{"no base, only one side has it", nil, byRef(ab), none, "by reference"},
		{"one side unchanged by reference, the other listed", byRef(a), byRef(a), ab, "a b"},
		{"the same, the other way", byRef(a), ab, byRef(a), "a b"},
		{"one side unchanged by reference, the other by reference too", byRef(a), byRef(a), byRef(ab), "refused"},
		{"the base by reference, both sides listed and changed", byRef(a), ab, ac, "refused"},
		{"the base by reference, unchanged on a listed side", byRef(a), a, ab, "refused"},
		{"alike on all three", byRef(ab), byRef(ab), byRef(ab), "by reference"},
		{"removed on one side, by reference and unchanged on the other", byRef(ab), byRef(ab), none, ""},
		{"removed on one side, the base by reference, the other listed", byRef(ab), ab, none, "refused"},
		{"removed on one side, changed on the other", a, byRef(ab), none, "refused"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, conflicts, err := Merge(tc.base, tc.local, tc.remote)
			if tc.want == "refused" {
				if !errors.Is(err, ErrUnresolvedBase) || !strings.Contains(err.Error(), "d/") || m != nil {
					t.Fatalf("want a refusal naming d/, got %v", err)
				}
				return
			}
			if err != nil || len(conflicts) > 0 {
				t.Fatalf("%v, conflicts %v", err, conflicts)
			}
			var files []string
			dir := EntryPaths(m.Entries)["d/"]
			for p := range EntryPaths(m.Entries) {
				if p != "d/" {
					files = append(files, strings.TrimPrefix(p, "d/"))
				}
			}
			if len(files) == 2 && files[0] > files[1] {
				files[0], files[1] = files[1], files[0]
			}
			got := strings.Join(files, " ")
			if got == "" && dir != nil {
				got = "by reference"
				if dir.C4ID != EntryPaths(ab.Entries)["d/"].C4ID {
					t.Errorf("d/ now names another folder: %s", dir.C4ID)
				}
			}
			if got != tc.want {
				t.Errorf("d/ holds %q; want %q", got, tc.want)
			}
		})
	}
}
