package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Avalanche-io/c4/c4m"
)

// `c4 diff A.c4m B/` writes a patch over an external base: its first line
// is A's C4 ID, read from the store as `c4 id -s` stored it, the root's
// one-level listing with every folder carried by reference. A section that
// changes something under such a folder is applied to the folder's whole
// listing, read from the store by the folder's C4 ID. Through 1.0.27 the
// section's children were taken for the folder's whole content: `c4 patch`
// of the patch onto a folder at state A removed every file the patch never
// named inside a folder it changed, exit 0. Each check compares whole
// scans (the full nested c4m), never a description ID alone.

type overBaseShape struct {
	name   string
	states []map[string]string
	// flatByRef: the flattened chain carries a folder no section reached
	// by reference, so it is compared with the target by materialising it.
	flatByRef bool
}

var overBaseShapes = []overBaseShape{
	{name: "added beside an unchanged file", states: []map[string]string{
		{"one.txt": "a", "two.txt": "t", "sub/s.txt": "s"},
		{"one.txt": "changed", "two.txt": "t", "sub/s.txt": "s", "sub/new.txt": "n"},
	}},
	{name: "added two levels down", states: []map[string]string{
		{"one.txt": "a", "sub/k.txt": "k", "sub/deep/s.txt": "s"},
		{"one.txt": "a", "sub/k.txt": "k", "sub/deep/s.txt": "s", "sub/deep/new.txt": "n"},
	}},
	{name: "file removed inside", states: []map[string]string{
		{"one.txt": "a", "sub/s.txt": "s", "sub/r.txt": "r"},
		{"one.txt": "a", "sub/s.txt": "s"},
	}},
	{name: "folder removed inside", states: []map[string]string{
		{"one.txt": "a", "sub/s.txt": "s", "sub/gone/g.txt": "g"},
		{"one.txt": "a", "sub/s.txt": "s"},
	}},
	{name: "folder removed at the root", states: []map[string]string{
		{"one.txt": "a", "sub/s.txt": "s", "gone/g.txt": "g"},
		{"one.txt": "a", "sub/s.txt": "s"},
	}, flatByRef: true},
	{name: "untouched sibling folder", states: []map[string]string{
		{"sub/s.txt": "s", "other/x.txt": "x"},
		{"sub/s.txt": "s", "sub/new.txt": "n", "other/x.txt": "x"},
	}, flatByRef: true},
	{name: "two sections reaching two folders", states: []map[string]string{
		{"sub/s.txt": "s", "other/x.txt": "x"},
		{"sub/s.txt": "s", "sub/new.txt": "n", "other/x.txt": "x"},
		{"sub/s.txt": "s", "sub/new.txt": "n", "other/x.txt": "x", "other/y.txt": "y"},
	}},
}

type overBase struct {
	bin   string
	env   map[string]string
	work  string
	trees []string // each state's folder
	scans []string // each state's `c4 id -s` text
	chain string   // the chain file: `c4 diff tI.c4m tJ/` outputs appended
}

