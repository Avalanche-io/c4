package c4m

import (
	"bytes"
	"os"
	"testing"
	"time"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/internal/opclock"
)

// Merge gives every folder it changes the size and C4 ID of what the result
// holds under it, and the time of the merge; a folder it doesn't change
// keeps its line as stated. It is the derivation the filters use
// (deriveDirs). Through 1.0.26 a merged folder kept one input's line: with
// L holding sub/a.txt and R sub/b.txt, the result's sub/ had L's size and
// C4 ID, which describe a folder holding a.txt alone, and core's own
// normaliser called it stale.

var (
	mfL     = time.Date(2021, 3, 4, 11, 6, 0, 0, time.UTC)
	mfR     = time.Date(2021, 3, 4, 11, 7, 0, 0, time.UTC)
	mfClock = time.Date(2026, 12, 13, 6, 0, 0, 0, time.UTC)
)

func mfDir(name string, depth int, ts time.Time) *Entry {
	return &Entry{Mode: os.ModeDir | 0755, Name: name, Depth: depth, Size: -1, Timestamp: ts}
}

func mfFile(name string, depth int, ts time.Time, content string) *Entry {
	return &Entry{Mode: 0644, Name: name, Depth: depth, Size: int64(len(content)), C4ID: testID(content), Timestamp: ts}
}

// mfTree is a manifest of entries with every folder's size and C4 ID derived
// through the library, as a scan states them.
func mfTree(entries ...*Entry) *Manifest {
	m := NewManifest()
	for _, e := range entries {
		m.AddEntry(e)
	}
	var dirs []*Entry
	for _, e := range m.Entries {
		if e.IsDir() {
			dirs = append(dirs, e)
		}
	}
	// The scan's times are the folders' own: the derivation keeps them and
	// only states sizes and C4 IDs here.
	m.deriveDirs(dirs, func(*Entry) c4.ID { return c4.ID{} }, nil)
	return m
}

func mfPin(t *testing.T) {
	t.Helper()
	saved := opclock.Now
	opclock.Now = func() time.Time { return mfClock.Add(400 * time.Millisecond) }
	t.Cleanup(func() { opclock.Now = saved })
}

func mfEntry(t *testing.T, m *Manifest, path string) *Entry {
	t.Helper()
	e, ok := EntryPaths(m.Entries)[path]
	if !ok {
		t.Fatalf("no %s in the result", path)
	}
	return e
}

// mfDerived is what the result's folder at path should state: the size and
// C4 ID derived from its children in the result.
func mfDerived(t *testing.T, m *Manifest, path string) (int64, string) {
	t.Helper()
	dir := mfEntry(t, m, path)
	listing := NewManifest()
	for _, child := range m.Children(dir) {
		c := *child
		c.Depth = 0
		listing.AddEntry(&c)
	}
	sub := NewManifest()
	for _, e := range referenceSubtree(m, dir) {
		c := *e
		c.Depth -= dir.Depth
		sub.AddEntry(&c)
	}
	sub.Entries[0].Size = -1
	PropagateMetadata(sub.Entries)
	return sub.Entries[0].Size, listing.ComputeC4ID().String()
}

func mfMerge(t *testing.T, l, r *Manifest) (*Manifest, []Conflict) {
	t.Helper()
	m, conflicts, err := Merge(nil, l, r)
	if err != nil {
		t.Fatal(err)
	}
	text, err := Marshal(m)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if conflicts == nil {
		if err := NewValidator(false).ValidateManifest(bytes.NewReader(text)); err != nil {
			t.Errorf("the Validator refuses the result: %v\n%s", err, text)
		}
	}
	return m, conflicts
}

