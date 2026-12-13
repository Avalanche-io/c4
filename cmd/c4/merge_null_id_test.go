package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Avalanche-io/c4/c4m"
)

// c4 merge of two c4m files holding a.txt with a null C4 ID and different
// sizes is a conflict. Through 1.0.26 it exited 0 and kept the first
// file's line, dropping the second's change.
func TestMergeNullIDFilesThatDifferIsAConflict(t *testing.T) {
	bin := buildC4(t)
	dir := t.TempDir()
	write := func(name string, size int64) string {
		m := c4m.NewManifest()
		m.AddEntry(&c4m.Entry{Mode: 0644, Name: "a.txt", Size: size, Timestamp: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)})
		p := filepath.Join(dir, name)
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := c4m.NewEncoder(f).Encode(m); err != nil {
			t.Fatal(err)
		}
		f.Close()
		return p
	}
	l := write("l.c4m", 20)
	r := write("r.c4m", 30)

	// Either order is the same conflict; through 1.0.26 the order decided
	// which line was kept.
	for _, args := range [][]string{{"merge", l, r}, {"merge", r, l}} {
		stdout, stderr, code := runC4(t, bin, args...)
		if code != 1 {
			t.Errorf("c4 %v: exit %d, want 1; stderr %q", args, code, stderr)
		}
		if stdout != "" {
			t.Errorf("c4 %v: stdout %q, want nothing", args, stdout)
		}
		if !strings.Contains(stderr, "conflict: a.txt\n") {
			t.Errorf("c4 %v: stderr %q lacks the conflict", args, stderr)
		}
	}

	// The same file merged with itself is not a conflict.
	stdout, stderr, code := runC4(t, bin, "merge", l, l)
	if code != 0 || !strings.Contains(stdout, " 20 a.txt ") {
		t.Errorf("c4 merge L L: exit %d, stdout %q, stderr %q; want 0 and the line", code, stdout, stderr)
	}
}