var overBaseTime = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func settleTree(t *testing.T, root string) {
	t.Helper()
	err := filepath.Walk(root, func(p string, _ os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		return os.Chtimes(p, overBaseTime, overBaseTime)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func newOverBase(t *testing.T, bin string, states []map[string]string) *overBase {
	t.Helper()
	f := &overBase{bin: bin, env: storePassEnv(t), work: t.TempDir()}
	for i, files := range states {
		root := filepath.Join(f.work, "t"+strconv.Itoa(i))
		writeTree(t, root, files)
		settleTree(t, root)
		out, stderr, code := runC4Env(t, bin, f.env, "", "id", "-s", root+"/")
		if code != 0 {
			t.Fatalf("c4 id -s: exit %d: %s", code, stderr)
		}
		if err := os.WriteFile(root+".c4m", []byte(out), 0o644); err != nil {
			t.Fatal(err)
		}
		f.trees = append(f.trees, root)
		f.scans = append(f.scans, out)
	}
	var chain string
	for i := 1; i < len(states); i++ {
		out, stderr, code := runC4Env(t, bin, f.env, "", "diff", f.trees[i-1]+".c4m", f.trees[i]+"/")
		if code != 0 && code != 1 {
			t.Fatalf("c4 diff: exit %d: %s", code, stderr)
		}
		chain += out
	}
	f.chain = filepath.Join(f.work, "chain.c4m")
	if err := os.WriteFile(f.chain, []byte(chain), 0o644); err != nil {
		t.Fatal(err)
	}
	return f
}

// dest returns a folder at state i (a copy of its tree), or an empty one
// for i < 0.
func (f *overBase) dest(t *testing.T, name string, i int) string {
	t.Helper()
	d := filepath.Join(f.work, name)
	if i < 0 {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		return d
	}
	files := map[string]string{}
	root := f.trees[i]
	err := filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		rel, _ := filepath.Rel(root, p)
		files[filepath.ToSlash(rel)] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	writeTree(t, d, files)
	settleTree(t, d)
	return d
}

func (f *overBase) scan(t *testing.T, dir string) string {
	t.Helper()
	out, stderr, code := runC4Env(t, f.bin, f.env, "", "id", dir+"/")
	if code != 0 {
		t.Fatalf("c4 id %s: exit %d: %s", dir, code, stderr)
	}
	return out
}

func TestPatchOverAStoredOneLevelBaseKeepsWhatItNeverNamed(t *testing.T) {
	bin := buildC4(t)
	for _, sh := range overBaseShapes {
		t.Run(sh.name, func(t *testing.T) {
			f := newOverBase(t, bin, sh.states)
			want := f.scans[len(f.scans)-1]
			for _, start := range []int{0, -1} {
				d := f.dest(t, "dest"+strconv.Itoa(start+1), start)
				_, stderr, code := runC4Env(t, bin, f.env, "", "patch", f.chain, d+"/")
				if code != 0 {
					t.Errorf("start %d: c4 patch: exit %d: %s", start, code, stderr)
					continue
				}
				if got := f.scan(t, d); got != want {
					t.Errorf("start %d: c4 patch left\n%swant\n%s", start, got, want)
				}
			}

			flat, stderr, code := runC4Env(t, bin, f.env, "", "patch", f.chain)
			if code != 0 {
				t.Fatalf("c4 patch (flatten): exit %d: %s", code, stderr)
			}
			if !sh.flatByRef {
				if flat != want {
					t.Errorf("c4 patch (flatten) gives\n%swant\n%s", flat, want)
				}
				return
			}
			// A folder no section reached is carried by reference; built
			// from the flattened form, the tree is the target.
			p := filepath.Join(f.work, "flat.c4m")
			if err := os.WriteFile(p, []byte(flat), 0o644); err != nil {
				t.Fatal(err)
			}
			d := f.dest(t, "fromflat", -1)
			if _, stderr, code := runC4Env(t, bin, f.env, "", "patch", p, d+"/"); code != 0 {
				t.Fatalf("c4 patch flat.c4m: exit %d: %s", code, stderr)
			}
			if got := f.scan(t, d); got != want {
				t.Errorf("built from the flattened chain:\n%swant\n%s", got, want)
			}
		})
	}
}

// A folder's listing the store lacks: the patch is refused, naming the
// folder and its C4 ID, and the destination is left as it was.
func TestPatchOverABaseWhoseFolderListingIsAbsentIsRefused(t *testing.T) {
	bin := buildC4(t)
	f := newOverBase(t, bin, overBaseShapes[0].states)
	a, err := c4m.Unmarshal([]byte(f.scans[0]))
	if err != nil {
		t.Fatal(err)
	}
	var sub string
	for _, e := range a.Entries {
		if e.Name == "sub/" {
			sub = e.C4ID.String()
		}
	}
	removed := 0
	filepath.Walk(f.env["C4_STORE"], func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && filepath.Base(p) == sub {
			if os.Remove(p) == nil {
				removed++
			}
		}
		return nil
	})
	if removed != 1 {
		t.Fatalf("removed %d copies of sub/'s listing %s from the store", removed, sub)
	}

	d := f.dest(t, "destA", 0)
	before := f.scan(t, d)
	out, stderr, code := runC4Env(t, bin, f.env, "", "patch", f.chain, d+"/")
	if code == 0 {
		t.Errorf("c4 patch exited 0:\n%s", stderr)
	}
	if out != "" {
		t.Errorf("c4 patch printed on stdout:\n%s", out)
	}
	if !strings.Contains(stderr, "sub/") || !strings.Contains(stderr, sub) {
		t.Errorf("the refusal does not name sub/ and %s:\n%s", sub, stderr)
	}
	if after := f.scan(t, d); after != before {
		t.Errorf("the destination changed:\n%swas\n%s", after, before)
	}

	out, stderr, code = runC4Env(t, bin, f.env, "", "patch", f.chain)
	if code == 0 || out != "" || !strings.Contains(stderr, sub) {
		t.Errorf("c4 patch (flatten): exit %d, stdout\n%s\nstderr\n%s", code, out, stderr)
	}
}

// The other readers of a patch over a stored base give the same state:
// c4 split's before file and c4 cat -r of the stored patch are B's scan,
// c4 cat -e lists what B holds, and c4 log counts what the section
// changed, never a folder's unchanged children as added or its removed
// ones as kept.
func TestReadersOfAPatchOverAStoredOneLevelBase(t *testing.T) {
	bin := buildC4(t)
	f := newOverBase(t, bin, overBaseShapes[0].states)
	want := f.scans[1]

	before := filepath.Join(f.work, "before.c4m")
	_, stderr, code := runC4Env(t, bin, f.env, "", "split", f.chain, "1", before, filepath.Join(f.work, "after.c4m"))
	if got, _ := os.ReadFile(before); code != 0 || string(got) != want {
		t.Errorf("c4 split: exit %d, %s; before file\n%swant\n%s", code, stderr, got, want)
	}

	chain, err := os.ReadFile(f.chain)
	if err != nil {
		t.Fatal(err)
	}
	id, stderr, code := runC4Env(t, bin, f.env, string(chain), "-s")
	if code != 0 {
		t.Fatalf("c4 -s: exit %d: %s", code, stderr)
	}
	id = strings.TrimSpace(id)
	out, stderr, code := runC4Env(t, bin, f.env, "", "cat", "-r", id)
	if code != 0 || out != want {
		t.Errorf("c4 cat -r: exit %d, %s\n%swant\n%s", code, stderr, out, want)
	}
	out, stderr, code = runC4Env(t, bin, f.env, "", "cat", "-e", id)
	if code != 0 || !strings.Contains(out, " s.txt ") || !strings.Contains(out, " new.txt ") {
		t.Errorf("c4 cat -e: exit %d, %s\n%s", code, stderr, out)
	}

	g := newOverBase(t, bin, []map[string]string{
		{"one.txt": "a", "sub/s.txt": "s", "sub/r.txt": "r", "sub/deep/d.txt": "d", "other/o.txt": "o"},
		{"one.txt": "a", "sub/s.txt": "s", "sub/deep/d.txt": "d", "sub/deep/n.txt": "n", "other/o.txt": "o"},
	})
	out, stderr, code = runC4Env(t, bin, g.env, "", "log", g.chain)
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if code != 0 || len(lines) != 2 || !strings.HasSuffix(lines[1], "+1 -1 ~2") {
		t.Errorf("c4 log: exit %d, %s\n%swant layer 1 to count +1 -1 ~2 (n.txt added, r.txt removed, sub/ and deep/ changed)", code, stderr, out)
	}
}

// A patch writer given a one-level description (`c4 cat` of a stored C4
// ID: every folder carried by reference) must read such a folder before it
// compares it. `c4 diff` reads its listing from the store, so each patch
// below is the patch of the full descriptions, byte for byte, and resolves
// to B, whose scan the result equals, applied over the stored base or after
// A's own description. Through 1.0.27 `c4 diff` read such a folder as
// empty and wrote a patch whose folder line its contents don't give: the
// fix to patches over a stored base refused those (tested with the library,
// TestSectionFolderLineItsContentsDontGiveIsRefused), and two of them had
// resolved to B on 1.0.27 only because its resolver read the base's folder
// as empty too.
func TestPatchesWrittenFromOneLevelDescriptions(t *testing.T) {
	bin := buildC4(t)
	f := newOverBase(t, bin, overBaseShapes[0].states)
	run := func(stdin string, args ...string) (string, string, int) {
		return runC4Env(t, bin, f.env, stdin, args...)
	}
	write := func(name, text string) string {
		p := filepath.Join(f.work, name)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	oneLevel := func(i int) string {
		out, stderr, code := run("", "cat", descID(t, f.scans[i]).String())
		if code != 0 {
			t.Fatalf("c4 cat: exit %d: %s", code, stderr)
		}
		return write("one-level"+strconv.Itoa(i)+".c4m", out)
	}
	a1, b1 := oneLevel(0), oneLevel(1)
	diff := func(old, new string) string {
		out, stderr, code := run("", "diff", old, new)
		if code != 0 && code != 1 {
			t.Fatalf("c4 diff %s %s: exit %d: %s", old, new, code, stderr)
		}
		return out
	}
	a := f.trees[0] + ".c4m"
	full := f.scans[0]
	rows := []struct {
		name, text string
		toB        bool
	}{
		{"diff A1 B1 over the stored base", diff(a1, b1), true},
		{"A, then diff A1 B1", full + diff(a1, b1), true},
		{"diff A B1 over the stored base", diff(a, b1), true},
		{"A, then diff A B1", full + diff(a, b1), true},
		{"diff A1 B/ over the stored base", diff(a1, f.trees[1]+"/"), true},
		{"A, then diff A1 B/", full + diff(a1, f.trees[1]+"/"), true},
	}
	whole := diff(a, f.trees[1]+"/")
	for _, d := range []string{diff(a1, b1), diff(a, b1), diff(a1, f.trees[1]+"/")} {
		if d != whole {
			t.Errorf("a diff from a one-level description:\n%swant the diff of the full descriptions:\n%s", d, whole)
		}
	}
	for i, row := range rows {
		p := write("row"+strconv.Itoa(i)+".c4m", row.text)
		for _, start := range []int{0, -1} {
			d := f.dest(t, "row"+strconv.Itoa(i)+"-"+strconv.Itoa(start+1), start)
			before := f.scan(t, d)
			out, stderr, code := run("", "patch", p, d+"/")
			after := f.scan(t, d)
			switch {
			case row.toB && (code != 0 || after != f.scans[1]):
				t.Errorf("%s, start %d: exit %d, %s; the folder scans as\n%swant B\n%s", row.name, start, code, stderr, after, f.scans[1])
			case !row.toB && code == 0:
				t.Errorf("%s, start %d: exit 0; the folder scans as\n%s", row.name, start, after)
			case !row.toB && (out != "" || after != before):
				t.Errorf("%s, start %d: refused, exit %d, but stdout %q and the folder changed:\n%swas\n%s", row.name, start, code, out, after, before)
			case !row.toB && !strings.Contains(stderr, "sub/"):
				t.Errorf("%s, start %d: the refusal does not name sub/: %s", row.name, start, stderr)
			}
		}
	}
}
