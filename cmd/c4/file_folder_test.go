package main

import (
	"io/ioutil"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	c4mpkg "github.com/Avalanche-io/c4/c4m"
)

// c4 patch refuses a description naming a file x and a folder x/ in one
// folder, before anything changes. Such a description is what the library's
// three-way merge returns for a kind clash it reports (both entries kept,
// neither renamed): here the merge of t0 = {o, x} and t1 = {o, x/ = {y}}
// over an empty base. Through 1.0.26 the run failed with "mkdir …/x: not a
// directory" and set the folder's mode on file x. (Until 1.0.28 this test
// made the description from a patch made for another state, t0 followed by
// a diff from {o} to t1, which c4 now refuses as the wrong base.)
func TestPatchRefusesAFileAndAFolderOfOneName(t *testing.T) {
	bin := buildC4(t)
	root := t.TempDir()
	stamp := time.Date(2021, 3, 4, 5, 6, 0, 0, time.UTC)
	for rel, body := range map[string]string{
		"t0/o": "o\n", "t0/x": "xfile\n",
		"t1/o": "o\n", "t1/x/y": "y\n",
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
	for _, d := range []string{"t0", "t1/x", "t1", "D"} {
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
	t0, t1 := c4m("t0"), c4m("t1")
	load := func(p string) *c4mpkg.Manifest {
		m, err := c4mpkg.Unmarshal([]byte(readFile(t, p)))
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	merged, conflicts, err := c4mpkg.Merge(c4mpkg.NewManifest(), load(t0), load(t1))
	if err != nil || len(conflicts) != 1 || conflicts[0].Path != "x" {
		t.Fatalf("precondition: the merge reports %v, %v; want one conflict on x", conflicts, err)
	}
	text, err := c4mpkg.Marshal(merged)
	if err != nil {
		t.Fatal(err)
	}
	resolved := string(text)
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
