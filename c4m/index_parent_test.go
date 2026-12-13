package c4m

import (
	"fmt"
	"math/rand"
	"os"
	"strconv"
	"testing"
)

// backwardParent is the parent rule the tree index used through 1.0.26,
// kept here as the reference: search backwards for the first directory one
// level up, stopping at an entry shallower than that. One difference is
// intended: an entry at a negative depth, which no decoder produces, has no
// parent in the index, where this search could give an entry at -1 a
// parent at -2. expectedParent says so.
func backwardParent(entries []*Entry, i int) *Entry {
	e := entries[i]
	if e.Depth == 0 {
		return nil
	}
	for j := i - 1; j >= 0; j-- {
		c := entries[j]
		if c.Depth == e.Depth-1 && c.IsDir() {
			return c
		}
		if c.Depth < e.Depth-1 {
			return nil
		}
	}
	return nil
}

// expectedParent is backwardParent, except that an entry at a negative
// depth has no parent.
func expectedParent(entries []*Entry, i int) *Entry {
	if entries[i].Depth < 0 {
		return nil
	}
	return backwardParent(entries, i)
}

// The tree index gives every entry the parent the backward search gives,
// and every folder the same children in the same order, on random entry
// sequences, including the shapes only a library caller can make: a first
// entry at depth 1, a depth that jumps by two (no parent), an entry deeper
// than a file before it, depths that fall below an open folder and come
// back, files at a parent's depth between it and its children, and invalid
// negative depths down to -3, one after another too. The one intended
// difference is expectedParent's: an entry at a negative depth has no
// parent.
func TestTreeIndexParentsMatchTheBackwardSearch(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	rounds := 400
	if n, err := strconv.Atoi(os.Getenv("C4M_INDEX_ROUNDS")); err == nil {
		rounds = n
	}
	for round := 0; round < rounds; round++ {
		m := NewManifest()
		depth := 0
		for i := 0; i < 1+r.Intn(60); i++ {
			if depth < 0 {
				// After a negative entry, sometimes one less negative (a
				// folder at -2, then an entry at -1), else on from the root.
				if r.Intn(2) == 0 {
					depth++
				} else {
					depth = 0
				}
			}
			switch r.Intn(7) {
			case 0:
				if depth >= 0 {
					depth = r.Intn(depth + 1)
				}
			case 6:
				depth = -1 - r.Intn(3)
			case 1:
				depth += 2
			case 2, 3:
				depth++
			}
			if i == 0 {
				depth = r.Intn(2)
			}
			e := &Entry{Name: fmt.Sprintf("e%d", i), Depth: depth, Mode: 0o644}
			if r.Intn(2) == 0 {
				e.Name += "/"
				e.Mode = os.ModeDir | 0o755
			}
			m.Entries = append(m.Entries, e)
		}
		m.invalidateIndex()
		for i, e := range m.Entries {
			if got, want := m.Parent(e), expectedParent(m.Entries, i); got != want {
				t.Fatalf("round %d, entry %d (%s at depth %d): parent %v, want %v", round, i, e.Name, e.Depth, got, want)
			}
		}
		// Each folder's children, in order, as the backward search makes
		// them: every entry appended to its parent's list as it comes.
		want := map[*Entry][]*Entry{}
		for i, e := range m.Entries {
			if p := expectedParent(m.Entries, i); p != nil {
				want[p] = append(want[p], e)
			}
		}
		for _, e := range m.Entries {
			if !e.IsDir() {
				continue
			}
			got := m.Children(e)
			if len(got) != len(want[e]) {
				t.Fatalf("round %d: %s has %d children, want %d", round, e.Name, len(got), len(want[e]))
			}
			for k := range got {
				if got[k] != want[e][k] {
					t.Fatalf("round %d: %s's child %d is %s, want %s", round, e.Name, k, got[k].Name, want[e][k].Name)
				}
			}
		}
	}
}
