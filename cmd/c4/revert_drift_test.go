package main

import (
	"io/ioutil"
	"os"
	"runtime"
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

// nestedFiles changes a file inside a folder and leaves another there
// (sub/u) that no changeset names: when the prior state the revert loads
// is a one-level record, only its expansion through the stored folder
// listings holds sub/u.
var nestedFiles = map[string]string{
	"t/a": "a\n", "t/sub/u": "unchanged\n", "t/sub/x": "two\n", "t/sub/y": "new\n",
	"d/a": "a\n", "d/sub/u": "unchanged\n", "d/sub/x": "one\n",
}

// firstLine is the first line of the file at p.
func firstLine(t *testing.T, p string) string {
	t.Helper()
	b, err := ioutil.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return strings.SplitN(string(b), "\n", 2)[0]
}

// forward patches d to t and returns the case, d's scan before the patch,
// and the changeset file the patch printed.
func forward(t *testing.T, bin string, noStore bool) (*stdoutCase, string, string) {
	t.Helper()
	return forwardFiles(t, bin, noStore, driftFiles)
}

func forwardFiles(t *testing.T, bin string, noStore bool, files map[string]string) (*stdoutCase, string, string) {
	t.Helper()
	c := newStdoutCase(t, bin, files)
	for _, sub := range []string{"t/sub", "d/sub"} {
		os.Chtimes(c.path(sub), stdoutStamp, stdoutStamp)
	}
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
	if !noStore {
		requireStored(t, c.st, priorState(t, stderr))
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
	t.Run("nested, unchanged", func(t *testing.T) {
		c, start, cs := forwardFiles(t, bin, false, nestedFiles)
		_, stderr, code := c.run(t, "patch", "-r", cs, c.path("d")+"/")
		if code != 0 || strings.Contains(stderr, driftWarning) {
			t.Errorf("rc %d, want 0 and no drift warning:\n%s", code, stderr)
		}
		if got := c.scan(t, c.path("d")); got != start {
			t.Errorf("the revert did not restore d:\ngot:\n%s\nwant:\n%s", got, start)
		}
	})
	t.Run("nested, drifted inside the folder", func(t *testing.T) {
		c, _, cs := forwardFiles(t, bin, false, nestedFiles)
		if err := ioutil.WriteFile(c.path("d/sub/z"), []byte("drift\n"), 0644); err != nil {
			t.Fatal(err)
		}
		_, stderr, code := c.run(t, "patch", "-r", "--dry-run", cs, c.path("d")+"/")
		if code != 0 || !strings.Contains(stderr, driftWarning) {
			t.Errorf("rc %d, want 0 and the drift warning:\n%s", code, stderr)
		}
	})
	// A changeset written by c4 diff names the old state by its description
	// ID, the root's one-level listing, so the prior state the revert loads
	// is expanded through the stored folder listings before the changeset
	// is applied to it.
	t.Run("nested, a changeset written by c4 diff", func(t *testing.T) {
		c := newStdoutCase(t, bin, nestedFiles)
		for _, sub := range []string{"t/sub", "d/sub"} {
			os.Chtimes(c.path(sub), stdoutStamp, stdoutStamp)
		}
		start := c.scan(t, c.path("d"))
		before := c.describe(t, c.path("d"), "before.c4m", true)
		target := c.describe(t, c.path("t"), "T.c4m", true)
		_, stderr, code := c.run(t, "patch", target, c.path("d")+"/")
		if code != 0 {
			t.Fatalf("forward patch: rc %d: %s", code, stderr)
		}
		requireStored(t, c.st, priorState(t, stderr))
		cs := c.path("diff.c4m")
		if err := ioutil.WriteFile(cs, []byte(c.diff(t, before, target)), 0644); err != nil {
			t.Fatal(err)
		}
		_, stderr, code = c.run(t, "patch", "-r", "--dry-run", cs, c.path("d")+"/")
		if code != 0 || strings.Contains(stderr, driftWarning) {
			t.Errorf("unchanged: rc %d, want 0 and no drift warning:\n%s", code, stderr)
		}
		if err := ioutil.WriteFile(c.path("d/sub/z"), []byte("drift\n"), 0644); err != nil {
			t.Fatal(err)
		}
		_, stderr, code = c.run(t, "patch", "-r", "--dry-run", cs, c.path("d")+"/")
		if code != 0 || !strings.Contains(stderr, driftWarning) {
			t.Errorf("drifted: rc %d, want 0 and the drift warning:\n%s", code, stderr)
		}
		os.Remove(c.path("d/sub/z"))
		if _, stderr, code := c.run(t, "patch", "-r", cs, c.path("d")+"/"); code != 0 {
			t.Fatalf("revert: rc %d: %s", code, stderr)
		}
		if got := c.scan(t, c.path("d")); got != start {
			t.Errorf("the revert did not restore d:\ngot:\n%s\nwant:\n%s", got, start)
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
		if runtime.GOOS == "windows" {
			// The fixture names the tree as 1.0.26 scanned it on unix, files
			// mode 0644; Windows reads them back as 0666, so the prior state
			// stored here has another C4 ID.
			t.Skip("the fixture's prior state is the unix scan of the tree")
		}
		c, start, cs := forward(t, bin, false)
		old := "testdata/revert-drift/changeset-1.0.26.c4m"
		if a, b := firstLine(t, cs), firstLine(t, old); a != b {
			t.Fatalf("the prior state stored here (%s) is not the one the fixture names (%s)", a, b)
		}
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
