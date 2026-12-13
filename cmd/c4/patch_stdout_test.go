package main

import (
	"io/ioutil"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// c4 patch prints a changeset on stdout only when the destination now
// equals the target (and, for --dry-run, only for a plan that would pass);
// anything else prints nothing on stdout, with the reason on stderr.
//
// Through 1.0.26 the changeset was printed before the plan, so a plan
// refused for missing content, a store it couldn't read or a folder naming
// a file and a folder of one name, a run that failed part way, and a run
// whose names the folder folds each left on stdout a changeset naming
// changes that were not made; other refusals (a folder it can't list, the
// capture's refusal) printed nothing. One command answered both ways.
//
// On success the changeset is what `c4 diff` writes for the destination's
// scan before the run and the target, so that is what each success is
// compared with.

type stdoutCase struct {
	bin, root, home, st string
}

var stdoutStamp = time.Date(2021, 3, 4, 5, 6, 0, 0, time.UTC)

// newStdoutCase writes files (paths under root, "t/..." and "d/...") with
// one fixed time, and t and d as folders at that time.
func newStdoutCase(t *testing.T, bin string, files map[string]string) *stdoutCase {
	t.Helper()
	c := &stdoutCase{bin: bin, root: scratchDir(t), home: scratchDir(t)}
	c.st = filepath.Join(c.root, "store")
	for rel, body := range files {
		p := filepath.Join(c.root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := ioutil.WriteFile(p, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(p, stdoutStamp, stdoutStamp)
	}
	for _, d := range []string{"t", "d"} {
		p := filepath.Join(c.root, d)
		os.MkdirAll(p, 0755)
		os.Chtimes(p, stdoutStamp, stdoutStamp)
	}
	return c
}

func (c *stdoutCase) path(rel string) string { return filepath.Join(c.root, filepath.FromSlash(rel)) }

func (c *stdoutCase) env() map[string]string {
	return map[string]string{"HOME": c.home, "C4_STORE": c.st}
}

func (c *stdoutCase) run(t *testing.T, args ...string) (string, string, int) {
	t.Helper()
	return runC4WithEnv(t, c.bin, c.env(), args...)
}

// scan is c4's description of dir, read without the store.
func (c *stdoutCase) scan(t *testing.T, dir string) string {
	t.Helper()
	out, stderr, code := runC4WithEnv(t, c.bin, map[string]string{"HOME": c.home}, "id", dir)
	if code != 0 {
		t.Fatalf("c4 id %s: rc %d: %s", dir, code, stderr)
	}
	return out
}

// describe writes c4's description of dir to name and returns its path;
// stored puts the content in the case's store.
func (c *stdoutCase) describe(t *testing.T, dir, name string, stored bool) string {
	t.Helper()
	var out, stderr string
	var code int
	if stored {
		out, stderr, code = c.run(t, "id", "-s", dir)
	} else {
		out = c.scan(t, dir)
	}
	if code != 0 {
		t.Fatalf("c4 id -s %s: rc %d: %s", dir, code, stderr)
	}
	p := c.path(name)
	if err := ioutil.WriteFile(p, []byte(out), 0644); err != nil {
		t.Fatal(err)
	}
	return p
}

// diff is what `c4 diff from to` writes.
func (c *stdoutCase) diff(t *testing.T, from, to string) string {
	t.Helper()
	out, stderr, code := c.run(t, "diff", from, to)
	if code != 0 {
		t.Fatalf("c4 diff: rc %d: %s", code, stderr)
	}
	return out
}

// object is the store's file for the content of file.
func (c *stdoutCase) object(t *testing.T, file string) string {
	t.Helper()
	id, stderr, code := runC4Stdin(t, c.bin, map[string]string{"HOME": c.home}, file, "id")
	id = strings.TrimSpace(id)
	if code != 0 || len(id) != 90 {
		t.Fatalf("c4 id < %s: rc %d %q: %s", file, code, id, stderr)
	}
	found := ""
	filepath.Walk(c.st, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && strings.HasPrefix(filepath.Base(p), id) {
			found = p
		}
		return nil
	})
	if found == "" {
		t.Fatalf("no object for %s (%s) in the store", file, id)
	}
	return found
}

// priorState is the C4 ID in stderr's "prior state stored:" line.
func priorState(t *testing.T, stderr string) string {
	t.Helper()
	for _, line := range strings.Split(stderr, "\n") {
		if f := strings.Fields(line); len(f) >= 4 && strings.HasPrefix(line, "prior state stored:") {
			return f[3]
		}
	}
	t.Fatalf("no prior-state line:\n%s", stderr)
	return ""
}

func skipModeBits(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("mode bits don't refuse a read on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("root reads through mode bits")
	}
}

func TestPatchStdoutOnSuccessIsTheChangeset(t *testing.T) {
	bin := buildC4(t)
	files := map[string]string{
		"t/a": "a\n", "t/b": "b\n", "t/sub/c": "c\n",
		"d/a": "a\n", "d/old": "old\n",
	}
	forms := []struct {
		name string
		args func(c *stdoutCase, target string) []string
		real bool
	}{
		{"c4m DIR", func(c *stdoutCase, T string) []string { return []string{"patch", T, c.path("d") + "/"} }, true},
		{"c4m DIR --no-store", func(c *stdoutCase, T string) []string { return []string{"patch", "--no-store", T, c.path("d") + "/"} }, true},
		{"c4m DIR --dry-run", func(c *stdoutCase, T string) []string { return []string{"patch", "--dry-run", T, c.path("d") + "/"} }, false},
		{"DIR DIR", func(c *stdoutCase, _ string) []string { return []string{"patch", c.path("t") + "/", c.path("d") + "/"} }, true},
		{"DIR DIR --no-store", func(c *stdoutCase, _ string) []string {
			return []string{"patch", "--no-store", c.path("t") + "/", c.path("d") + "/"}
		}, true},
		{"DIR DIR --dry-run", func(c *stdoutCase, _ string) []string {
			return []string{"patch", "--dry-run", c.path("t") + "/", c.path("d") + "/"}
		}, false},
	}
	for _, f := range forms {
		t.Run(f.name, func(t *testing.T) {
			c := newStdoutCase(t, bin, files)
			before := c.describe(t, c.path("d"), "before.c4m", false)
			target := c.describe(t, c.path("t"), "T.c4m", true)
			want := c.diff(t, before, target)
			out, stderr, code := c.run(t, f.args(c, target)...)
			if code != 0 {
				t.Fatalf("rc %d: %s", code, stderr)
			}
			if out != want {
				t.Errorf("stdout is not the changeset c4 diff writes:\ngot:\n%s\nwant:\n%s", out, want)
			}
			if strings.Contains(stderr, "no changeset") {
				t.Errorf("a run that reached the target says there is no changeset:\n%s", stderr)
			}
			if f.real && c.scan(t, c.path("d")) != c.scan(t, c.path("t")) {
				t.Errorf("d is not t after the run")
			}
		})
	}

	t.Run("-q prints nothing", func(t *testing.T) {
		c := newStdoutCase(t, bin, files)
		target := c.describe(t, c.path("t"), "T.c4m", true)
		out, stderr, code := c.run(t, "patch", "-q", target, c.path("d")+"/")
		if code != 0 || out != "" {
			t.Errorf("-q: rc %d, stdout:\n%s%s", code, out, stderr)
		}
	})

	// The docs' round trip: keep stdout as a changeset file, revert with it.
	t.Run("c4m DIR > changeset.c4m, then -r changeset.c4m", func(t *testing.T) {
		c := newStdoutCase(t, bin, files)
		start := c.scan(t, c.path("d"))
		before := c.describe(t, c.path("d"), "before.c4m", false)
		target := c.describe(t, c.path("t"), "T.c4m", true)
		out, stderr, code := c.run(t, "patch", target, c.path("d")+"/")
		if code != 0 {
			t.Fatalf("rc %d: %s", code, stderr)
		}
		requireStored(t, c.st, priorState(t, stderr))
		cs := c.path("changeset.c4m")
		ioutil.WriteFile(cs, []byte(out), 0644)
		// -r prints the reverse changeset: what c4 diff writes from the
		// patched d to its start.
		after := c.describe(t, c.path("d"), "after.c4m", false)
		want := c.diff(t, after, before)
		out, stderr, code = c.run(t, "patch", "-r", cs, c.path("d")+"/")
		if code != 0 {
			t.Fatalf("-r changeset.c4m: rc %d: %s", code, stderr)
		}
		if got := c.scan(t, c.path("d")); got != start {
			t.Errorf("-r changeset.c4m did not restore d:\ngot:\n%s\nwant:\n%s", got, start)
		}
		if out != want {
			t.Errorf("-r stdout is not the reverse changeset:\ngot:\n%s\nwant:\n%s", out, want)
		}
	})
}

// expectNoChangeset: the rc wanted, nothing on stdout.
func expectNoChangeset(t *testing.T, out, stderr string, code, wantCode int) {
	t.Helper()
	if code != wantCode {
		t.Errorf("rc %d, want %d:\n%s", code, wantCode, stderr)
	}
	if out != "" {
		t.Errorf("stdout carries a changeset the run didn't make:\n%s", out)
	}
}

func TestPatchRefusalPrintsNothing(t *testing.T) {
	bin := buildC4(t)
	files := map[string]string{"t/a": "a\n", "t/new": "new\n", "d/a": "a\n"}

	t.Run("missing content", func(t *testing.T) {
		for _, flag := range []string{"", "--no-store", "--dry-run"} {
			c := newStdoutCase(t, bin, files)
			target := c.describe(t, c.path("t"), "T.c4m", false) // new's bytes in no store
			start := c.scan(t, c.path("d"))
			args := []string{"patch", target, c.path("d") + "/"}
			if flag != "" {
				args = []string{"patch", flag, target, c.path("d") + "/"}
			}
			out, stderr, code := c.run(t, args...)
			expectNoChangeset(t, out, stderr, code, 1)
			if !strings.Contains(stderr, "Missing content for 1 entries") {
				t.Errorf("%s: stderr doesn't name the missing content:\n%s", flag, stderr)
			}
			if c.scan(t, c.path("d")) != start {
				t.Errorf("%s: d changed in a refused run", flag)
			}
		}
	})

	t.Run("the store unreadable", func(t *testing.T) {
		skipModeBits(t)
		c := newStdoutCase(t, bin, files)
		target := c.describe(t, c.path("t"), "T.c4m", true)
		os.Chmod(c.st, 0)
		defer os.Chmod(c.st, 0755)
		out, stderr, code := c.run(t, "patch", "--no-store", target, c.path("d")+"/")
		expectNoChangeset(t, out, stderr, code, 1)
		if !strings.Contains(stderr, "can't read the content of 1 entry") {
			t.Errorf("stderr doesn't say the content couldn't be read:\n%s", stderr)
		}
	})

	t.Run("the capture refused", func(t *testing.T) {
		skipModeBits(t)
		c := newStdoutCase(t, bin, files)
		target := c.describe(t, c.path("t"), "T.c4m", true)
		os.Chmod(c.st, 0)
		defer os.Chmod(c.st, 0755)
		out, stderr, code := c.run(t, "patch", target, c.path("d")+"/")
		expectNoChangeset(t, out, stderr, code, 1)
		if !strings.Contains(stderr, "nothing claimed") {
			t.Errorf("stderr doesn't say the capture failed:\n%s", stderr)
		}
	})

	t.Run("a folder it can't list", func(t *testing.T) {
		skipModeBits(t)
		c := newStdoutCase(t, bin, map[string]string{"t/a": "a\n", "t/sub/x": "x\n", "t/b": "b\n", "d/a": "a\n", "d/sub/x": "x\n"})
		target := c.describe(t, c.path("t"), "T.c4m", true)
		os.Chmod(c.path("d/sub"), 0)
		defer os.Chmod(c.path("d/sub"), 0755)
		out, stderr, code := c.run(t, "patch", "--no-store", target, c.path("d")+"/")
		expectNoChangeset(t, out, stderr, code, 1)
		if !strings.Contains(stderr, "Error scanning") {
			t.Errorf("stderr doesn't say the folder couldn't be read:\n%s", stderr)
		}
	})
}

// A run that fails part way prints nothing on stdout and says so, and the
// stored prior state brings the start back.
func TestPatchPartWayPrintsNothing(t *testing.T) {
	skipModeBits(t)
	bin := buildC4(t)

	t.Run("c4m DIR", func(t *testing.T) {
		c := newStdoutCase(t, bin, map[string]string{"t/a": "a\n", "t/new": "new\n", "t/z": "z\n", "d/keep": "keep\n"})
		start := c.scan(t, c.path("d"))
		target := c.describe(t, c.path("t"), "T.c4m", true)
		obj := c.object(t, c.path("t/new"))
		os.Chmod(obj, 0)
		out, stderr, code := c.run(t, "patch", target, c.path("d")+"/")
		os.Chmod(obj, 0644)
		expectNoChangeset(t, out, stderr, code, 1)
		want := "no changeset: " + c.path("d") + "/ is not the target: 3 changes made, 1 failed"
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr doesn't say why there is no changeset (want %q):\n%s", want, stderr)
		}
		if _, err := os.Stat(c.path("d/z")); err != nil {
			t.Fatalf("z wasn't written, so the run didn't fail part way as the case needs: %v", err)
		}
		_, stderr, code = c.run(t, "patch", "-r", priorState(t, stderr), c.path("d")+"/")
		if code != 0 {
			t.Fatalf("-r ID: rc %d: %s", code, stderr)
		}
		if got := c.scan(t, c.path("d")); got != start {
			t.Errorf("-r ID did not restore d:\ngot:\n%s\nwant:\n%s", got, start)
		}
	})

	// DIR DIR reads every target file from SRC, so its part-way failure
	// here is a removal: a destination file flagged immutable.
	t.Run("DIR DIR", func(t *testing.T) {
		chflags, err := exec.LookPath("chflags")
		if err != nil {
			t.Skip("no chflags to make a file its owner can't remove")
		}
		c := newStdoutCase(t, bin, map[string]string{"t/a": "a\n", "t/n": "n\n", "d/a": "a\n", "d/old": "old\n"})
		if out, err := exec.Command(chflags, "uchg", c.path("d/old")).CombinedOutput(); err != nil {
			t.Skipf("chflags uchg: %v: %s", err, out)
		}
		defer exec.Command(chflags, "nouchg", c.path("d/old")).Run()
		out, stderr, code := c.run(t, "patch", "--no-store", c.path("t")+"/", c.path("d")+"/")
		expectNoChangeset(t, out, stderr, code, 1)
		want := "no changeset: " + c.path("d") + "/ is not the target: 1 change made, 1 failed"
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr doesn't say why there is no changeset (want %q):\n%s", want, stderr)
		}
		if _, err := os.Stat(c.path("d/n")); err != nil {
			t.Fatalf("n wasn't written, so the run didn't fail part way as the case needs: %v", err)
		}
	})

	t.Run("-r", func(t *testing.T) {
		c := newStdoutCase(t, bin, map[string]string{"t/a": "a\n", "d/a": "a\n", "d/old": "old\n", "d/z": "z\n"})
		_, stderr, code := c.run(t, "patch", c.path("t")+"/", c.path("d")+"/")
		if code != 0 {
			t.Fatalf("the forward run: rc %d: %s", code, stderr)
		}
		prior := priorState(t, stderr)
		ioutil.WriteFile(c.path("t/old"), []byte("old\n"), 0644)
		obj := c.object(t, c.path("t/old"))
		os.Chmod(obj, 0)
		out, stderr, code := c.run(t, "patch", "-r", "--no-store", prior, c.path("d")+"/")
		os.Chmod(obj, 0644)
		expectNoChangeset(t, out, stderr, code, 1)
		if !strings.Contains(stderr, "no changeset: "+c.path("d")+"/ is not the target:") || !strings.Contains(stderr, "1 failed") {
			t.Errorf("stderr doesn't say why there is no changeset:\n%s", stderr)
		}
	})
}

