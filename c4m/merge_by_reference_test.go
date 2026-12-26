package c4m

import (
	"errors"
	"strings"
	"testing"

	"github.com/Avalanche-io/c4"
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
		{"the base by reference, unchanged on a listed side", byRef(a), a, ab, "a b"},
		{"alike on all three", byRef(ab), byRef(ab), byRef(ab), "by reference"},
		{"removed on one side, by reference and unchanged on the other", byRef(ab), byRef(ab), none, ""},
		{"removed on one side, the base by reference, the other listed", byRef(ab), ab, none, ""},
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

// A folder the merge leaves with nothing in it is an empty folder. Through
// 1.0.28 it kept the line of the folder it was, C4 ID included, so with
// nothing listed under it it read as that folder given as one line: the
// files both sides had removed were in it again.
func TestAFolderTheMergeEmptiesIsEmpty(t *testing.T) {
	mfPin(t)
	d := func(files ...string) *Manifest {
		es := []*Entry{mfDir("d/", 0, mfL)}
		for _, f := range files {
			es = append(es, mfFile(f, 1, mfL, f))
		}
		return mfTree(es...)
	}
	for name, in := range map[string][3]*Manifest{
		"each side removed one":              {d("a", "b"), d("a"), d("b")},
		"one side emptied a one-line folder": {byRef(d("a", "b")), byRef(d("a", "b")), d()},
		"the other side did":                 {byRef(d("a", "b")), d(), byRef(d("a", "b"))},
	} {
		m, conflicts, err := Merge(in[0], in[1], in[2])
		if err != nil || len(conflicts) > 0 {
			t.Fatalf("%s: %v %v", name, err, conflicts)
		}
		if len(m.Entries) != 1 {
			t.Fatalf("%s: the result lists %d entries", name, len(m.Entries))
		}
		if e := m.Entries[0]; e.C4ID != emptyListingID || e.Size != 0 {
			t.Errorf("%s: d/ is size %d, C4 ID %s; want an empty folder", name, e.Size, e.C4ID)
		}
	}
}

// One input's children answer for another's one-line folder only when they
// are the listing its C4 ID names.
func TestMergeChecksAListingBeforeSharingIt(t *testing.T) {
	ab := mfTree(mfDir("d/", 0, mfL), mfFile("a", 1, mfL, "a"), mfFile("b", 1, mfL, "b"))
	part := NewManifest() // d/ states the C4 ID of {a, b} and lists only a
	for _, e := range ab.Entries[:2] {
		cp := *e
		part.AddEntry(&cp)
	}
	if m, _, err := Merge(nil, part, byRef(ab)); !errors.Is(err, ErrUnresolvedBase) {
		t.Errorf("d/ is listed in part on one side and one line on the other: %v, %v; want a refusal", m, err)
	}
	if _, _, err := Merge(nil, ab, byRef(ab)); err != nil {
		t.Errorf("listed in full on one side: %v", err)
	}
	// Where one input lists it in part, another's full listing answers.
	for name, in := range map[string][3]*Manifest{
		"full, then in part": {ab, part, byRef(ab)}, "in part, then full": {part, ab, byRef(ab)},
	} {
		if _, _, err := Merge(in[0], in[1], in[2]); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A listing that names a folder with a null C4 ID doesn't say what that
// folder holds, so the folder above it can't be taken as seen: refused where
// it matters, never a file lost.
func TestMergeDoesNotShareAListingWithAnUnstatedFolder(t *testing.T) {
	m := mfTree(mfDir("d/", 0, mfL), mfDir("x/", 1, mfL), mfFile("a", 2, mfL, "a"))
	x := EntryPaths(m.Entries)["d/x/"]
	x.C4ID, x.Size = c4.ID{}, -1
	d := EntryPaths(m.Entries)["d/"]
	for i := 0; i < 2; i++ { // the first fills x/'s size, which d/'s C4 ID counts
		m.deriveDirs([]*Entry{d}, func(*Entry) c4.ID { return c4.ID{} }, nil)
	}
	if !areListingOf(m.Children(d), d.C4ID) || !x.C4ID.IsNil() {
		t.Fatal("the test needs d/ to state its listing, with x/ null in it")
	}
	for name, sides := range map[string][2]*Manifest{"local": {byRef(m), m}, "remote": {m, byRef(m)}} {
		if got, _, err := Merge(m, sides[0], sides[1]); !errors.Is(err, ErrUnresolvedBase) {
			t.Errorf("%s gives d/ as one line: %v, %v; want a refusal", name, got, err)
		}
		got, _, err := Merge(nil, sides[0], sides[1])
		if err != nil || EntryPaths(got.Entries)["d/x/a"] == nil {
			t.Errorf("%s gives d/ as one line, no base: %v; want d/ as the other side lists it", name, err)
		}
	}
}

// Every way three inputs can hold one folder (not at all, empty, or with
// any of two files, straight in it or a folder down), each listed or given
// as one line: the merge refuses, or its result describes what the merge of
// the listed inputs describes. Inputs that are all listed never refuse.
func TestMergeRefusesOrAgreesWithTheListedInputs(t *testing.T) {
	mfPin(t)
	type state struct {
		m      *Manifest
		listed bool
	}
	contents := map[c4.ID]*Manifest{} // a folder's C4 ID -> what is under it, depth 0
	states := func(deep bool) []state {
		out := []state{{NewManifest(), true}}
		for _, files := range [][]string{{}, {"a"}, {"b"}, {"a", "b"}} {
			es := []*Entry{mfDir("d/", 0, mfL)}
			depth := 1
			if deep {
				es = append(es, mfDir("x/", 1, mfL))
				depth = 2
			}
			for _, f := range files {
				es = append(es, mfFile(f, depth, mfL, f))
			}
			m := mfTree(es...)
			out = append(out, state{m, true})
			for i, e := range m.Entries {
				if e.IsDir() {
					sub := NewManifest()
					for _, c := range m.Entries[i+1:] {
						cp := *c
						cp.Depth -= e.Depth + 1
						sub.AddEntry(&cp)
					}
					contents[e.C4ID] = sub
				}
			}
			for cut := 0; cut < depth; cut++ { // one line at d/, and at d/x/
				one := NewManifest()
				for _, e := range m.Entries {
					if e.Depth <= cut {
						cp := *e
						one.AddEntry(&cp)
					}
				}
				if len(one.Entries) < len(m.Entries) {
					out = append(out, state{one, false})
				}
			}
		}
		return out
	}
	// describes is each path m describes, a one-line folder's included,
	// and each file's C4 ID.
	describes := func(m *Manifest) string {
		var b strings.Builder
		var walk func(m *Manifest, prefix string)
		walk = func(m *Manifest, prefix string) {
			for _, e := range m.Entries {
				p := prefix + m.EntryPath(e)
				b.WriteString(p)
				if !e.IsDir() {
					b.WriteString(" " + e.C4ID.String())
				}
				b.WriteByte('\n')
				if carriedByRef(m, e) {
					walk(contents[e.C4ID], p)
				}
			}
		}
		walk(m, "")
		return b.String()
	}
	whole := func(m *Manifest) *Manifest {
		out := NewManifest()
		for _, e := range m.Entries {
			cp := *e
			out.AddEntry(&cp)
			if carriedByRef(m, e) {
				for _, c := range contents[e.C4ID].Entries {
					k := *c
					k.Depth += e.Depth + 1
					out.AddEntry(&k)
				}
			}
		}
		return out
	}
	ran, refused := 0, 0
	for _, deep := range []bool{false, true} {
		all := states(deep)
		for _, b := range append([]state{{nil, true}}, all...) {
			for _, l := range all {
				for _, r := range all {
					var bw *Manifest
					if b.m != nil {
						bw = whole(b.m)
					}
					want, wc, err := Merge(bw, whole(l.m), whole(r.m))
					if err != nil {
						t.Fatalf("listed inputs refused: %v", err)
					}
					got, gc, err := Merge(b.m, l.m, r.m)
					ran++
					if err != nil {
						refused++
						if b.listed && l.listed && r.listed {
							t.Fatalf("listed inputs refused: %v", err)
						}
						continue
					}
					if len(gc) != len(wc) || describes(got) != describes(want) {
						bt := "none"
						if b.m != nil {
							bt = mfText(t, b.m)
						}
						t.Fatalf("base:\n%s\nlocal:\n%s\nremote:\n%s\nmerged:\n%s\ndescribes:\n%s\nwant:\n%s", bt, mfText(t, l.m), mfText(t, r.m), mfText(t, got), describes(got), describes(want))
					}
				}
			}
		}
	}
	if ran < 1000 || refused == 0 || refused == ran {
		t.Fatalf("ran %d, refused %d: the test isn't testing", ran, refused)
	}
	t.Logf("%d merges, %d refused, the rest agree", ran, refused)
}
