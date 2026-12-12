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
