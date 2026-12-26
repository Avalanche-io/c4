package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// `c4 diff` given a one-level description (`c4 cat` of a stored description
// ID: every folder carried by reference) on either side compares what each
// folder holds. Where both sides hold a folder, one carries it by
// reference, and their C4 IDs differ, its listing is read from the store
// by that C4 ID, checked against it, and the diff is the diff of the full
// descriptions, byte for byte. A listing the store lacks refuses the diff,
// naming the folder and its C4 ID, with nothing on stdout. A folder both
// sides carry with one C4 ID is the same folder, and nothing is read for
// it. B changes a file two levels down too (sub/deep/), so the diff must
// read listings as deep as the sides differ. Through 1.0.27 a folder carried by reference was taken for empty,
// and the patch named every file of the other side's folder as added or
// removed, exit 0.

type diffByRef struct {
	bin, work string
	env       map[string]string
	files     map[string]string // name -> path: A.c4m, B.c4m, A1.c4m, B1.c4m, B/
}

func newDiffByRef(t *testing.T) *diffByRef {
	t.Helper()
	f := &diffByRef{bin: buildC4(t), work: t.TempDir(), env: storePassEnv(t), files: map[string]string{}}
	trees := map[string]map[string]string{
		"A": {"one.txt": "a", "sub/s.txt": "s", "sub/deep/d.txt": "d", "other/x.txt": "x"},
		"B": {"one.txt": "changed", "sub/s.txt": "s", "sub/new.txt": "n", "sub/deep/d.txt": "d", "sub/deep/e.txt": "e", "other/x.txt": "x"},
	}
	for _, name := range []string{"A", "B"} {
		root := filepath.Join(f.work, name)
		writeTree(t, root, trees[name])
		settleTree(t, root)
		f.files[name+"/"] = root + "/"
		full, stderr, code := runC4Env(t, f.bin, f.env, "", "id", "-s", root+"/")
		if code != 0 {
			t.Fatalf("c4 id -s: exit %d: %s", code, stderr)
		}
		f.files[name+".c4m"] = f.write(t, name+".c4m", full)
		// The one-level description: c4 cat of the description ID.
		one, stderr, code := runC4Env(t, f.bin, f.env, "", "cat", descID(t, full).String())
		if code != 0 {
			t.Fatalf("c4 cat: exit %d: %s", code, stderr)
		}
		if n := strings.Count(one, "\n"); n != 3 {
			t.Fatalf("%s's one-level description has %d lines, want 3:\n%s", name, n, one)
		}
		f.files[name+"1.c4m"] = f.write(t, name+"1.c4m", one)
	}
	return f
}

func (f *diffByRef) write(t *testing.T, name, text string) string {
	t.Helper()
	p := filepath.Join(f.work, name)
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func (f *diffByRef) diff(t *testing.T, env map[string]string, a, b string) (string, string, int) {
	t.Helper()
	return runC4Env(t, f.bin, env, "", "diff", f.files[a], f.files[b])
}

// listingOf returns the C4 ID a description's folder line carries.
func listingOf(t *testing.T, text, folder string) string {
	t.Helper()
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 5 && !strings.HasPrefix(line, " ") && fields[3] == folder {
			return fields[len(fields)-1]
		}
	}
	t.Fatalf("no %s line in\n%s", folder, text)
	return ""
}

// removeObject removes the object named id from the test's store.
func (f *diffByRef) removeObject(t *testing.T, id string) {
	t.Helper()
	n := 0
	filepath.Walk(f.env["C4_STORE"], func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && filepath.Base(p) == id && os.Remove(p) == nil {
			n++
		}
		return nil
	})
	if n != 1 {
		t.Fatalf("removed %d copies of %s from the store", n, id)
	}
}

func TestDiffWithAOneLevelDescriptionReadsTheListing(t *testing.T) {
	f := newDiffByRef(t)
	want, stderr, code := f.diff(t, f.env, "A.c4m", "B.c4m")
	if code != 0 || !strings.Contains(want, " e.txt ") {
		t.Fatalf("c4 diff A.c4m B.c4m: exit %d, %s\n%s", code, stderr, want)
	}
	for _, pair := range [][2]string{
		{"A1.c4m", "B/"}, {"A1.c4m", "B.c4m"}, {"A.c4m", "B1.c4m"}, {"A1.c4m", "B1.c4m"},
	} {
		got, stderr, code := f.diff(t, f.env, pair[0], pair[1])
		if code != 0 || got != want {
			t.Errorf("c4 diff %s %s: exit %d, %s\n%swant the diff of the full descriptions:\n%s", pair[0], pair[1], code, stderr, got, want)
		}
	}

	// other/ is one folder on both sides by its C4 ID: nothing is read for
	// it, so the diff is the same with its listing gone from the store.
	a, err := os.ReadFile(f.files["A.c4m"])
	if err != nil {
		t.Fatal(err)
	}
	f.removeObject(t, listingOf(t, string(a), "other/"))
	got, stderr, code := f.diff(t, f.env, "A1.c4m", "B/")
	if code != 0 || got != want {
		t.Errorf("c4 diff A1.c4m B/ with other/'s listing gone: exit %d, %s\n%swant\n%s", code, stderr, got, want)
	}
}

func TestDiffWithAOneLevelDescriptionRefusesWithoutTheListing(t *testing.T) {
	f := newDiffByRef(t)
	a, err := os.ReadFile(f.files["A.c4m"])
	if err != nil {
		t.Fatal(err)
	}
	sub := listingOf(t, string(a), "sub/")

	// No store at all.
	empty := storePassEnv(t)
	out, stderr, code := f.diff(t, empty, "A1.c4m", "B/")
	if code == 0 || out != "" || !strings.Contains(stderr, "sub/") || !strings.Contains(stderr, sub) {
		t.Errorf("c4 diff A1.c4m B/ with nothing stored: exit %d, stdout\n%s\nstderr\n%s", code, out, stderr)
	}

	// The store lacking sub/'s listing.
	f.removeObject(t, sub)
	out, stderr, code = f.diff(t, f.env, "A1.c4m", "B/")
	if code == 0 || out != "" || !strings.Contains(stderr, "sub/") || !strings.Contains(stderr, sub) || !strings.Contains(stderr, "sub/: listing not local: ") {
		t.Errorf("c4 diff A1.c4m B/ without sub/'s listing: exit %d, stdout\n%s\nstderr\n%s", code, out, stderr)
	}
}
