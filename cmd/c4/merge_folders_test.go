package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// c4 merge writes the c4m of the union: every folder it changes states the
// size and C4 ID of what the result holds under it, as a scan of a real
// folder holding the union states them, and takes the time of the merge;
// a folder it doesn't change keeps its line byte for byte. Core's
// normaliser then finds nothing to correct. Through 1.0.26 a merged folder
// kept one input's line: with L holding sub/a.txt and R sub/b.txt, sub/
// had L's size (133) and C4 ID, and `c4 id` of the result said "size 133
// -> 266".

type mergeInput struct {
	files map[string]string // slash path -> content
	ts    time.Time
}

// mergeCase is inputs to merge, and the folders whose lines must come
// through unchanged (path -> which input's line).
type mergeCase struct {
	name      string
	inputs    []mergeInput
	unchanged map[string]int
}

var (
	mtA = time.Date(2021, 3, 4, 11, 6, 0, 0, time.UTC)
	mtB = time.Date(2021, 3, 4, 11, 7, 0, 0, time.UTC)
	mtC = time.Date(2021, 3, 4, 11, 8, 0, 0, time.UTC)
)

// writeMergeTree writes files under root, every file and folder dated ts.
func writeMergeTree(t *testing.T, root string, files map[string]string, ts func(rel string) time.Time) {
	t.Helper()
	var dirs []string
	for rel, body := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		at := ts(rel)
		os.Chtimes(p, at, at)
		for d := filepath.Dir(rel); d != "." && d != "/"; d = filepath.Dir(d) {
			dirs = append(dirs, filepath.ToSlash(d))
		}
	}
	sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) })
	for _, d := range dirs {
		at := ts(d + "/")
		os.Chtimes(filepath.Join(root, filepath.FromSlash(d)), at, at)
	}
	os.Chtimes(root, mtA, mtA)
}

