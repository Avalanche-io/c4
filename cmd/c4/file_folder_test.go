package main

import (
	"io/ioutil"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// c4 patch refuses a description naming a file x and a folder x/ in one
// folder, before anything changes. Such a description comes from a patch
// made for another state: here t0's description followed by a diff made
// from tb = {o} to t1 = {o, x/ = {y}}, which c4 patch resolves to o, file
// x and folder x/ side by side. Through 1.0.26 the run failed with
// "mkdir …/x: not a directory" and set the folder's mode on file x.
func TestPatchRefusesAFileAndAFolderOfOneName(t *testing.T) {
	bin := buildC4(t)
	root := t.TempDir()
	stamp := time.Date(2021, 3, 4, 5, 6, 0, 0, time.UTC)
	for rel, body := range map[string]string{
		"t0/o": "o\n", "t0/x": "xfile\n",
		"t1/o": "o\n", "t1/x/y": "y\n",
		"tb/o": "o\n",
		"D/o":  "o\n", "D/x": "xfile\n",
	} {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := ioutil.WriteFile(p, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(p, stamp, stamp)
	}
	for _, d := range []string{"t0", "t1/x", "t1", "tb", "D"} {
		os.Chtimes(filepath.Join(root, d), stamp, stamp)
	}
	env := map[string]string{"HOME": t.TempDir(), "C4_STORE": filepath.Join(root, "store")}
	c4m := func(name string) string {
		out, stderr, code := runC4WithEnv(t, bin, env, "id", "-s", filepath.Join(root, name))
		if code != 0 {
			t.Fatalf("c4 id -s %s: rc %d: %s", name, code, stderr)
		}
		p := filepath.Join(root, name+".c4m")
		if err := ioutil.WriteFile(p, []byte(out), 0644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	t0, t1, tb := c4m("t0"), c4m("t1"), c4m("tb")
	diff, stderr, code := runC4WithEnv(t, bin, env, "diff", tb, t1)
	if code != 0 {
		t.Fatalf("c4 diff tb t1: rc %d: %s", code, stderr)
	}
	base, err := ioutil.ReadFile(t0)
	if err != nil {
		t.Fatal(err)
	}
	chain := filepath.Join(root, "chain.c4m")
	if err := ioutil.WriteFile(chain, append(base, diff...), 0644); err != nil { // as `c4 diff >> FILE` grows it
		t.Fatal(err)
	}
	resolved, stderr, code := runC4WithEnv(t, bin, env, "patch", chain)
	if code != 0 {
		t.Fatalf("c4 patch chain.c4m: rc %d: %s", code, stderr)
	}
	if !strings.Contains(resolved, " x ") || !strings.Contains(resolved, " x/ ") {
		t.Fatalf("precondition: the resolved description doesn't name both x and x/:\n%s", resolved)
	}
	target := filepath.Join(root, "T.c4m")
	if err := ioutil.WriteFile(target, []byte(resolved), 0644); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(root, "D")
	scanD := func() string {
		out, stderr, code := runC4WithEnv(t, bin, map[string]string{"HOME": env["HOME"]}, "id", dst)
		if code != 0 {
			t.Fatalf("c4 id D: rc %d: %s", code, stderr)
		}
		return out
	}
	before := scanD()
	xBefore, err := os.Stat(filepath.Join(dst, "x"))
	if err != nil {
		t.Fatal(err)
	}
	// A refused plan prints no changeset (c4 patch prints one only when
	// the destination now equals the target), in a dry run too.
	stdout, stderr, code := runC4WithEnv(t, bin, env, "patch", "--dry-run", target, dst+"/")
	if code != 1 || stdout != "" {
		t.Errorf("--dry-run: rc %d, want 1; stdout:\n%s", code, stdout)
	}
	stdout, stderr, code = runC4WithEnv(t, bin, env, "patch", "--no-store", target, dst+"/")
	if code != 1 {
		t.Errorf("rc %d, want 1", code)
	}
	if stdout != "" {
		t.Errorf("stdout carries a changeset the refused run didn't make:\n%s", stdout)
	}
	if !strings.Contains(stderr, "names both the file x and the folder x/") {
		t.Errorf("stderr does not name both entries:\n%s", stderr)
	}
	if after := scanD(); after != before {
		t.Errorf("D changed in a refused run:\nbefore:\n%s\nafter:\n%s", before, after)
	}
	// Compared with what it was, not a constant: on Windows a file reads
	// back as -rw-rw-rw-.
	if info, err := os.Stat(filepath.Join(dst, "x")); err != nil || info.Mode() != xBefore.Mode() || !info.ModTime().Equal(xBefore.ModTime()) {
		t.Errorf("D/x after the refused run: %v %v, was %v %v", info.Mode(), err, xBefore.Mode(), xBefore.ModTime())
	}
}