func TestMergeDerivesTheFoldersItChanges(t *testing.T) {
	mfPin(t)
	l := mfTree(mfDir("sub/", 0, mfL), mfFile("a.txt", 1, mfL, "a\n"))
	r := mfTree(mfDir("sub/", 0, mfR), mfFile("b.txt", 1, mfR, "b\n"))
	m, conflicts := mfMerge(t, l, r)
	if len(conflicts) != 0 {
		t.Fatalf("conflicts %v", conflicts)
	}
	sub := mfEntry(t, m, "sub/")
	size, id := mfDerived(t, m, "sub/")
	if sub.Size != size || sub.C4ID.String() != id {
		t.Errorf("sub/ states %d %s, derived %d %s", sub.Size, sub.C4ID, size, id)
	}
	if sub.C4ID == l.Entries[0].C4ID || sub.C4ID == r.Entries[0].C4ID {
		t.Errorf("sub/ kept an input's C4 ID")
	}
	if !sub.Timestamp.Equal(mfClock) {
		t.Errorf("a changed folder's time is %v, want the merge's, %v (whole seconds)", sub.Timestamp, mfClock)
	}
}

func TestMergeKeepsAFolderItDoesNotChange(t *testing.T) {
	mfPin(t)
	same := func() []*Entry {
		return []*Entry{mfDir("keep/", 0, mfL), mfFile("k.txt", 1, mfL, "k\n")}
	}
	l := mfTree(append(same(), mfFile("l.txt", 0, mfL, "l\n"))...)
	r := mfTree(append(same(), mfFile("r.txt", 0, mfR, "r\n"))...)
	m, _ := mfMerge(t, l, r)
	keep := mfEntry(t, m, "keep/")
	stated := mfEntry(t, l, "keep/")
	if keep.Size != stated.Size || keep.C4ID != stated.C4ID || !keep.Timestamp.Equal(stated.Timestamp) {
		t.Errorf("an unchanged folder changed: %d %s %v, stated %d %s %v",
			keep.Size, keep.C4ID, keep.Timestamp, stated.Size, stated.C4ID, stated.Timestamp)
	}
}

func TestMergeDerivesAFolderWithAConflictInIt(t *testing.T) {
	mfPin(t)
	l := mfTree(mfDir("sub/", 0, mfL), mfFile("a.txt", 1, mfL, "a\n"), mfFile("x.txt", 1, mfL, "one\n"))
	r := mfTree(mfDir("sub/", 0, mfR), mfFile("b.txt", 1, mfR, "b\n"), mfFile("x.txt", 1, mfR, "two\n"))
	m, conflicts := mfMerge(t, l, r)
	if len(conflicts) != 1 || conflicts[0].Path != "sub/x.txt" {
		t.Fatalf("conflicts %v, want sub/x.txt", conflicts)
	}
	mfEntry(t, m, "sub/x.txt.conflict")
	sub := mfEntry(t, m, "sub/")
	size, id := mfDerived(t, m, "sub/")
	if sub.Size != size || sub.C4ID.String() != id {
		t.Errorf("sub/ states %d %s, derived %d %s (x.txt.conflict included)", sub.Size, sub.C4ID, size, id)
	}
}

func TestMergeDerivesAFolderHoldingAKindClash(t *testing.T) {
	mfPin(t)
	l := mfTree(mfDir("sub/", 0, mfL), mfFile("name", 1, mfL, "f\n"))
	r := mfTree(mfDir("sub/", 0, mfR), mfDir("name/", 1, mfR), mfFile("inner.txt", 2, mfR, "inner\n"))
	m, conflicts := mfMerge(t, l, r)
	if len(conflicts) != 1 || conflicts[0].Path != "sub/name" {
		t.Fatalf("conflicts %v, want sub/name", conflicts)
	}
	sub := mfEntry(t, m, "sub/")
	size, id := mfDerived(t, m, "sub/")
	if sub.Size != size || sub.C4ID.String() != id {
		t.Errorf("sub/ states %d %s, derived %d %s (both name and name/)", sub.Size, sub.C4ID, size, id)
	}
}

