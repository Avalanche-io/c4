package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/internal/opclock"
	"github.com/Avalanche-io/c4/scan"
)

// A merge of several inputs is one operation: every folder it changes has
// one time, even when the first step changes one folder, the second
// another, and the clock moves on every read.
func TestMergeOfThreeInputsHasOneTime(t *testing.T) {
	old := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	tree := func(files ...string) *c4m.Manifest {
		root := t.TempDir()
		for _, f := range files {
			p := filepath.Join(root, filepath.FromSlash(f))
			if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(f), 0644); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(filepath.Dir(p), old, old); err != nil {
				t.Fatal(err)
			}
		}
		m, err := scan.Dir(root, scan.WithMode(scan.ModeFull))
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	a, b, c := tree("x/1", "y/1", "z/1"), tree("x/2"), tree("y/2")

	start := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	tick, saved := start, opclock.Now
	opclock.Now = func() time.Time { tick = tick.Add(time.Second); return tick }
	t.Cleanup(func() { opclock.Now = saved })

	m, conflicts, err := mergeAll([]*c4m.Manifest{a, b, c})
	if err != nil || len(conflicts) > 0 {
		t.Fatalf("merge: %v, conflicts %v", err, conflicts)
	}
	want := map[string]time.Time{"x/": start.Add(time.Second), "y/": start.Add(time.Second), "z/": old}
	for _, e := range m.Entries {
		if w, ok := want[e.Name]; ok && !e.Timestamp.Equal(w) {
			t.Errorf("%s has time %v; want %v", e.Name, e.Timestamp, w)
		}
		delete(want, e.Name)
	}
	if len(want) > 0 {
		t.Errorf("not in the result: %v", want)
	}

	// The clock is given back: the next operation reads it again.
	if got := opclock.Now(); !got.Equal(start.Add(2 * time.Second)) {
		t.Errorf("after the merge the clock reads %v; want it moving again", got)
	}
}
