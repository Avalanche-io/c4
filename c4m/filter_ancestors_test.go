package c4m

import (
	"bytes"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"github.com/Avalanche-io/c4"
)

// FilterByPath and FilterByPrefix give the c4m of the filesystem holding
// exactly the entries they select: every selected entry and every folder
// above one, each the source's line. A folder's size and C4 ID are derived
// from what the result holds; an unchanged folder keeps its stated time and
// a folder the filter changes takes the time of the call; a folder left
// with nothing is size 0 with the empty listing's C4 ID. Through 1.0.26
// the filters dropped every folder above a selected entry and kept its
// depth, so the written c4m read back at other paths (S44): an entry under
// a file, under no folder, or under another folder.
//
// The source is c4m/testdata/changeset-vector/base.c4m, a scan:
//
//	top.txt
//	sub/
//	  gone.txt
//	  mid.txt
//	  deep/
//	    leaf.txt

var faClock = time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)

func faSource(t *testing.T) *Manifest {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "changeset-vector", "base.c4m"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := Unmarshal(b)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func faPaths(m *Manifest) []string {
	var ps []string
	for p := range EntryPaths(m.Entries) {
		ps = append(ps, p)
	}
	sort.Strings(ps)
	return ps
}

func faEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// The written result passes the Validator's parent rule and reads back at
// exactly the paths the filter meant.
func faReadsBackAsMeant(t *testing.T, label string, r *Manifest, want []string) {
	t.Helper()
	if got := faPaths(r); !faEqual(got, want) {
		t.Fatalf("%s: in memory %v, want %v", label, got, want)
	}
	text, err := Marshal(r)
	if err != nil {
		t.Fatalf("%s: Marshal: %v", label, err)
	}
	if err := NewValidator(false).ValidateManifest(bytes.NewReader(text)); err != nil {
		t.Errorf("%s: the Validator refuses the result: %v\n%s", label, err, text)
	}
	back, err := Unmarshal(text)
	if err != nil {
		t.Fatalf("%s: Unmarshal: %v", label, err)
	}
	if got := faPaths(back); !faEqual(got, want) {
		t.Errorf("%s: read back at %v, meant %v\n%s", label, got, want, text)
	}
}

func faWithClock(t *testing.T) {
	saved := filterNow
	filterNow = func() time.Time { return faClock.Add(300 * time.Millisecond) }
	t.Cleanup(func() { filterNow = saved })
}

func TestFilterByPathKeepsEveryAncestor(t *testing.T) {
	faWithClock(t)
	src := faSource(t)
	r := src.FilterByPath("leaf.txt")
	faReadsBackAsMeant(t, `FilterByPath("leaf.txt")`, r, []string{"sub/", "sub/deep/", "sub/deep/leaf.txt"})

	got := EntryPaths(r.Entries)
	srcAt := EntryPaths(src.Entries)
	// The file is the source's line.
	if *got["sub/deep/leaf.txt"] != *srcAt["sub/deep/leaf.txt"] {
		t.Errorf("leaf.txt changed: %+v", got["sub/deep/leaf.txt"])
	}
	// deep/ holds what it held: unchanged, the source's line, time included.
	if *got["sub/deep/"] != *srcAt["sub/deep/"] {
		t.Errorf("deep/ = %+v, want the source's line %+v", got["sub/deep/"], srcAt["sub/deep/"])
	}
	// sub/ lost gone.txt and mid.txt: changed. Its mode is the source's, its
	// size and C4 ID are derived from what it holds, its time is the call's.
	sub := got["sub/"]
	if sub.Mode != srcAt["sub/"].Mode {
		t.Errorf("sub/ mode %v, want %v", sub.Mode, srcAt["sub/"].Mode)
	}
	if sub.C4ID == srcAt["sub/"].C4ID || sub.Size == srcAt["sub/"].Size {
		t.Errorf("sub/ kept the source's size or C4 ID: %+v", sub)
	}
	if !sub.Timestamp.Equal(faClock) {
		t.Errorf("sub/ time %v, want the call's, whole seconds, %v", sub.Timestamp, faClock)
	}
	listing := NewManifest()
	listing.Entries = []*Entry{{Mode: got["sub/deep/"].Mode, Timestamp: got["sub/deep/"].Timestamp,
		Size: got["sub/deep/"].Size, Name: "deep/", C4ID: got["sub/deep/"].C4ID}}
	wantID := listing.ComputeC4ID()
	if sub.C4ID != wantID {
		t.Errorf("sub/ C4 ID %s, want its listing's %s", sub.C4ID, wantID)
	}
}

func TestFilterByPathOfAFileAtTheRootAndADeepOne(t *testing.T) {
	faWithClock(t)
	r := faSource(t).FilterByPath("[lt]*.txt")
	faReadsBackAsMeant(t, `FilterByPath("[lt]*.txt")`, r, []string{"sub/", "sub/deep/", "sub/deep/leaf.txt", "top.txt"})
}

// FilterByPrefix matches the full path, as its documentation says: the
// subtree under a folder, the folder included.
func TestFilterByPrefixReturnsTheSubtree(t *testing.T) {
	faWithClock(t)
	src := faSource(t)
	r := src.FilterByPrefix("sub/")
	want := []string{"sub/", "sub/deep/", "sub/deep/leaf.txt", "sub/gone.txt", "sub/mid.txt"}
	faReadsBackAsMeant(t, `FilterByPrefix("sub/")`, r, want)
	// The whole subtree is kept, so every line is the source's, times too.
	srcAt := EntryPaths(src.Entries)
	for p, e := range EntryPaths(r.Entries) {
		if *e != *srcAt[p] {
			t.Errorf("%s = %+v, want the source's line %+v", p, e, srcAt[p])
		}
	}
	r = src.FilterByPrefix("sub/deep/")
	faReadsBackAsMeant(t, `FilterByPrefix("sub/deep/")`, r, []string{"sub/", "sub/deep/", "sub/deep/leaf.txt"})
	// Through 1.0.26 it matched the bare name, so "sub/" gave the folder line alone.
	if len(src.FilterByPrefix("sub/").Entries) == 1 {
		t.Error("FilterByPrefix(\"sub/\") gave one entry")
	}
}

// A folder selected itself, with nothing under it selected, is an empty
// folder: size 0, the empty listing's C4 ID, the time of the call.
func TestFilterKeepsASelectedFolderEmpty(t *testing.T) {
	faWithClock(t)
	r := faSource(t).FilterByPath("deep/")
	faReadsBackAsMeant(t, `FilterByPath("deep/")`, r, []string{"sub/", "sub/deep/"})
	deep := EntryPaths(r.Entries)["sub/deep/"]
	if deep.Size != 0 || deep.C4ID != c4.Identify(bytes.NewReader(nil)) || !deep.Timestamp.Equal(faClock) {
		t.Errorf("deep/ = %+v, want size 0, the empty listing's C4 ID, time %v", deep, faClock)
	}
}

func TestFilterSelectingNothingIsEmpty(t *testing.T) {
	for _, r := range []*Manifest{faSource(t).FilterByPath("*.pdf"), faSource(t).FilterByPrefix("nowhere/")} {
		if len(r.Entries) != 0 {
			t.Errorf("selected %v", faPaths(r))
		}
	}
}

// The time of the call is read once: every folder a filter changes has the
// same time, even from a clock that moves on every read.
func TestFilterReadsTheClockOnce(t *testing.T) {
	tick := faClock
	saved := filterNow
	filterNow = func() time.Time { tick = tick.Add(time.Second); return tick }
	t.Cleanup(func() { filterNow = saved })
	at := EntryPaths(faSource(t).FilterByPath("deep/").Entries)
	if at["sub/"] == nil || at["sub/deep/"] == nil {
		t.Fatalf("the folders are not in the result: %v", at)
	}
	if !at["sub/"].Timestamp.Equal(at["sub/deep/"].Timestamp) {
		t.Errorf("two folders changed by one call have two times: %v, %v", at["sub/"].Timestamp, at["sub/deep/"].Timestamp)
	}
}