// A folder carried by reference (its line and C4 ID, no children listed)
// is kept as stated: there is nothing under it to derive from.
func TestMergeKeepsAFolderCarriedByReference(t *testing.T) {
	mfPin(t)
	byRef := &Entry{Mode: os.ModeDir | 0755, Name: "ref/", Size: 300, C4ID: testID("a listing"), Timestamp: mfL}
	l := mfTree(byRef, mfFile("l.txt", 0, mfL, "l\n"))
	l.Entries[0].Size, l.Entries[0].C4ID = 300, testID("a listing") // as carried, not derived
	r := mfTree(mfFile("r.txt", 0, mfR, "r\n"))
	m, _ := mfMerge(t, l, r)
	ref := mfEntry(t, m, "ref/")
	if ref.Size != 300 || ref.C4ID != testID("a listing") || !ref.Timestamp.Equal(mfL) {
		t.Errorf("a folder carried by reference changed: %d %s %v", ref.Size, ref.C4ID, ref.Timestamp)
	}
}

// The time of the merge is read once per call: every folder one merge
// changes has the same time, even from a clock that moves on every read.
func TestMergeReadsTheClockOnce(t *testing.T) {
	tick := mfClock
	saved := opclock.Now
	opclock.Now = func() time.Time { tick = tick.Add(time.Second); return tick }
	t.Cleanup(func() { opclock.Now = saved })
	l := mfTree(mfDir("deep/", 0, mfL), mfDir("x/", 1, mfL), mfFile("a.txt", 2, mfL, "a\n"))
	r := mfTree(mfDir("deep/", 0, mfR), mfDir("x/", 1, mfR), mfFile("b.txt", 2, mfR, "b\n"))
	m, _ := mfMerge(t, l, r)
	deep, x := mfEntry(t, m, "deep/"), mfEntry(t, m, "deep/x/")
	if !deep.Timestamp.Equal(x.Timestamp) {
		t.Errorf("two folders changed by one merge have two times: %v, %v", deep.Timestamp, x.Timestamp)
	}
}

// A folder unchanged from an input is that input's folder, whichever side
// it came from, and keeps its stated time, a null one included. Through
// 1.0.28 only the line the merge had kept was asked, the local side's
// wherever both sides had the folder.
func TestMergeKeepsTheTimeOfAFolderUnchangedFromEitherSide(t *testing.T) {
	null := time.Unix(0, 0).UTC()
	for _, theirs := range []time.Time{mfR, null} {
		less := mfTree(mfDir("deep/", 0, mfL), mfDir("x/", 1, mfL), mfFile("a.txt", 2, mfL, "a\n"))
		more := mfTree(mfDir("deep/", 0, theirs), mfDir("x/", 1, theirs), mfFile("a.txt", 2, mfL, "a\n"), mfFile("b.txt", 2, mfR, "b\n"))
		want := mfText(t, more)
		for name, m := range map[string]*Manifest{
			"the fuller side second": mfFirst(mfMerge(t, less, more)),
			"the fuller side first":  mfFirst(mfMerge(t, more, less)),
		} {
			if got := mfText(t, m); got != want {
				t.Errorf("%s, dated %v:\n%swant that side unchanged:\n%s", name, theirs, got, want)
			}
		}
	}
}

// With a base, a folder only the local side changed is the local side's.
func TestMergeWithABaseKeepsTheTimeOfTheSideThatChanged(t *testing.T) {
	old := mfL.Add(-time.Hour)
	base := mfTree(mfDir("d/", 0, old), mfFile("a.txt", 1, old, "a\n"))
	changed := mfTree(mfDir("d/", 0, mfL), mfFile("a.txt", 1, old, "a\n"), mfFile("b.txt", 1, mfL, "b\n"))
	for name, sides := range map[string][2]*Manifest{"local": {changed, base}, "remote": {base, changed}} {
		m, conflicts, err := Merge(base, sides[0], sides[1])
		if err != nil || len(conflicts) > 0 {
			t.Fatalf("%s: %v, conflicts %v", name, err, conflicts)
		}
		if got, want := mfText(t, m), mfText(t, changed); got != want {
			t.Errorf("only the %s side changed:\n%swant\n%s", name, got, want)
		}
	}
}

func mfFirst(m *Manifest, _ []Conflict) *Manifest { return m }

func mfText(t *testing.T, m *Manifest) string {
	t.Helper()
	b, err := Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
