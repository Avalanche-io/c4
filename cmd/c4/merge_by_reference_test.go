package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// c4 merge of a description that carries folders by reference (their lines
// and C4 IDs, nothing listed under them, as `c4 cat ID` writes a stored
// description). Through 1.0.28 such a folder was taken for an empty one, so
// every file in it was missing from the result, exit 0. Now its listing is
// read from the store wherever the two sides' folders differ, or the merge
// is refused.

type byRefMerge struct {
	bin  string
	env  map[string]string
	work string
}

// newByRefMerge stores each tree and writes NAME.c4m, its whole
// description, and NAME-1.c4m, its one-level one.
func newByRefMerge(t *testing.T, trees map[string]map[string]string) *byRefMerge {
	t.Helper()
	f := &byRefMerge{bin: buildC4(t), env: storePassEnv(t), work: t.TempDir()}
	for name, files := range trees {
		root := filepath.Join(f.work, name)
		for p, text := range files {
			p = filepath.Join(root, filepath.FromSlash(p))
			if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(text), 0644); err != nil {
				t.Fatal(err)
			}
		}
		settleTree(t, root)
		whole := f.run(t, "id", "-s", root)
		f.write(t, name+".c4m", whole)
		var top []string
		for _, line := range strings.SplitAfter(whole, "\n") {
			if line != "" && !strings.HasPrefix(line, " ") {
				top = append(top, line)
			}
		}
		id, stderr, code := runC4Env(t, f.bin, f.env, strings.Join(top, ""), "-x")
		if code != 0 {
			t.Fatalf("c4 -x: exit %d\n%s", code, stderr)
		}
		one := f.run(t, "cat", strings.TrimSpace(id))
		if one == whole {
			t.Fatalf("%s: the one-level description is the whole one; the test would show nothing", name)
		}
		f.write(t, name+"-1.c4m", one)
	}
	return f
}

func (f *byRefMerge) write(t *testing.T, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(f.work, name), []byte(text), 0644); err != nil {
		t.Fatal(err)
	}
}

func (f *byRefMerge) path(name string) string { return filepath.Join(f.work, name) }

func (f *byRefMerge) run(t *testing.T, args ...string) string {
	t.Helper()
	stdout, stderr, code := runC4WithEnv(t, f.bin, f.env, args...)
	if code != 0 {
		t.Fatalf("c4 %s: exit %d\n%s", strings.Join(args, " "), code, stderr)
	}
	return stdout
}

// scanOf materialises a description into a new folder and scans it: what
// the description says, whatever form it is in.
func (f *byRefMerge) scanOf(t *testing.T, text string) string {
	t.Helper()
	dir := t.TempDir()
	f.write(t, "out.c4m", text)
	f.run(t, "patch", "-q", f.path("out.c4m"), dir+"/new/")
	return filesOnly(f.run(t, "id", dir+"/new"))
}

