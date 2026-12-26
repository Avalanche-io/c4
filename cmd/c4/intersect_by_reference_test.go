package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// c4 intersect, explain and log of a description that carries folders by
// reference (merge_by_reference_test.go says what that is). Through 1.0.28
// intersect took such a folder for an empty one, so what it holds was
// neither matched nor found, exit 0, and explain and log left it out of
// their counts.

func TestIntersectReadsTheFoldersCarriedByReference(t *testing.T) {
	f := newByRefMerge(t, map[string]map[string]string{
		"A": {"top": "t", "sub/a": "a", "sub/deep/x": "x", "same/s": "s", "onlyA/m": "moved"},
		"B": {"top": "t", "sub/a": "a", "sub/b": "b", "sub/deep/x": "x", "sub/deep/y": "y", "same/s": "s", "onlyB/m2": "moved"},
	})
	for _, verb := range []string{"id", "path"} {
		want := f.scanOf(t, f.run(t, "intersect", verb, f.path("A.c4m"), f.path("B.c4m")))
		if !strings.Contains(want, " x ") || strings.Contains(want, " y ") {
			t.Fatalf("intersect %s of the whole descriptions is not what this test is about:\n%s", verb, want)
		}
		for _, in := range [][2]string{{"A-1", "B"}, {"A", "B-1"}, {"A-1", "B-1"}} {
			t.Run(verb+" "+in[0]+" "+in[1], func(t *testing.T) {
				got := f.scanOf(t, f.run(t, "intersect", verb, f.path(in[0]+".c4m"), f.path(in[1]+".c4m")))
				if got != want {
					t.Errorf("gives\n%swant what the whole descriptions give\n%s", got, want)
				}
			})
		}
	}
}

func (f *byRefMerge) emptyStore(t *testing.T) {
	t.Helper()
	f.env["C4_STORE"] = filepath.Join(f.work, "empty-store")
	if err := os.MkdirAll(f.env["C4_STORE"], 0755); err != nil {
		t.Fatal(err)
	}
}

// Where the answer doesn't depend on what a folder holds, no listing is
// read: here the store has none.
func TestIntersectPathReadsNoListingItDoesNotNeed(t *testing.T) {
	f := newByRefMerge(t, map[string]map[string]string{
		"A": {"same/s": "s", "a": "a"},
		"B": {"same/s": "s", "b": "b", "other/o": "o"},
	})
	f.emptyStore(t)
	names, stderr, code := runC4Env(t, f.bin, f.env, "same/\n", "paths", "-")
	if code != 0 {
		t.Fatalf("c4 paths: exit %d\n%s", code, stderr)
	}
	f.write(t, "names.c4m", names)
	bLine := ""
	for _, line := range strings.SplitAfter(f.run(t, "cat", f.path("B-1.c4m")), "\n") {
		if strings.Contains(line, " same/ ") {
			bLine = line
		}
	}
	for _, tc := range []struct{ name, a, b, want string }{
		{"one folder, by reference on both sides", "A-1", "B-1", bLine},
		{"one folder, by reference in the second", "A", "B-1", bLine},
		{"one folder, by reference in the first", "A-1", "B", bLine + "  "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := f.run(t, "intersect", "path", f.path(tc.a+".c4m"), f.path(tc.b+".c4m"))
			if !strings.HasPrefix(got, tc.want) || strings.Contains(got, "other/") || (tc.b == "B-1") != (got == tc.want) {
				t.Errorf("got\n%swant the second argument's folder, as it states it:\n%s", got, tc.want)
			}
		})
	}
	// A folder named alone is kept as an empty folder, whatever it holds.
	if got := f.run(t, "intersect", "path", f.path("names.c4m"), f.path("B-1.c4m")); !strings.Contains(got, " 0 same/ ") || strings.Count(got, "\n") != 1 {
		t.Errorf("a folder named alone gives\n%swant one empty folder", got)
	}
}

func TestIntersectRefusesAListingItCannotRead(t *testing.T) {
	f := newByRefMerge(t, map[string]map[string]string{"A": {"sub/a": "a"}, "B": {"sub/a": "a", "sub/b": "b"}})
	f.emptyStore(t)
	for _, verb := range []string{"id", "path"} {
		for _, in := range [][2]string{{"A-1", "B"}, {"A", "B-1"}} {
			stdout, stderr, code := runC4WithEnv(t, f.bin, f.env, "intersect", verb, f.path(in[0]+".c4m"), f.path(in[1]+".c4m"))
			if code != 1 || stdout != "" || !strings.HasPrefix(stderr, "sub/: listing not local: c4") || !strings.Contains(stderr, " is not complete here: 1 folder listing is not local. Nothing was done.") {
				t.Errorf("intersect %s %v: exit %d, want 1, nothing on stdout, and sub/ named with its C4 ID:\nstdout %q\nstderr %s", verb, in, code, stdout, stderr)
			}
		}
	}
}

