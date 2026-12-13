package main

import (
	"bytes"
	"fmt"
	"io/ioutil"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/c4m"
)

// c4 id -S folds numbered frames only among the files of one folder.
// Through 1.0.26 frames with the same prefix, suffix and padding were
// pooled across every folder of the tree: with frame.0001-0004.exr in four
// folders, both comp/ folders listed nothing and s020/plates/bg/ held three
// range lines of one name; with f.0001-0003 in part1/ and f.0004-0006 in
// part2/, part1/ held f.[0001-0006].exr and part2/ nothing (measured on the
// installed 1.0.26 and on this line before the fix). c4 patch of such a
// scan could not rebuild the tree.

var siblingTrees = map[string][]string{
	// The headline case: one shot layout, the same frame names everywhere.
	"shots": {
		"shots/s010/comp/frame.0001.exr", "shots/s010/comp/frame.0002.exr", "shots/s010/comp/frame.0003.exr", "shots/s010/comp/frame.0004.exr",
		"shots/s010/plates/bg/frame.0001.exr", "shots/s010/plates/bg/frame.0002.exr", "shots/s010/plates/bg/frame.0003.exr", "shots/s010/plates/bg/frame.0004.exr",
		"shots/s020/comp/frame.0001.exr", "shots/s020/comp/frame.0002.exr", "shots/s020/comp/frame.0003.exr", "shots/s020/comp/frame.0004.exr",
		"shots/s020/plates/bg/frame.0001.exr", "shots/s020/plates/bg/frame.0002.exr", "shots/s020/plates/bg/frame.0003.exr", "shots/s020/plates/bg/frame.0004.exr",
	},
	// A run split across two sibling folders, short of a range in one.
	"two": {"a/f.0001.exr", "a/f.0002.exr", "b/f.0003.exr"},
	// A render split into parts.
	"split": {
		"part1/f.0001.exr", "part1/f.0002.exr", "part1/f.0003.exr",
		"part2/f.0004.exr", "part2/f.0005.exr", "part2/f.0006.exr",
	},
	// A continuation in a subfolder of the first part.
	"continuation": {
		"seq/f.0001.exr", "seq/f.0002.exr", "seq/f.0003.exr",
		"seq/sub/f.0004.exr", "seq/sub/f.0005.exr", "seq/sub/f.0006.exr",
	},
	// Three levels down, in two branches.
	"deep": {
		"x/y/z/f.0001.exr", "x/y/z/f.0002.exr", "x/y/z/f.0003.exr",
		"x/w/v/f.0004.exr", "x/w/v/f.0005.exr", "x/w/v/f.0006.exr",
	},
	// Sibling shots numbered alike, each with its own pictures: through
	// 1.0.26 both ranges carried the second folder's frame C4 IDs.
	"samenumbers": {
		"s010/f.0001.exr", "s010/f.0002.exr", "s010/f.0003.exr",
		"s020/f.0001.exr", "s020/f.0002.exr", "s020/f.0003.exr",
	},
	// Controls, which scan the same before and after: sibling shots
	// numbered alike with the same pictures, and no numbered files.
	"samecontent": {
		"s010/f.0001.exr", "s010/f.0002.exr", "s010/f.0003.exr",
		"s020/f.0001.exr", "s020/f.0002.exr", "s020/f.0003.exr",
	},
	"noframes": {"docs/readme.txt", "docs/notes.txt", "src/main.go"},
}

// sameContent names the trees whose files hold their base name, so the
// same name in two folders is the same content; every other file holds its
// own path.
var sameContent = map[string]bool{"samecontent": true}

