package c4m

import (
	"errors"
	"sort"
	"strings"
	"testing"
)

func paths(m *Manifest) string {
	var out []string
	for p := range EntryPaths(m.Entries) {
		out = append(out, p)
	}
	sort.Strings(out)
	return strings.Join(out, " ")
}

func moveTree() *Manifest {
	return mfTree(
		mfFile("top", 0, mfL, "t"),
		mfDir("a/", 0, mfL), mfFile("f", 1, mfL, "f"), mfFile("g", 1, mfL, "g"),
		mfDir("b/", 0, mfL), mfFile("h", 1, mfL, "h"), mfDir("deep/", 1, mfL), mfFile("i", 2, mfL, "i"),
		mfDir("c/", 0, mfL), mfFile("j", 1, mfL, "j"),
	)
}

// Every entry moved to every folder it can go to, and to the root: it is
// there, with all it holds, and nothing else has moved. Through 1.0.28 an
// entry moved from one folder to another stayed where it was.
func TestMoveEntryPutsEachEntryWhereItIsSent(t *testing.T) {
	for from := range EntryPaths(moveTree().Entries) {
		for to := range EntryPaths(moveTree().Entries) {
			if !strings.HasSuffix(to, "/") {
				to = "" // the root
			}
			if strings.HasPrefix(to, from) {
				continue // into itself
			}
			m := moveTree()
			byPath := EntryPaths(m.Entries)
			e := byPath[from]
			name := "new"
			if e.IsDir() {
				name = "new/"
			}
			var want []string
			for p := range byPath {
				if strings.HasPrefix(p, from) && (p == from || e.IsDir()) {
					p = to + name + p[len(from):]
				}
				want = append(want, p)
			}
			sort.Strings(want)
			m.MoveEntry(e, byPath[to], name)
			if got := paths(m); got != strings.Join(want, " ") {
				t.Errorf("%s to %q:\n got %s\nwant %s", from, to, got, strings.Join(want, " "))
			}
			if again, err := Unmarshal([]byte(mfText(t, m))); err != nil || paths(again) != strings.Join(want, " ") {
				t.Errorf("%s to %q reads back as %s (%v)", from, to, paths(again), err)
			}
		}
	}
}

func TestTakingTheLastEntryLeavesAnEmptyFolder(t *testing.T) {
	check := func(name string, m *Manifest) {
		t.Helper()
		if c := EntryPaths(m.Entries)["c/"]; c.Size != 0 || c.C4ID != emptyListingID {
			t.Errorf("%s: c/ is size %d, C4 ID %s; want an empty folder", name, c.Size, c.C4ID)
		}
	}
	m := moveTree()
	m.MoveEntry(EntryPaths(m.Entries)["c/j"], EntryPaths(m.Entries)["a/"], "j")
	check("MoveEntry", m)
	m = moveTree()
	m.RemoveEntry(EntryPaths(m.Entries)["c/j"])
	check("RemoveEntry", m)
	m, err := moveTree().InjectSubtree("c/", NewManifest())
	mfOK(t, err)
	check("InjectSubtree", m)

	// Renamed in place, or with others left, the folder isn't empty.
	m = moveTree()
	was := EntryPaths(m.Entries)["c/"].C4ID
	m.MoveEntry(EntryPaths(m.Entries)["c/j"], EntryPaths(m.Entries)["c/"], "k")
	if c := EntryPaths(m.Entries)["c/"]; c.C4ID != was || paths(m) != strings.Replace(paths(moveTree()), "c/j", "c/k", 1) {
		t.Errorf("renamed in place: %s", paths(m))
	}
}

// Through 1.0.28 a folder's line went and what it held stayed, read as the
// folder's before it.
func TestRemoveEntryRemovesWhatAFolderHolds(t *testing.T) {
	m := moveTree()
	m.RemoveEntry(EntryPaths(m.Entries)["b/"])
	if got, want := paths(m), "a/ a/f a/g c/ c/j top"; got != want {
		t.Errorf("got %s; want %s", got, want)
	}
	m.RemoveEntry(&Entry{Name: "top"}) // not one of m's
	if got, want := paths(m), "a/ a/f a/g c/ c/j top"; got != want {
		t.Errorf("an entry of another manifest: got %s; want %s", got, want)
	}
}