// filesOnly drops folder lines: a folder the merge changed has the time of
// each run.
func filesOnly(c4mText string) string {
	var out []string
	for _, line := range strings.Split(c4mText, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "d") {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

func TestMergeReadsTheFoldersCarriedByReference(t *testing.T) {
	f := newByRefMerge(t, map[string]map[string]string{
		"L": {"sub/a": "a", "sub/deep/x": "x", "same/s": "s", "onlyL/l": "l"},
		"R": {"sub/b": "b", "sub/deep/y": "y", "same/s": "s", "onlyR/r": "r"},
		"T": {"sub/c": "c", "sub/deep/z": "z"},
	})
	for _, inputs := range [][]string{{"L", "R"}, {"R", "L"}, {"L", "R", "T"}, {"T", "R", "L"}} {
		whole := make([]string, len(inputs))
		for i, n := range inputs {
			whole[i] = f.path(n + ".c4m")
		}
		want := f.scanOf(t, f.run(t, append([]string{"merge"}, whole...)...))
		// Every way of giving some of the inputs one level deep.
		for mask := 1; mask < 1<<uint(len(inputs)); mask++ {
			args, name := []string{"merge"}, []string{}
			for i, n := range inputs {
				if mask>>uint(i)&1 == 1 {
					n += "-1"
				}
				args, name = append(args, f.path(n+".c4m")), append(name, n)
			}
			t.Run(strings.Join(name, " "), func(t *testing.T) {
				if got := f.scanOf(t, f.run(t, args...)); got != want {
					t.Errorf("the merge describes\n%swant what the whole descriptions give\n%s", got, want)
				}
			})
		}
	}
}

// A folder both sides carry by one C4 ID is one folder: it stays one line,
// and nothing is read for it.
func TestMergeLeavesAFolderBothSidesCarryAlike(t *testing.T) {
	f := newByRefMerge(t, map[string]map[string]string{
		"L": {"same/s": "s", "l": "l"},
		"R": {"same/s": "s", "r": "r"},
	})
	f.env["C4_STORE"] = filepath.Join(f.work, "empty-store")
	if err := os.Mkdir(f.env["C4_STORE"], 0755); err != nil {
		t.Fatal(err)
	}
	out := f.run(t, "merge", f.path("L-1.c4m"), f.path("R-1.c4m"))
	if n := strings.Count(out, "\n"); n != 3 || !strings.Contains(out, " same/ c4") {
		t.Errorf("want l, r and the line same/:\n%s", out)
	}
}

// Three reasons a listing can't be had, told apart: it is not local, there
// is no store to hold it, or the store can't be read. Each stops merge and
// diff, exit 1, naming the folder and its C4 ID, nothing on stdout.
func TestMergeAndDiffSayWhyAListingCannotBeHad(t *testing.T) {
	f := newByRefMerge(t, map[string]map[string]string{"L": {"sub/a": "a"}, "R": {"sub/b": "b"}})
	one, err := os.ReadFile(f.path("R-1.c4m"))
	if err != nil {
		t.Fatal(err)
	}
	fields := strings.Fields(string(one))
	id := fields[len(fields)-1]
	const incomplete = "Error: a description given is not complete here: 1 folder listing is not local. Nothing was done.\n"

	empty := filepath.Join(f.work, "empty-store")
	if err := os.Mkdir(empty, 0755); err != nil {
		t.Fatal(err)
	}
	aFile := filepath.Join(f.work, "not-a-folder")
	if err := os.WriteFile(aFile, nil, 0644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, store, line, last string }{
		{"not local", empty, "sub/: listing not local: " + id + "\n", incomplete},
		{"no store", "", "sub/: listing not local (no store configured): " + id + "\n", incomplete},
		{"a store that can't be opened", aFile, "sub/: can't read its listing from the store: " + id + ": ", "Error: the store couldn't be read. Nothing was done.\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.env["C4_STORE"] = tc.store
			for _, args := range [][]string{{"merge", "L", "R-1"}, {"merge", "R-1", "L"}, {"diff", "L", "R-1"}, {"diff", "R-1", "L"}} {
				stdout, stderr, code := runC4WithEnv(t, f.bin, f.env, args[0], f.path(args[1]+".c4m"), f.path(args[2]+".c4m"))
				if code != 1 || stdout != "" || !strings.HasPrefix(stderr, tc.line) || !strings.HasSuffix(stderr, tc.last) {
					t.Errorf("c4 %v: exit %d, want 1, nothing on stdout, and\n%s%sgot stdout %q, stderr\n%s", args, code, tc.line, tc.last, stdout, stderr)
				}
			}
		})
	}
}

// Merging descriptions needs listings and never content: with every
// listing local and no file's bytes, it is what it is with both, and says
// nothing.
func TestMergeNeedsNoContent(t *testing.T) {
	f := newByRefMerge(t, map[string]map[string]string{"L": {"sub/a": "a"}, "R": {"sub/b": "b", "sub/deep/d": "d"}})
	want := filesOnly(f.run(t, "merge", f.path("L-1.c4m"), f.path("R-1.c4m")))
	from, to := f.env["C4_STORE"], filepath.Join(f.work, "listings-only")
	if err := os.Mkdir(to, 0755); err != nil {
		t.Fatal(err)
	}
	copied := 0
	err := filepath.Walk(from, func(p string, info os.FileInfo, err error) error {
		if err != nil || !info.Mode().IsRegular() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil || len(b) < 90 { // the files here are one byte; a listing's line holds a C4 ID
			return err
		}
		f.env["C4_STORE"] = to
		_, _, code := runC4Env(t, f.bin, f.env, string(b), "-s")
		if code == 0 {
			copied++
		}
		return nil
	})
	if err != nil || copied == 0 {
		t.Fatalf("copied %d listings: %v", copied, err)
	}
	stdout, stderr, code := runC4WithEnv(t, f.bin, f.env, "merge", f.path("L-1.c4m"), f.path("R-1.c4m"))
	if code != 0 || stderr != "" || filesOnly(stdout) != want {
		t.Errorf("exit %d, stderr %q, and\n%swant exit 0, silence, and\n%s", code, stderr, stdout, want)
	}
}
