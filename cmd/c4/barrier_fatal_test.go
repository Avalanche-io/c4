package main

import (
	"io/ioutil"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// A store write barrier that fails ends the run with rc 1 before anything
// is claimed: no "stored:", no C4 ID naming stored content, no c4m written
// as stored, nothing on stdout. Through 1.0.26 (and on the 1.0.27 line
// before this change) every such barrier only warned ("Warning: store
// sync: …"), and the run went on to print "stored: <ID>", or the stdin ID,
// or to write the c4m, with rc 0, while the store held none of it: c4 cat
// of the claimed ID said "content not found".
//
// The barrier is made to fail as the release lead measured it: the store's
// root holds a c4/ shard folder its owner can't write, so a Put lands its
// temp file in the root and the barrier's rename into c4/ is refused.

func failingBarrierStore(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("a folder's mode bits don't refuse a rename into it on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("root renames through mode bits")
	}
	st := filepath.Join(t.TempDir(), "store")
	if err := os.MkdirAll(filepath.Join(st, "c4"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(st, "c4"), 0555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(filepath.Join(st, "c4"), 0755) })
	return st
}

// barrierTree makes root/t/{a.txt, sub/x.txt} and root/f.txt, every time
// 2021-03-04T05:06:00Z.
func barrierTree(t *testing.T, root string) (tree, file string) {
	t.Helper()
	tree = filepath.Join(root, "t")
	file = filepath.Join(root, "f.txt")
	stamp := time.Date(2021, 3, 4, 5, 6, 0, 0, time.UTC)
	for p, body := range map[string]string{
		filepath.Join(tree, "a.txt"):        "a\n",
		filepath.Join(tree, "sub", "x.txt"): "x\n",
		file:                                "file\n",
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := ioutil.WriteFile(p, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(p, stamp, stamp)
	}
	os.Chtimes(filepath.Join(tree, "sub"), stamp, stamp)
	os.Chtimes(tree, stamp, stamp)
	return tree, file
}

// expectNothingClaimed checks one run against the rule.
func expectNothingClaimed(t *testing.T, stdout, stderr string, code int) {
	t.Helper()
	if code != 1 {
		t.Errorf("rc %d, want 1 for a failed write barrier", code)
	}
	if stdout != "" {
		t.Errorf("stdout after a failed write barrier: %q", stdout)
	}
	if strings.Contains(stderr, "stored:") {
		t.Errorf("stderr claims content stored after a failed write barrier:\n%s", stderr)
	}
	if !strings.Contains(stderr, "the store's write barrier failed; nothing claimed:") || !strings.Contains(stderr, "permission denied") {
		t.Errorf("stderr does not say the barrier failed and nothing is claimed, with the store's error:\n%s", stderr)
	}
}

func TestIDStoreFailedBarrierClaimsNothing(t *testing.T) {
	bin := buildC4(t)
	for _, form := range []string{"FILE", "FILE.c4m", "DIR", "stdin"} {
		t.Run(form, func(t *testing.T) {
			root := t.TempDir()
			tree, file := barrierTree(t, root)
			home := t.TempDir()
			c4m := filepath.Join(root, "t.c4m")
			out, stderr, code := runC4WithEnv(t, bin, map[string]string{"HOME": home}, "id", tree)
			if code != 0 {
				t.Fatalf("c4 id t: rc %d: %s", code, stderr)
			}
			if err := ioutil.WriteFile(c4m, []byte(out), 0644); err != nil {
				t.Fatal(err)
			}
			env := map[string]string{"HOME": home, "C4_STORE": failingBarrierStore(t)}
			var stdout string
			switch form {
			case "FILE":
				stdout, stderr, code = runC4WithEnv(t, bin, env, "id", "-s", file)
			case "FILE.c4m":
				stdout, stderr, code = runC4WithEnv(t, bin, env, "id", "-s", c4m)
			case "DIR":
				stdout, stderr, code = runC4WithEnv(t, bin, env, "id", "-s", tree)
			case "stdin":
				stdout, stderr, code = runC4Stdin(t, bin, env, file, "id", "-s")
			}
			expectNothingClaimed(t, stdout, stderr, code)
		})
	}
}

func TestPatchScanFailedBarrierClaimsNothing(t *testing.T) {
	bin := buildC4(t)
	t.Run("DIR OUT.c4m", func(t *testing.T) {
		root := t.TempDir()
		tree, _ := barrierTree(t, root)
		out := filepath.Join(root, "out.c4m")
		env := map[string]string{"HOME": t.TempDir(), "C4_STORE": failingBarrierStore(t)}
		stdout, stderr, code := runC4WithEnv(t, bin, env, "patch", tree, out)
		expectNothingClaimed(t, stdout, stderr, code)
		if _, err := os.Stat(out); !os.IsNotExist(err) {
			t.Errorf("out.c4m was written after a failed write barrier: %v", err)
		}
	})
	t.Run("SRC DEST", func(t *testing.T) {
		root := t.TempDir()
		tree, _ := barrierTree(t, root)
		dest := filepath.Join(root, "dest")
		env := map[string]string{"HOME": t.TempDir(), "C4_STORE": failingBarrierStore(t)}
		stdout, stderr, code := runC4WithEnv(t, bin, env, "patch", tree+"/", dest+"/")
		expectNothingClaimed(t, stdout, stderr, code)
		if _, err := os.Stat(dest); !os.IsNotExist(err) {
			t.Errorf("the destination was made after the scan's write barrier failed: %v", err)
		}
	})
}

// After an apply, a barrier that fails ends the run with rc 1, after the
// result and the prior-state line (both true: the capture's own barrier and
// read-back ran before the apply), saying whether the destination was
// changed and claiming nothing stored during the run. Through 1.0.26 it was
// a warning printed before the result.
//
// The fault reaches only the object stored during the apply: the store
// holds c4/ and, under it, a folder its owner can't write named for that
// object's next two characters, so only that object's rename is refused.
// The destination holds a.txt and b.txt with the same bytes and the target
// keeps a.txt, so the capture stores no copy of b's bytes (they are kept in
// place, at a.txt) and `c4 patch -s` must store them before removing b.txt:
// that barrier fails, b.txt is kept, and the barrier after the apply fails
// on the same object. `c4 patch SRC DEST` can't reach it this way: there
// the scan of SRC has already stored the bytes a.txt keeps.

type afterApplyCase struct {
	bin, root, src, dst, home, st string
}

func newAfterApplyCase(t *testing.T, files map[string]string) *afterApplyCase {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("a folder's mode bits don't refuse a rename into it on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("root renames through mode bits")
	}
	c := &afterApplyCase{bin: buildC4(t), root: t.TempDir(), home: t.TempDir()}
	c.src = filepath.Join(c.root, "t")
	c.dst = filepath.Join(c.root, "d")
	c.st = filepath.Join(c.root, "store")
	stamp := time.Date(2021, 3, 4, 5, 6, 0, 0, time.UTC)
	for rel, body := range files {
		p := filepath.Join(c.root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := ioutil.WriteFile(p, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(p, stamp, stamp)
	}
	for _, d := range []string{c.src, c.dst} {
		os.MkdirAll(d, 0755)
		os.Chtimes(d, stamp, stamp)
	}
	return c
}

// target writes c4's own description of t to T.c4m.
func (c *afterApplyCase) target(t *testing.T) string {
	t.Helper()
	out, stderr, code := runC4WithEnv(t, c.bin, map[string]string{"HOME": c.home}, "id", c.src)
	if code != 0 {
		t.Fatalf("c4 id t: rc %d: %s", code, stderr)
	}
	p := filepath.Join(c.root, "T.c4m")
	if err := ioutil.WriteFile(p, []byte(out), 0644); err != nil {
		t.Fatal(err)
	}
	return p
}

// refuse makes the store refuse the rename of b.txt's object only.
func (c *afterApplyCase) refuse(t *testing.T) {
	t.Helper()
	id, stderr, code := runC4Stdin(t, c.bin, map[string]string{"HOME": c.home}, filepath.Join(c.dst, "b.txt"), "id")
	id = strings.TrimSpace(id)
	if code != 0 || len(id) != 90 {
		t.Fatalf("c4 id < b.txt: rc %d %q: %s", code, id, stderr)
	}
	shard := filepath.Join(c.st, "c4", id[2:4])
	if err := os.MkdirAll(shard, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(shard, 0555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(shard, 0755) })
}

func (c *afterApplyCase) env() map[string]string {
	return map[string]string{"HOME": c.home, "C4_STORE": c.st}
}

// expectAfterApply checks one run: rc 1, "Reconciled", the prior-state
// line, then the barrier's failure in the wording for a changed (or
// unchanged) destination; b.txt kept and reported kept. b.txt kept means
// the destination is not the target, so stdout carries no changeset.
func (c *afterApplyCase) expectAfterApply(t *testing.T, stdout, stderr string, code int, changed bool) {
	t.Helper()
	if code != 1 {
		t.Errorf("rc %d, want 1", code)
	}
	if stdout != "" {
		t.Errorf("stdout carries a changeset, but b.txt was kept, so the destination is not the target:\n%s", stdout)
	}
	want := c.dst + "/ was changed; the store's write barrier failed after it:"
	if !changed {
		want = "the store's write barrier failed after an apply that changed nothing in " + c.dst + "/:"
	}
	reconciled := strings.Index(stderr, "Reconciled ")
	prior := strings.Index(stderr, "prior state stored:")
	failed := strings.Index(stderr, want)
	if reconciled < 0 || prior < 0 || failed < 0 {
		t.Fatalf("want \"Reconciled\", the prior-state line, then %q; got:\n%s", want, stderr)
	}
	if !(reconciled < prior && prior < failed) {
		t.Errorf("the barrier's failure is not reported after the result and the prior-state line:\n%s", stderr)
	}
	if !strings.Contains(stderr, "nothing stored during the run is claimed") || !strings.Contains(stderr, "permission denied") {
		t.Errorf("the barrier's failure does not claim nothing and name the store's error:\n%s", stderr)
	}
	if !strings.Contains(stderr, "kept "+filepath.Join(c.dst, "b.txt")) {
		t.Errorf("b.txt, whose bytes weren't stored, is not reported kept:\n%s", stderr)
	}
	if strings.Contains(stderr, "Warning: store sync") {
		t.Errorf("the barrier's failure is only a warning:\n%s", stderr)
	}
	if _, err := os.Stat(filepath.Join(c.dst, "b.txt")); err != nil {
		t.Errorf("b.txt, whose bytes weren't stored, was removed: %v", err)
	}
}

func TestPatchBarrierFailedAfterApply(t *testing.T) {
	t.Run("the destination changed", func(t *testing.T) {
		c := newAfterApplyCase(t, map[string]string{
			"t/a.txt": "same bytes\n", "t/c.txt": "new bytes\n",
			"d/a.txt": "same bytes\n", "d/b.txt": "same bytes\n",
		})
		target := c.target(t)
		c.refuse(t)
		stdout, stderr, code := runC4WithEnv(t, c.bin, c.env(), "patch", "-s", "--source", c.src, target, c.dst+"/")
		c.expectAfterApply(t, stdout, stderr, code, true)
		if _, err := os.Stat(filepath.Join(c.dst, "c.txt")); err != nil {
			t.Errorf("c.txt was not created, so the destination wasn't changed as the case needs: %v", err)
		}
	})
	t.Run("the apply changed nothing", func(t *testing.T) {
		c := newAfterApplyCase(t, map[string]string{
			"t/a.txt": "same bytes\n",
			"d/a.txt": "same bytes\n", "d/b.txt": "same bytes\n",
		})
		target := c.target(t)
		c.refuse(t)
		stdout, stderr, code := runC4WithEnv(t, c.bin, c.env(), "patch", "-s", target, c.dst+"/")
		c.expectAfterApply(t, stdout, stderr, code, false)
	})
	t.Run("c4 patch -r", func(t *testing.T) {
		// A prior state of d holding a.txt alone, stored by a healthy run
		// that adds a1.txt and b.txt (a.txt's bytes); then the revert, with
		// the store refusing b's object, removes a1.txt (its bytes are in
		// the store, from the capture) and must store b's bytes before
		// removing b.txt. a1.txt sorts first, so it is removed before b's
		// barrier fails; after that failure b's object stays queued, and
		// every later barrier in the run fails on it too.
		c := newAfterApplyCase(t, map[string]string{
			"t/a.txt": "same bytes\n", "t/a1.txt": "new bytes\n", "t/b.txt": "same bytes\n",
			"d/a.txt": "same bytes\n",
		})
		target := c.target(t)
		_, stderr, code := runC4WithEnv(t, c.bin, c.env(), "patch", "--source", c.src, target, c.dst+"/")
		if code != 0 {
			t.Fatalf("the healthy run: rc %d: %s", code, stderr)
		}
		prior := ""
		for _, f := range strings.Fields(stderr) {
			if strings.HasPrefix(f, "c4") && len(f) == 90 {
				prior = f
			}
		}
		if prior == "" {
			t.Fatalf("no prior state stored by the healthy run:\n%s", stderr)
		}
		c.refuse(t)
		stdout, stderr, code := runC4WithEnv(t, c.bin, c.env(), "patch", "-s", "-r", prior, c.dst+"/")
		c.expectAfterApply(t, stdout, stderr, code, true)
		if _, err := os.Stat(filepath.Join(c.dst, "a1.txt")); !os.IsNotExist(err) {
			t.Errorf("a1.txt is still in d after the revert, so the destination wasn't changed as the case needs: %v", err)
		}
	})
}
