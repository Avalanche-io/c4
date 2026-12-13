package main

import (
	"io/ioutil"
	"os"
	"strings"
	"testing"
)

// `c4 patch -r CHANGESET DIR` warns "directory has changed since this patch
// was applied" only when it has. The changeset is a patch over the prior
// state its first line names, and the revert loads that state from the
// store; the state after the patch is the changeset applied to it. Through
// 1.0.26 the changeset was resolved alone, as if it were the whole tree, so
// the warning came on every revert by a changeset file, drifted or not.

const driftWarning = "directory has changed since this patch was applied"

var driftFiles = map[string]string{
	"t/a": "two\n", "t/k": "keep\n", "t/n": "new\n",
	"d/a": "one\n", "d/k": "keep\n",
}

// forward patches d to t and returns the case, d's scan before the patch,
// and the changeset file the patch printed.
func forward(t *testing.T, bin string, noStore bool) (*stdoutCase, string, string) {
	t.Helper()
	c := newStdoutCase(t, bin, driftFiles)
	start := c.scan(t, c.path("d"))
	target := c.describe(t, c.path("t"), "T.c4m", true)
	args := []string{"patch"}
	if noStore {
		args = append(args, "--no-store")
	}
	out, stderr, code := c.run(t, append(args, target, c.path("d")+"/")...)
	if code != 0 {
		t.Fatalf("forward patch: rc %d: %s", code, stderr)
	}
	cs := c.path("changeset.c4m")
	if err := ioutil.WriteFile(cs, []byte(out), 0644); err != nil {
		t.Fatal(err)
	}
	return c, start, cs
}

func TestRevertByChangesetWarnsOnlyOnDrift(t *testing.T) {
	bin := buildC4(t)

	t.Run("unchanged, dry run", func(t *testing.T) {
		c, _, cs := forward(t, bin, false)
		_, stderr, code := c.run(t, "patch", "-r", "--dry-run", cs, c.path("d")+"/")
		if code != 0 || strings.Contains(stderr, driftWarning) {
			t.Errorf("rc %d, want 0 and no drift warning:\n%s", code, stderr)
		}
	})
	t.Run("unchanged", func(t *testing.T) {
		c, start, cs := forward(t, bin, false)
		_, stderr, code := c.run(t, "patch", "-r", cs, c.path("d")+"/")
		if code != 0 || strings.Contains(stderr, driftWarning) {
			t.Errorf("rc %d, want 0 and no drift warning:\n%s", code, stderr)
		}
		if got := c.scan(t, c.path("d")); got != start {
			t.Errorf("the revert did not restore d:\ngot:\n%s\nwant:\n%s", got, start)
		}
	})
	t.Run("drifted, a file added", func(t *testing.T) {
		c, _, cs := forward(t, bin, false)
		if err := ioutil.WriteFile(c.path("d/x"), []byte("drift\n"), 0644); err != nil {
			t.Fatal(err)
		}
		_, stderr, code := c.run(t, "patch", "-r", "--dry-run", cs, c.path("d")+"/")
		if code != 0 || !strings.Contains(stderr, driftWarning) {
			t.Errorf("rc %d, want 0 and the drift warning:\n%s", code, stderr)
		}
	})
	t.Run("drifted, a file's bytes changed", func(t *testing.T) {
		c, _, cs := forward(t, bin, false)
		if err := ioutil.WriteFile(c.path("d/k"), []byte("kept\n"), 0644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(c.path("d/k"), stdoutStamp, stdoutStamp)
		_, stderr, code := c.run(t, "patch", "-r", "--dry-run", cs, c.path("d")+"/")
		if code != 0 || !strings.Contains(stderr, driftWarning) {
			t.Errorf("rc %d, want 0 and the drift warning:\n%s", code, stderr)
		}
	})
	// A c4m with no base line is a state, not a patch: it is its own prior
	// state, as before.
	t.Run("no base line", func(t *testing.T) {
		c, _, _ := forward(t, bin, false)
		state := c.path("T.c4m")
		_, stderr, code := c.run(t, "patch", "-r", "--dry-run", state, c.path("d")+"/")
		if code != 0 || strings.Contains(stderr, driftWarning) {
			t.Errorf("unchanged: rc %d, want 0 and no drift warning:\n%s", code, stderr)
		}
		if err := ioutil.WriteFile(c.path("d/x"), []byte("drift\n"), 0644); err != nil {
			t.Fatal(err)
		}
		_, stderr, code = c.run(t, "patch", "-r", "--dry-run", state, c.path("d")+"/")
		if code != 0 || !strings.Contains(stderr, driftWarning) {
			t.Errorf("drifted: rc %d, want 0 and the drift warning:\n%s", code, stderr)
		}
	})
	// A changeset written by 1.0.26 ends with a bare C4 ID naming the state
	// after the patch; it reads the same.
	t.Run("a changeset written by 1.0.26", func(t *testing.T) {
		c, start, _ := forward(t, bin, false)
		old := "testdata/revert-drift/changeset-1.0.26.c4m"
		_, stderr, code := c.run(t, "patch", "-r", old, c.path("d")+"/")
		if code != 0 || strings.Contains(stderr, driftWarning) {
			t.Errorf("rc %d, want 0 and no drift warning:\n%s", code, stderr)
		}
		if got := c.scan(t, c.path("d")); got != start {
			t.Errorf("the revert did not restore d:\ngot:\n%s\nwant:\n%s", got, start)
		}
	})
	// The prior state the changeset names isn't in the store: refused, as
	// before, before any drift check, and d is left as it is.
	t.Run("prior state not in the store", func(t *testing.T) {
		c, _, cs := forward(t, bin, true)
		before := c.scan(t, c.path("d"))
		_, stderr, code := c.run(t, "patch", "-r", cs, c.path("d")+"/")
		if code == 0 || strings.Contains(stderr, driftWarning) {
			t.Errorf("rc %d, want a refusal with no drift warning:\n%s", code, stderr)
		}
		if got := c.scan(t, c.path("d")); got != before {
			t.Errorf("d changed:\ngot:\n%s\nwant:\n%s", got, before)
		}
	})
}