// explain diff compares what the whole descriptions hold. Through 1.0.28
// two trees that differed only inside a folder given as one line on both
// sides had "No differences".
func TestExplainDiffReadsTheFoldersGivenAsOneLine(t *testing.T) {
	f := newByRefMerge(t, map[string]map[string]string{
		"A": {"sub/a": "a", "same/s": "s", "onlyA/o": "o"},
		"B": {"sub/a": "a", "sub/new": "n", "same/s": "s", "onlyB/p": "p"},
	})
	body := func(out string) string { return out[strings.Index(out, "\n")+1:] } // the first line names the arguments
	counts := func(out string) string {
		line := strings.SplitN(out, "\n", 2)[0]
		return line[strings.Index(line, "("):strings.Index(line, ")")] + line[strings.LastIndex(line, "("):]
	}
	want := f.run(t, "explain", "diff", f.path("A.c4m"), f.path("B.c4m"))
	if !strings.Contains(want, "sub/new") || !strings.Contains(want, "2 files unchanged") {
		t.Fatalf("explain diff of the whole descriptions is not what this test is about:\n%s", want)
	}
	for _, in := range [][2]string{{"A-1", "B"}, {"A", "B-1"}, {"A-1", "B-1"}} {
		got := f.run(t, "explain", "diff", f.path(in[0]+".c4m"), f.path(in[1]+".c4m"))
		if body(got) != body(want) || counts(got) != counts(want) {
			t.Errorf("%v:\n%swant\n%s", in, got, want)
		}
	}
	f.emptyStore(t)
	stdout, stderr, code := runC4WithEnv(t, f.bin, f.env, "explain", "diff", f.path("A-1.c4m"), f.path("B-1.c4m"))
	if code != 1 || stdout != "" || !strings.HasPrefix(stderr, "sub/: listing not local: ") {
		t.Errorf("without sub/'s listings: exit %d, want 1 and sub/ named, as c4 diff does:\n%s%s", code, stdout, stderr)
	}
}

// What c4 says of a c4m in each state it can be in here. A c4m whose
// listings are all local is complete, whatever form it is written in and
// whether or not the files' bytes are here.
func TestWhatIsLocalIsSaidAlike(t *testing.T) {
	f := newByRefMerge(t, map[string]map[string]string{"T": {"top": "t", "sub/a": "a", "sub/deep/x": "x", "copy": "x"}})
	dst := filepath.Join(f.work, "new") + "/"
	name := f.path("T-1.c4m")
	whole := f.run(t, "cat", f.path("T.c4m"))
	idOf := func(entry string) string {
		for _, line := range strings.Split(whole, "\n") {
			if fs := strings.Fields(line); len(fs) == 5 && fs[3] == entry {
				return fs[4]
			}
		}
		t.Fatalf("no %s in\n%s", entry, whole)
		return ""
	}
	full := f.env["C4_STORE"]
	stores := map[string]string{"everything": full}
	for _, s := range []struct {
		name string
		ids  []string
	}{{"nothing", nil}, {"the listings", []string{idOf("sub/"), idOf("deep/")}}, {"some", []string{idOf("sub/"), idOf("a")}}} {
		dir := filepath.Join(f.work, "store of "+s.name)
		if err := os.Mkdir(dir, 0755); err != nil {
			t.Fatal(err)
		}
		stores[s.name] = dir
		for _, id := range s.ids {
			f.env["C4_STORE"] = full
			object := f.run(t, "cat", id)
			f.env["C4_STORE"] = dir
			if _, stderr, code := runC4Env(t, f.bin, f.env, object, "-s"); code != 0 {
				t.Fatalf("c4 -s: exit %d\n%s", code, stderr)
			}
		}
	}
	const notComplete = "Error: this description is not complete here: 1 folder listing is not local. Nothing was done.\n"
	for _, tc := range []struct {
		store, state, log, patch string // patch: its stderr, "" when it goes through
	}{
		{"everything", " is complete here: 4 files in 2 folders. All content is local.\n", "4 files, 2 dirs\n", ""},
		{"the listings", " is complete here: 4 files in 2 folders. The content of 4 files is not local.\n", "4 files, 2 dirs\n",
			"copy (and 1 more path): content not local: " + idOf("x") + "\n" +
				"sub/a: content not local: " + idOf("a") + "\n" +
				"top: content not local: " + idOf("top") + "\n" +
				"Error: this description is complete here, but the content of 4 files is not local. Nothing was changed.\n"},
		{"some", " is not complete here: 1 of 2 folder listings is not local. 3 files listed so far; the content of 2 is not local.\n",
			"3 files, 2 dirs (not counting what 1 folder listing, not local, would add)\n",
			"sub/deep/: listing not local: " + idOf("deep/") + "\n" + notComplete},
		{"nothing", " is not complete here: 1 of 1 folder listing is not local. 2 files listed so far; the content of 2 is not local.\n",
			"2 files, 1 dirs (not counting what 1 folder listing, not local, would add)\n",
			"sub/: listing not local: " + idOf("sub/") + "\n" + notComplete},
	} {
		t.Run(tc.store, func(t *testing.T) {
			f.env["C4_STORE"] = stores[tc.store]
			if out := f.run(t, "explain", "id", name); !strings.HasPrefix(out, "T-1.c4m"+tc.state) {
				t.Errorf("explain id begins\n%swant T-1.c4m%s", out, tc.state)
			}
			if out := f.run(t, "log", name); !strings.HasSuffix(out, tc.log) {
				t.Errorf("log says\n%swant %s", out, tc.log)
			}
			out, _, code := runC4WithEnv(t, f.bin, f.env, "explain", "patch", name, dst)
			stops := strings.Contains(tc.patch, "not complete")
			if !strings.HasPrefix(out, name+tc.state) || (code == 1) != stops {
				t.Errorf("explain patch: exit %d, and begins\n%swant %s%s", code, out, name, tc.state)
			}
			if !stops && (!strings.Contains(out, "4 files to create") || !strings.Contains(out, "Store: "+stores[tc.store]+"\n")) {
				t.Errorf("explain patch should count 4 files and name the store in use:\n%s", out)
			}
			_, stderr, code := runC4WithEnv(t, f.bin, f.env, "patch", "--dry-run", name, dst)
			if (code == 0) != (tc.patch == "") || tc.patch != "" && stderr != tc.patch {
				t.Errorf("patch: exit %d and\n%swant\n%s", code, stderr, tc.patch)
			}
		})
	}
}