func TestMutatorsRefuseAFolderCarriedByReference(t *testing.T) {
	m := byRef(moveTree())
	before := mfText(t, m)
	func() {
		defer func() {
			err, _ := recover().(error)
			if !errors.Is(err, ErrUnresolvedBase) || !strings.Contains(err.Error(), "the folder a/ ") {
				t.Errorf("MoveEntry into a one-line folder: %v; want a refusal naming a/", err)
			}
		}()
		m.MoveEntry(EntryPaths(m.Entries)["top"], EntryPaths(m.Entries)["a/"], "top")
	}()
	if got := mfText(t, m); got != before {
		t.Errorf("the refused move changed the manifest:\n%s", got)
	}
	if sub, err := m.ExtractSubtree("a/"); !errors.Is(err, ErrUnresolvedBase) || sub != nil {
		t.Errorf("ExtractSubtree of a one-line folder: %v, %v; want a refusal", sub, err)
	}
	// The folder itself can move, line and all.
	line := *EntryPaths(m.Entries)["a/"]
	m.MoveEntry(EntryPaths(m.Entries)["a/"], nil, "z/")
	if z := EntryPaths(m.Entries)["z/"]; z == nil || z.C4ID != line.C4ID || z.Size != line.Size {
		t.Errorf("a one-line folder renamed: %v", z)
	}
	// An empty folder is listed in full.
	m = mfTree(mfFile("top", 0, mfL, "t"), mfDir("e/", 0, mfL))
	m.MoveEntry(EntryPaths(m.Entries)["top"], EntryPaths(m.Entries)["e/"], "top")
	if got := paths(m); got != "e/ e/top" {
		t.Errorf("into an empty folder: %s", got)
	}
}

// Through 1.0.28 the entry moved onto a taken name was gone, with nothing
// said.
func TestMoveEntryRefusesATakenName(t *testing.T) {
	for _, c := range []struct{ from, to, name string }{
		{"c/j", "a/", "f"},      // a file onto a file
		{"b/", "", "a/"},        // a folder onto a folder
		{"b/deep/", "a/", "f/"}, // a folder onto a file
		{"top", "", "a"},        // a file onto a folder
		{"a/f", "a/", "g"},      // in one folder
	} {
		m := moveTree()
		before := mfText(t, m)
		func() {
			defer func() {
				if err, _ := recover().(error); err == nil || !strings.Contains(err.Error(), "that name is taken") {
					t.Errorf("%s to %q as %q: %v; want a refusal", c.from, c.to, c.name, err)
				}
			}()
			m.MoveEntry(EntryPaths(m.Entries)[c.from], EntryPaths(m.Entries)[c.to], c.name)
		}()
		if got := mfText(t, m); got != before {
			t.Errorf("%s to %q as %q changed the manifest:\n%s", c.from, c.to, c.name, got)
		}
	}
	// Its own name, where it is, is not taken.
	m := moveTree()
	m.MoveEntry(EntryPaths(m.Entries)["a/f"], EntryPaths(m.Entries)["a/"], "f")
	if got := paths(m); got != paths(moveTree()) {
		t.Errorf("moved to where it is: %s", got)
	}
}

// A patch over a base lists only what it changes, so a folder with nothing
// listed is neither empty nor out of sight there.
func TestMutatorsInAPatchOverABase(t *testing.T) {
	patch := func() *Manifest {
		m := byRef(moveTree())
		m.Base = testID("a base")
		return m
	}
	m := patch()
	line := *EntryPaths(m.Entries)["a/"]
	m.MoveEntry(EntryPaths(m.Entries)["top"], EntryPaths(m.Entries)["a/"], "top")
	if EntryPaths(m.Entries)["a/top"] == nil {
		t.Fatalf("top should be under a/: %s", paths(m))
	}
	m.RemoveEntry(EntryPaths(m.Entries)["a/top"])
	if a := EntryPaths(m.Entries)["a/"]; a.C4ID != line.C4ID || a.Size != line.Size {
		t.Errorf("a/ should keep its line: size %d, %s", a.Size, a.C4ID)
	}
}