// A run whose names the destination folds (README.md and readme.md) writes
// the rest and exits 2: not the target, so nothing on stdout.
func TestPatchRefusedNamesPrintNothing(t *testing.T) {
	probe := t.TempDir()
	ioutil.WriteFile(filepath.Join(probe, "F"), nil, 0644)
	if _, err := os.Stat(filepath.Join(probe, "f")); err != nil {
		t.Skip("this filesystem keeps F and f apart")
	}
	bin := buildC4(t)
	c := newStdoutCase(t, bin, map[string]string{"t1/README.md": "upper\n", "t2/readme.md": "lower\n"})
	for _, d := range []string{"t1", "t2"} {
		os.Chtimes(c.path(d), stdoutStamp, stdoutStamp)
	}
	t1 := c.describe(t, c.path("t1"), "t1.c4m", true)
	t2 := c.describe(t, c.path("t2"), "t2.c4m", true)
	merged, stderr, code := c.run(t, "merge", t1, t2)
	if code != 0 || !strings.Contains(merged, " README.md ") || !strings.Contains(merged, " readme.md ") {
		t.Fatalf("precondition: c4 merge doesn't give both names (rc %d):\n%s%s", code, merged, stderr)
	}
	target := c.path("T.c4m")
	ioutil.WriteFile(target, []byte(merged), 0644)
	out, stderr, code := c.run(t, "patch", "--no-store", target, c.path("d")+"/")
	expectNoChangeset(t, out, stderr, code, 2)
	want := "no changeset: " + c.path("d") + "/ is not the target: 1 change made, 1 entry refused"
	if !strings.Contains(stderr, want) {
		t.Errorf("stderr doesn't say why there is no changeset (want %q):\n%s", want, stderr)
	}
}
