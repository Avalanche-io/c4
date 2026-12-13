package c4m

import (
	"fmt"
	"testing"
	"time"
)

// A file with a null C4 ID carries no content to compare, so two of them
// are the same change only when their stated fields are the same. Through
// 1.0.26 any two null C4 IDs compared equal: a change one side made to
// such a file was dropped, and two different changes made no conflict.

func nullFile(size int64) *Manifest {
	m := NewManifest()
	m.AddEntry(&Entry{Mode: 0644, Name: "a.txt", Size: size, Timestamp: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)})
	return m
}

func onlySize(t *testing.T, m *Manifest) int64 {
	t.Helper()
	e := EntryPaths(m.Entries)["a.txt"]
	if e == nil {
		t.Fatalf("result lacks a.txt")
	}
	return e.Size
}

func TestMergeNullID_DifferentStatedFieldsAreAConflict(t *testing.T) {
	otherMode := nullFile(20)
	otherMode.Entries[0].Mode = 0600
	otherTime := nullFile(20)
	otherTime.Entries[0].Timestamp = otherTime.Entries[0].Timestamp.Add(time.Hour)
	for name, r := range map[string]*Manifest{
		"size": nullFile(30),
		"mode": otherMode,
		"time": otherTime,
	} {
		t.Run(name, func(t *testing.T) {
			_, cs, err := Merge(nil, nullFile(20), r)
			if err != nil {
				t.Fatal(err)
			}
			if len(cs) != 1 || cs[0].Path != "a.txt" {
				t.Errorf("conflicts %+v; want one on a.txt", cs)
			}
		})
	}
}

func TestMergeNullID_OneSideChangedIsTaken(t *testing.T) {
	for name, c := range map[string]struct {
		l, r int64
		want int64
	}{
		"local changed":  {20, 25, 20},
		"remote changed": {25, 30, 30},
	} {
		t.Run(name, func(t *testing.T) {
			m, cs, err := Merge(nullFile(25), nullFile(c.l), nullFile(c.r))
			if err != nil {
				t.Fatal(err)
			}
			if len(cs) != 0 {
				t.Errorf("conflicts %+v; want none", cs)
			}
			if got := onlySize(t, m); got != c.want {
				t.Errorf("a.txt is %d bytes; want the changed side's %d", got, c.want)
			}
		})
	}
}

// Base 10, sides 20 and 30: a conflict, and the base's line is not what
// the result holds.
func TestMergeNullID_BothChangedDifferentlyIsAConflict(t *testing.T) {
	m, cs, err := Merge(nullFile(10), nullFile(20), nullFile(30))
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 1 || cs[0].Path != "a.txt" {
		t.Errorf("conflicts %+v; want one on a.txt", cs)
	}
	if got := onlySize(t, m); got == 10 {
		t.Errorf("a.txt is the base's 10 bytes; want a side's")
	}
}

// The order of the arguments doesn't decide: L R and R L are each a
// conflict. Through 1.0.26 L R kept L's line and R L kept R's.
func TestMergeNullID_ArgumentOrderDoesNotDecide(t *testing.T) {
	for name, pair := range map[string][2]*Manifest{
		"L R": {nullFile(20), nullFile(30)},
		"R L": {nullFile(30), nullFile(20)},
	} {
		t.Run(name, func(t *testing.T) {
			_, cs, err := Merge(nil, pair[0], pair[1])
			if err != nil {
				t.Fatal(err)
			}
			if len(cs) != 1 {
				t.Errorf("conflicts %+v; want one", cs)
			}
		})
	}
}

// A null C4 ID against a known one, with every stated field the same, is a
// conflict, as it always was.
func TestMergeNullID_NullAgainstKnownIsAConflict(t *testing.T) {
	known := nullFile(20)
	known.Entries[0].C4ID = testID("twenty bytes of data")
	for name, pair := range map[string][2]*Manifest{
		"null, known": {nullFile(20), known},
		"known, null": {known, nullFile(20)},
	} {
		t.Run(name, func(t *testing.T) {
			_, cs, err := Merge(nil, pair[0], pair[1])
			if err != nil {
				t.Fatal(err)
			}
			if len(cs) != 1 {
				t.Errorf("conflicts %+v; want one", cs)
			}
		})
	}
}

func TestMergeNullID_BothChangedAlikeConverges(t *testing.T) {
	m, cs, err := Merge(nullFile(25), nullFile(20), nullFile(20))
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 0 {
		t.Errorf("conflicts %+v; want none", cs)
	}
	if got := onlySize(t, m); got != 20 {
		t.Errorf("a.txt is %d bytes; want the agreed 20", got)
	}
}

// Two byte-identical null lines are taken as one: nothing tells them apart,
// and the result holds that line whichever is kept.
func TestMergeNullID_IdenticalLinesAreEqual(t *testing.T) {
	m, cs, err := Merge(nil, nullFile(20), nullFile(20))
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 0 {
		t.Errorf("conflicts %+v; want none", cs)
	}
	if got := onlySize(t, m); got != 20 {
		t.Errorf("a.txt is %d bytes; want 20", got)
	}
}

// Every stated field counts, not only size, mode and time: a hard-link
// marker on one side only, or differing flow markers, makes the lines
// different, so the merge is a conflict, in either argument order.
func TestMergeNullID_EveryStatedFieldCounts(t *testing.T) {
	with := func(f func(e *Entry)) *Manifest {
		m := nullFile(20)
		f(m.Entries[0])
		return m
	}
	cases := map[string][2]*Manifest{
		"hard-link marker on one side": {nullFile(20), with(func(e *Entry) { e.HardLink = -1 })},
		"hard-link groups differ":      {with(func(e *Entry) { e.HardLink = 1 }), with(func(e *Entry) { e.HardLink = 2 })},
		"flow direction differs":       {with(func(e *Entry) { e.FlowDirection, e.FlowTarget = FlowOutbound, "nas:" }), with(func(e *Entry) { e.FlowDirection, e.FlowTarget = FlowInbound, "nas:" })},
		"flow target differs":          {with(func(e *Entry) { e.FlowDirection, e.FlowTarget = FlowOutbound, "nas:" }), with(func(e *Entry) { e.FlowDirection, e.FlowTarget = FlowOutbound, "studio:" })},
		"flow marker on one side":      {nullFile(20), with(func(e *Entry) { e.FlowDirection, e.FlowTarget = FlowBidirectional, "nas:" })},
	}
	for name, pair := range cases {
		for _, order := range [][2]int{{0, 1}, {1, 0}} {
			t.Run(fmt.Sprintf("%s/%d%d", name, order[0], order[1]), func(t *testing.T) {
				_, cs, err := Merge(nil, pair[order[0]], pair[order[1]])
				if err != nil {
					t.Fatal(err)
				}
				if len(cs) != 1 || cs[0].Path != "a.txt" {
					t.Errorf("conflicts %+v; want one on a.txt", cs)
				}
			})
		}
	}
	// The same markers on both sides are still one line.
	same := with(func(e *Entry) { e.HardLink = 3 })
	if _, cs, _ := Merge(nil, same, with(func(e *Entry) { e.HardLink = 3 })); len(cs) != 0 {
		t.Errorf("identical lines with a hard-link marker: conflicts %+v; want none", cs)
	}
}
