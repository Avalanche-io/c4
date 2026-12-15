package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A patch made for one state and put after another (`cat y.c4m d.c4m`,
// d = `c4 diff a.c4m b.c4m`) is refused by every reader and by c4 patch into
// a folder, naming the C4 ID the section carries and the state the sections
// before it make; the folder is left as it was. c4 log lists the sections
// before it first, and c4 split still cuts before it, so the repair is
// log, split and diff again. Through 1.0.27 every reader applied it, rc 0.
func TestPatchMadeForAnotherStateIsRefused(t *testing.T) {
	bin := buildC4(t)
	dir := t.TempDir()
	env := map[string]string{"HOME": filepath.Join(dir, "home"), "C4_STORE": filepath.Join(dir, "store")}
	stamp := time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)
	for rel, body := range map[string]string{"a/f": "f\n", "b/k": "k\n", "y/f": "f\n", "y/j": "j\n"} {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(p, stamp, stamp)
	}
	for _, d := range []string{"a", "b", "y"} {
		os.Chtimes(filepath.Join(dir, d), stamp, stamp)
	}
	c4 := func(args ...string) (string, string, int) {
		t.Helper()
		return runC4WithEnv(t, bin, env, args...)
	}
	scan := map[string]string{}
	for _, d := range []string{"a", "b", "y"} {
		out, stderr, code := c4("id", "-s", filepath.Join(dir, d)+"/")
		if code != 0 {
			t.Fatalf("c4 id -s %s: rc %d: %s", d, code, stderr)
		}
		scan[d] = filepath.Join(dir, d+".c4m")
		if err := os.WriteFile(scan[d], []byte(out), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	d, stderr, code := c4("diff", scan["a"], scan["b"])
	if code != 0 {
		t.Fatalf("c4 diff a b: rc %d: %s", code, stderr)
	}
	aID := strings.SplitN(d, "\n", 2)[0]
	bad := filepath.Join(dir, "bad.c4m")
	if err := os.WriteFile(bad, []byte(readFile(t, scan["y"])+d), 0o644); err != nil {
		t.Fatal(err)
	}
	yID := descriptionID(t, readFile(t, scan["y"]))

	refused := func(what, out, stderr string, code int) {
		t.Helper()
		if code != 1 {
			t.Errorf("%s: rc %d, want 1 (stderr %q)", what, code, stderr)
		}
		if !strings.Contains(stderr, "patch ID does not match prior content") || !strings.Contains(stderr, aID) || !strings.Contains(stderr, yID) {
			t.Errorf("%s: stderr doesn't name the mismatch, %s and %s: %q", what, aID, yID, stderr)
		}
		if strings.Contains(stderr, "panic") {
			t.Errorf("%s panicked: %q", what, stderr)
		}
		if what != "c4 log" && out != "" {
			t.Errorf("%s printed %q on stdout", what, out)
		}
	}
	for _, c := range []struct {
		name string
		args []string
	}{
		{"c4 id", []string{"id", bad}},
		{"c4 patch", []string{"patch", bad}},
		{"c4 patch -n 2", []string{"patch", "-n", "2", bad}},
		{"c4 diff", []string{"diff", bad, scan["y"]}},
		{"c4 merge", []string{"merge", bad, scan["y"]}},
		{"c4 intersect path", []string{"intersect", "path", bad, scan["y"]}},
		{"c4 explain id", []string{"explain", "id", bad}},
		{"c4 cat -e", []string{"cat", "-e", bad}},
	} {
		out, stderr, code := c4(c.args...)
		refused(c.name, out, stderr, code)
	}

	// c4 log lists the sections before the bad one, then refuses.
	out, stderr, code := c4("log", bad)
	refused("c4 log", out, stderr, code)
	if lines := strings.Split(strings.TrimSpace(out), "\n"); len(lines) != 1 || !strings.HasPrefix(lines[0], "1  "+yID) {
		t.Errorf("c4 log lists %q, want only row 1, y's state", out)
	}

	// c4 split cuts before the bad section: the good part comes back.
	s1, s2 := filepath.Join(dir, "s1.c4m"), filepath.Join(dir, "s2.c4m")
	if _, stderr, code := c4("split", bad, "1", s1, s2); code != 0 {
		t.Fatalf("c4 split bad.c4m 1: rc %d: %s", code, stderr)
	}
	if got := descriptionID(t, readFile(t, s1)); got != yID {
		t.Errorf("split's before half is %s, want y's state %s", got, yID)
	}

	// Into a folder, under every capture setting: refused, the folder as it was.
	for _, flags := range [][]string{nil, {"--no-store"}, {"--dry-run"}} {
		dest := filepath.Join(dir, "D"+strings.Join(flags, ""))
		for name, body := range map[string]string{"f": "f\n", "j": "j\n"} {
			os.MkdirAll(dest, 0o755)
			os.WriteFile(filepath.Join(dest, name), []byte(body), 0o644)
		}
		args := append(append([]string{"patch"}, flags...), bad, dest+"/")
		out, stderr, code := c4(args...)
		refused("c4 "+strings.Join(args[:len(args)-2], " ")+" bad.c4m D/", out, stderr, code)
		entries, _ := os.ReadDir(dest)
		if len(entries) != 2 || entries[0].Name() != "f" || entries[1].Name() != "j" {
			t.Errorf("%v: D holds %v, want f and j untouched", flags, entries)
		}
	}
}