// buildSiblingTree writes files (content: the file's own path, or with
// byName its base name) under root,
// every file and folder timed 2026-01-02T03:04:00Z, folders last.
func buildSiblingTree(t *testing.T, root string, files []string, byName bool) {
	t.Helper()
	stamp := time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)
	dirs := map[string]bool{}
	for _, f := range files {
		p := filepath.Join(root, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		content := f
		if byName {
			content = filepath.Base(p)
		}
		if err := ioutil.WriteFile(p, []byte(content+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, stamp, stamp); err != nil {
			t.Fatal(err)
		}
		for d := filepath.Dir(p); d != root; d = filepath.Dir(d) {
			dirs[d] = true
		}
	}
	var ds []string
	for d := range dirs {
		ds = append(ds, d)
	}
	sort.Slice(ds, func(i, j int) bool { return len(ds[i]) > len(ds[j]) })
	for _, d := range ds {
		if err := os.Chtimes(d, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
}

func siblingNames() []string {
	var names []string
	for k := range siblingTrees {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}

// Every folder of the -S scan lists exactly what a -S scan of that folder
// alone lists, and no name twice. The folder scanned alone can't pool
// frames from elsewhere, so it is the reference.
func TestScanFoldsFramesOnlyAmongSiblings(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX modes")
	}
	bin := buildC4(t)
	env := map[string]string{"C4_STORE": filepath.Join(t.TempDir(), "store")}
	for _, name := range siblingNames() {
		t.Run(name, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), name)
			buildSiblingTree(t, root, siblingTrees[name], sameContent[name])
			out, stderr, code := runC4WithEnv(t, bin, env, "id", "-S", root+"/")
			if code != 0 {
				t.Fatalf("c4 id -S: exit %d: %s", code, stderr)
			}
			m, err := c4m.Unmarshal([]byte(out))
			if err != nil {
				t.Fatal(err)
			}
			paths := entryPathList(m.Entries)
			for i, e := range m.Entries {
				seen := map[string]bool{}
				for _, c := range m.Children(e) {
					if seen[c.Name] {
						t.Errorf("%s lists %s twice", paths[i], c.Name)
					}
					seen[c.Name] = true
				}
				if !e.IsDir() {
					continue
				}
				alone, stderr, code := runC4WithEnv(t, bin, env, "id", "-S", filepath.Join(root, filepath.FromSlash(paths[i])))
				if code != 0 {
					t.Fatalf("c4 id -S %s: exit %d: %s", paths[i], code, stderr)
				}
				a, err := c4m.Unmarshal([]byte(alone))
				if err != nil {
					t.Fatal(err)
				}
				listing := c4m.NewManifest()
				for _, c := range m.Children(e) {
					cp := *c
					cp.Depth = 0
					listing.AddEntry(&cp)
				}
				var got, want bytes.Buffer
				c4m.NewEncoder(&got).Encode(listing)
				one := c4m.NewManifest()
				for _, c := range a.Entries {
					if c.Depth == 0 {
						cp := *c
						one.AddEntry(&cp)
					}
				}
				c4m.NewEncoder(&want).Encode(one)
				if got.String() != want.String() {
					t.Errorf("%s lists:\n%s\nscanned alone it holds:\n%s", paths[i], got.String(), want.String())
				}
				if e.C4ID != a.ComputeC4ID() {
					t.Errorf("%s: C4 ID %s, scanned alone %s", paths[i], e.C4ID, a.ComputeC4ID())
				}
			}
		})
	}
}

// The -S scan stored, materialised into an empty folder and scanned again
// is the same c4m, and the folder holds the source's files byte for byte;
// -S with and without -s writes the same c4m, exit 0.
func TestScanWithFoldsRoundTrips(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX modes")
	}
	bin := buildC4(t)
	for _, name := range siblingNames() {
		t.Run(name, func(t *testing.T) {
			tmp := t.TempDir()
			env := map[string]string{"C4_STORE": filepath.Join(tmp, "store")}
			root := filepath.Join(tmp, "src")
			buildSiblingTree(t, root, siblingTrees[name], sameContent[name])
			plain, stderr, code := runC4WithEnv(t, bin, env, "id", "-S", root+"/")
			if code != 0 {
				t.Fatalf("c4 id -S: exit %d: %s", code, stderr)
			}
			stored, stderr, code := runC4WithEnv(t, bin, env, "id", "-S", "-s", root+"/")
			if code != 0 {
				t.Fatalf("c4 id -S -s: exit %d: %s", code, stderr)
			}
			if stored != plain {
				t.Errorf("c4 id -S -s wrote:\n%s\nc4 id -S wrote:\n%s", stored, plain)
			}
			desc := filepath.Join(tmp, "scan.c4m")
			if err := ioutil.WriteFile(desc, []byte(stored), 0o644); err != nil {
				t.Fatal(err)
			}
			dest := filepath.Join(tmp, "dest")
			if _, stderr, code := runC4WithEnv(t, bin, env, "patch", desc, dest+"/"); code != 0 {
				t.Fatalf("c4 patch: exit %d: %s", code, stderr)
			}
			again, stderr, code := runC4WithEnv(t, bin, env, "id", "-S", dest+"/")
			if code != 0 {
				t.Fatalf("c4 id -S of the result: exit %d: %s", code, stderr)
			}
			if again != stored {
				t.Errorf("rescan:\n%s\nwant the scan:\n%s", again, stored)
			}
			if got, want := treeFiles(t, dest), treeFiles(t, root); got != want {
				t.Errorf("materialised files:\n%s\nsource files:\n%s", got, want)
			}
		})
	}
}

