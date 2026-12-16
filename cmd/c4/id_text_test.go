package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A C4 ID given on the command line is parsed strictly: 88 valid digits
// naming 2^512 or more are not a C4 ID, and `c4 cat` and `c4 patch -r`
// refuse them, naming the range, with nothing on stdout and nothing
// changed. Through 1.0.27 such a text was read as some other C4 ID (its
// high bytes kept) and looked up in the store.
func TestCommandLineIDsAreParsedStrictly(t *testing.T) {
	bin := buildC4(t)
	env := storePassEnv(t)
	outOfRange := "c4" + strings.Repeat("z", 88)

	out, stderr, code := runC4Env(t, bin, env, "", "cat", outOfRange)
	if code == 0 || out != "" || !strings.Contains(stderr, "range") {
		t.Errorf("c4 cat: exit %d, stdout %q, stderr %q", code, out, stderr)
	}

	d := filepath.Join(t.TempDir(), "d")
	writeTree(t, d, map[string]string{"a.txt": "a"})
	before, _, _ := runC4Env(t, bin, env, "", "id", d+"/")
	out, stderr, code = runC4Env(t, bin, env, "", "patch", "-r", outOfRange, d+"/")
	if code == 0 || out != "" || !strings.Contains(stderr, "range") {
		t.Errorf("c4 patch -r: exit %d, stdout %q, stderr %q", code, out, stderr)
	}
	if after, _, _ := runC4Env(t, bin, env, "", "id", d+"/"); after != before {
		t.Errorf("c4 patch -r changed the folder:\n%swas\n%s", after, before)
	}
	if _, err := os.Stat(filepath.Join(d, "a.txt")); err != nil {
		t.Error(err)
	}
}