// folderLine finds the line of the folder at path ("deep/x/") in c4m text.
func folderLine(c4mText, path string) string {
	parts := strings.Split(strings.TrimSuffix(path, "/"), "/")
	depth := len(parts) - 1
	name := parts[depth] + "/"
	var stack []string
	for _, l := range strings.Split(c4mText, "\n") {
		trim := strings.TrimLeft(l, " ")
		ind := (len(l) - len(trim)) / 2
		f := strings.Fields(trim)
		if len(f) < 5 {
			continue
		}
		if len(stack) > ind {
			stack = stack[:ind]
		}
		if strings.HasSuffix(f[3], "/") {
			if ind == depth && f[3] == name && strings.Join(stack, "") == strings.Join(parts[:depth], "/")+strings.Repeat("/", min(1, depth)) {
				return l
			}
			stack = append(stack, f[3])
		}
	}
	return ""
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// folderTimes is each folder's time in c4m text, by full path ("deep/x/").
func folderTimes(t *testing.T, c4mText string) map[string]time.Time {
	t.Helper()
	out := map[string]time.Time{}
	var stack []string
	for _, l := range strings.Split(c4mText, "\n") {
		trim := strings.TrimLeft(l, " ")
		ind := (len(l) - len(trim)) / 2
		f := strings.Fields(trim)
		if len(f) < 5 {
			continue
		}
		if len(stack) > ind {
			stack = stack[:ind]
		}
		if strings.HasSuffix(f[3], "/") {
			path := strings.Join(stack, "") + f[3]
			at, err := time.Parse(time.RFC3339, f[1])
			if err != nil {
				t.Fatalf("%s: time %q: %v", path, f[1], err)
			}
			out[path] = at
			stack = append(stack, f[3])
		}
	}
	return out
}

func TestMergeWritesTheC4mOfTheUnion(t *testing.T) {
	bin := buildC4(t)
	cases := []mergeCase{
		{name: "a flat add", inputs: []mergeInput{
			{map[string]string{"sub/a.txt": "a\n"}, mtA},
			{map[string]string{"sub/b.txt": "b\n"}, mtB},
		}},
		{name: "nested, with a folder alike in both and one in only one", inputs: []mergeInput{
			{map[string]string{"deep/x/a.txt": "a\n", "same/s.txt": "s\n", "onlyA/o.txt": "o\n"}, mtA},
			{map[string]string{"deep/x/b.txt": "b\n", "same/s.txt": "s\n"}, mtB},
		}, unchanged: map[string]int{"same/": 0, "onlyA/": 0}},
		{name: "three inputs", inputs: []mergeInput{
			{map[string]string{"sub/a.txt": "a\n"}, mtA},
			{map[string]string{"sub/b.txt": "b\n"}, mtB},
			{map[string]string{"sub/c.txt": "c\n", "top.txt": "t\n"}, mtC},
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			home := filepath.Join(dir, "home")
			os.MkdirAll(home, 0o755)
			env := map[string]string{"HOME": home, "USERPROFILE": home, "C4_STORE": ""}
			scan := func(root string) string {
				out, stderr, code := runC4Env(t, bin, env, "", "id", root)
				if code != 0 {
					t.Fatalf("c4 id %s: %d %s", root, code, stderr)
				}
				return out
			}
			// The union: every input's files, each with its own input's time.
			union := map[string]string{}
			fileTime := map[string]time.Time{}
			var args []string
			var inputText []string
			for i, in := range c.inputs {
				root := filepath.Join(dir, string(rune('A'+i)))
				ts := in.ts
				writeMergeTree(t, root, in.files, func(string) time.Time { return ts })
				text := scan(root)
				inputText = append(inputText, text)
				p := root + ".c4m"
				os.WriteFile(p, []byte(text), 0o644)
				args = append(args, p)
				for rel, body := range in.files {
					if _, ok := union[rel]; !ok {
						union[rel] = body
						fileTime[rel] = ts
					}
				}
			}
			unionRoot := filepath.Join(dir, "union")
			writeMergeTree(t, unionRoot, union, func(rel string) time.Time {
				if at, ok := fileTime[rel]; ok {
					return at
				}
				return mtA
			})

			before := time.Now().UTC().Truncate(time.Second)
			merged, stderr, code := runC4Env(t, bin, env, "", append([]string{"merge"}, args...)...)
			after := time.Now().UTC()
			if code != 0 {
				t.Fatalf("c4 merge: %d %s", code, stderr)
			}
			// A folder's time is part of its parent's C4 ID, so the real union
			// is dated as the merge dates its folders (the merge's time for
			// each it changed, the stated one for each it kept), and then a
			// scan of it must be the merge's output byte for byte.
			for path, at := range folderTimes(t, merged) {
				os.Chtimes(filepath.Join(unionRoot, filepath.FromSlash(path)), at, at)
			}
			if want := scan(unionRoot); merged != want {
				t.Errorf("the merge isn't the c4m of the union:\nmerge:\n%s\nscan of the union, its folders dated as the merge dates them:\n%s", merged, want)
			}

			// The normaliser changes nothing and says nothing.
			mPath := filepath.Join(dir, "M.c4m")
			os.WriteFile(mPath, []byte(merged), 0o644)
			norm, nerr, ncode := runC4Env(t, bin, env, "", "id", mPath)
			if ncode != 0 || norm != merged || nerr != "" {
				t.Errorf("c4 id M.c4m changes the merge's output (rc %d):\n%s", ncode, nerr)
			}

			// A folder the merge doesn't change keeps its line byte for byte;
			// every other folder takes the time of the merge.
			for path, from := range c.unchanged {
				want := folderLine(inputText[from], path)
				if got := folderLine(merged, path); want == "" || got != want {
					t.Errorf("%s: %q, want the input's line %q", path, got, want)
				}
			}
			for _, l := range strings.Split(merged, "\n") {
				f := strings.Fields(l)
				if len(f) < 5 || !strings.HasSuffix(f[3], "/") {
					continue
				}
				kept := false
				for path := range c.unchanged {
					if folderLine(merged, path) == l {
						kept = true
					}
				}
				if kept {
					continue
				}
				ts, err := time.Parse(time.RFC3339, f[1])
				if err != nil || ts.Before(before) || ts.After(after) {
					t.Errorf("a folder the merge changed (%s) has time %s, want the merge's (%s to %s)", f[3], f[1], before, after)
				}
			}
		})
	}
}

// The conflicts are unchanged: two different files of one name, and a file
// and a folder of one name, each exit 1 with nothing on stdout.
func TestMergeConflictsStillRefuse(t *testing.T) {
	bin := buildC4(t)
	for _, c := range []struct {
		name string
		a, b map[string]string
		path string
	}{
		{"two contents of one name", map[string]string{"a.txt": "one\n"}, map[string]string{"a.txt": "two\n"}, "a.txt"},
		{"a file and a folder of one name", map[string]string{"name": "f\n"}, map[string]string{"name/x": "x\n"}, "name"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			home := filepath.Join(dir, "home")
			os.MkdirAll(home, 0o755)
			env := map[string]string{"HOME": home, "USERPROFILE": home, "C4_STORE": ""}
			writeMergeTree(t, filepath.Join(dir, "A"), c.a, func(string) time.Time { return mtA })
			writeMergeTree(t, filepath.Join(dir, "B"), c.b, func(string) time.Time { return mtB })
			var paths []string
			for _, n := range []string{"A", "B"} {
				out, se, code := runC4Env(t, bin, env, "", "id", filepath.Join(dir, n))
				if code != 0 {
					t.Fatalf("c4 id: %d %s", code, se)
				}
				p := filepath.Join(dir, n+".c4m")
				os.WriteFile(p, []byte(out), 0o644)
				paths = append(paths, p)
			}
			stdout, stderr, code := runC4Env(t, bin, env, "", "merge", paths[0], paths[1])
			if code != 1 || stdout != "" || !strings.Contains(stderr, "conflict: "+c.path) {
				t.Errorf("exit %d, stdout %q, stderr %q; want 1, nothing, conflict: %s", code, stdout, stderr, c.path)
			}
		})
	}
}