// treeFiles lists every file under root with its content, one per line.
func treeFiles(t *testing.T, root string) string {
	t.Helper()
	var lines []string
	err := filepath.Walk(root, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if fi.IsDir() {
			return nil
		}
		b, err := ioutil.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		lines = append(lines, filepath.ToSlash(rel)+": "+strings.TrimSpace(string(b)))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

// entryPathList gives each entry's full path, in order (duplicates kept).
func entryPathList(entries []*c4m.Entry) []string {
	var stack, out []string
	for _, e := range entries {
		for len(stack) > e.Depth {
			stack = stack[:len(stack)-1]
		}
		p := strings.Join(stack, "") + e.Name
		out = append(out, p)
		if e.IsDir() {
			stack = append(stack, e.Name)
		}
	}
	return out
}

// c4m.DetectSequences of the scan without -S lists, in every folder, the
// files and ranges a -S scan of that folder alone lists, with the same
// lines, and its subfolders by name: a fold of a c4m pools frames only
// among siblings too. (A subfolder's own line is the next commit's.)
func TestLibraryFoldGroupsFramesOnlyAmongSiblings(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX modes")
	}
	bin := buildC4(t)
	env := map[string]string{"C4_STORE": filepath.Join(t.TempDir(), "store")}
	// listing gives a folder's children: a file's or range's whole line, a
	// folder's name.
	listing := func(children []*c4m.Entry) string {
		var lines []string
		for _, c := range children {
			if c.IsDir() {
				lines = append(lines, c.Name)
				continue
			}
			cp := *c
			cp.Depth = 0
			lines = append(lines, cp.Canonical())
		}
		return strings.Join(lines, "\n")
	}
	for _, name := range siblingNames() {
		t.Run(name, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), name)
			buildSiblingTree(t, root, siblingTrees[name], sameContent[name])
			unfolded, stderr, code := runC4WithEnv(t, bin, env, "id", root+"/")
			if code != 0 {
				t.Fatalf("c4 id: exit %d: %s", code, stderr)
			}
			u, err := c4m.Unmarshal([]byte(unfolded))
			if err != nil {
				t.Fatal(err)
			}
			f := c4m.DetectSequences(u)
			paths := entryPathList(f.Entries)
			folders := map[string][]*c4m.Entry{"": nil}
			for i, e := range f.Entries {
				if e.Depth == 0 {
					folders[""] = append(folders[""], e)
				}
				if e.IsDir() {
					folders[paths[i]] = f.Children(e)
				}
			}
			for dir, children := range folders {
				alone, stderr, code := runC4WithEnv(t, bin, env, "id", "-S", filepath.Join(root, filepath.FromSlash(dir))+"/")
				if code != 0 {
					t.Fatalf("c4 id -S %s: exit %d: %s", dir, code, stderr)
				}
				a, err := c4m.Unmarshal([]byte(alone))
				if err != nil {
					t.Fatal(err)
				}
				var top []*c4m.Entry
				for _, e := range a.Entries {
					if e.Depth == 0 {
						top = append(top, e)
					}
				}
				if got, want := listing(children), listing(top); got != want {
					t.Errorf("the fold lists in %q:\n%s\nscanned alone it holds:\n%s", dir, got, want)
				}
			}
		})
	}
}

// c4m.DetectSequences of the scan without -S is the -S scan, byte for byte:
// every folder above a range is derived from the folded listing, with its
// own time, as the scanner derives it.
func TestLibraryFoldOfSiblingTreesIsTheScan(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX modes")
	}
	bin := buildC4(t)
	env := map[string]string{"C4_STORE": filepath.Join(t.TempDir(), "store")}
	for _, name := range siblingNames() {
		t.Run(name, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), name)
			buildSiblingTree(t, root, siblingTrees[name], sameContent[name])
			unfolded, stderr, code := runC4WithEnv(t, bin, env, "id", root+"/")
			if code != 0 {
				t.Fatalf("c4 id: exit %d: %s", code, stderr)
			}
			scanned, stderr, code := runC4WithEnv(t, bin, env, "id", "-S", root+"/")
			if code != 0 {
				t.Fatalf("c4 id -S: exit %d: %s", code, stderr)
			}
			u, err := c4m.Unmarshal([]byte(unfolded))
			if err != nil {
				t.Fatal(err)
			}
			var got bytes.Buffer
			if err := c4m.NewEncoder(&got).Encode(c4m.DetectSequences(u)); err != nil {
				t.Fatal(err)
			}
			if got.String() != scanned {
				t.Errorf("the fold:\n%s\nthe -S scan:\n%s", got.String(), scanned)
			}
		})
	}
}

// rangeFrames gives the paths, under folder, of the frames a range line
// names ("f.[0001-0003].exr": f.0001.exr to f.0003.exr).
func rangeFrames(t *testing.T, folder, name string) []string {
	t.Helper()
	open, close := strings.Index(name, "["), strings.Index(name, "]")
	dash := strings.Index(name, "-")
	if open < 0 || close < open || dash < open || dash > close {
		t.Fatalf("range name %q", name)
	}
	first, last := name[open+1:dash], name[dash+1:close]
	var start, end int
	if _, err := fmt.Sscanf(first, "%d", &start); err != nil {
		t.Fatal(err)
	}
	if _, err := fmt.Sscanf(last, "%d", &end); err != nil {
		t.Fatal(err)
	}
	var out []string
	for n := start; n <= end; n++ {
		out = append(out, filepath.Join(folder, fmt.Sprintf("%s%0*d%s", name[:open], len(first), n, name[close+1:])))
	}
	return out
}

// Every range line of a -S scan carries the C4 ID of its own folder's
// frames, read from disk; two range lines carry one C4 ID only when their
// frames are byte for byte the same; and in the shot tree each of the four
// frame folders holds exactly one range, four different C4 IDs. Through
// 1.0.26 the two shots' ranges both carried the second shot's C4 ID.
func TestScanGivesEachRangeItsOwnFolderFrames(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX modes")
	}
	bin := buildC4(t)
	env := map[string]string{"C4_STORE": filepath.Join(t.TempDir(), "store")}
	for _, name := range siblingNames() {
		t.Run(name, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), name)
			buildSiblingTree(t, root, siblingTrees[name], sameContent[name])
			out, stderr, code := runC4WithEnv(t, bin, env, "id", "-S", root+"/")
			if code != 0 {
				t.Fatalf("c4 id -S: exit %d: %s", code, stderr)
			}
			m, err := c4m.Unmarshal([]byte(out))
			if err != nil {
				t.Fatal(err)
			}
			paths := entryPathList(m.Entries)
			byID := map[c4.ID]string{} // a range's C4 ID -> its frames' bytes
			perFolder := map[string][]c4.ID{}
			for i, e := range m.Entries {
				if !e.IsSequence {
					continue
				}
				folder := strings.TrimSuffix(paths[i], e.Name)
				var ids strings.Builder
				var data []byte
				for _, p := range rangeFrames(t, filepath.Join(root, filepath.FromSlash(folder)), e.Name) {
					b, err := ioutil.ReadFile(p)
					if err != nil {
						t.Fatalf("%s names %s, which isn't there: %v", paths[i], p, err)
					}
					ids.WriteString(c4.Identify(bytes.NewReader(b)).String())
					data = append(append(data, b...), 0)
				}
				if want := c4.Identify(strings.NewReader(ids.String())); e.C4ID != want {
					t.Errorf("%s: C4 ID %s, but its folder's frames give %s", paths[i], e.C4ID, want)
				}
				if prev, ok := byID[e.C4ID]; ok && prev != string(data) {
					t.Errorf("%s: C4 ID %s is another range's, whose frames differ", paths[i], e.C4ID)
				}
				byID[e.C4ID] = string(data)
				perFolder[folder] = append(perFolder[folder], e.C4ID)
			}
			if name != "shots" {
				return
			}
			seen := map[c4.ID]string{}
			for _, f := range []string{"shots/s010/comp/", "shots/s010/plates/bg/", "shots/s020/comp/", "shots/s020/plates/bg/"} {
				if len(perFolder[f]) != 1 {
					t.Errorf("%s holds %d ranges, want 1", f, len(perFolder[f]))
					continue
				}
				id := perFolder[f][0]
				if other, ok := seen[id]; ok {
					t.Errorf("%s and %s carry one range C4 ID", other, f)
				}
				seen[id] = f
			}
		})
	}
}
