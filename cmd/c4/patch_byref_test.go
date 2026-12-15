package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Avalanche-io/c4/c4m"
)

// `c4 patch FILE DIR` builds a folder carried by reference (its line with
// its C4 ID, no children listed) from its listing, fetched from the store
// by that ID, at any depth: the folder is built full, and the rescan is the
// description. A listing no store holds is refused, naming the folder and
// its C4 ID, before anything is written. Through 1.0.26 such a folder was
// built empty, exit 0, while the printed changeset still stated it full.
// Every input is a scan, `c4 cat` output, or the c4m package.

// byrefFixture writes a settled tree, top/{a.txt, mid/{m.txt, deep/d.txt}}
// and other/o.txt, scans it with `c4 id -s` (so the store holds every
// listing), and returns the tree's path and the scan's text.
func byrefFixture(t *testing.T, bin string, env map[string]string, root string) (string, string) {
	t.Helper()
	tree := filepath.Join(root, "fx")
	writeTree(t, tree, map[string]string{
		"top/a.txt": "top a\n", "top/mid/m.txt": "mid file\n",
		"top/mid/deep/d.txt": "deep\n", "other/o.txt": "other\n",
	})
	at := time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)
	filepath.Walk(tree, func(p string, _ os.FileInfo, err error) error {
		if err == nil {
			os.Chtimes(p, at, at)
		}
		return nil
	})
	full, stderr, code := runC4WithEnv(t, bin, env, "id", "-s", tree)
	if code != 0 {
		t.Fatalf("c4 id -s: exit %d\n%s", code, stderr)
	}
	return tree, full
}

// dropBelow returns text with every entry below the folder at path
// removed, through the c4m package, so the folder is carried by reference.
func dropBelow(t *testing.T, text, path string) string {
	t.Helper()
	m, err := c4m.Unmarshal([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	if c4m.EntryPaths(m.Entries)[path] == nil {
		t.Fatalf("no %s", path)
	}
	var kept []*c4m.Entry
	for _, e := range m.Entries {
		if p := m.EntryPath(e); strings.HasPrefix(p, path) && p != path {
			continue
		}
		kept = append(kept, e)
	}
	m.Entries = kept
	m.InvalidateIndex()
	// A dropped range's inline list goes with it: the folder carries its
	// contents only by its C4 ID.
	for id := range m.RangeData {
		found := false
		for _, e := range kept {
			if e.IsSequence && e.C4ID == id {
				found = true
			}
		}
		if !found {
			delete(m.RangeData, id)
		}
	}
	out, err := c4m.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func descOf(t *testing.T, text string) string {
	t.Helper()
	m, err := c4m.Unmarshal([]byte(text))
	if err != nil {
		t.Fatalf("decode: %v\n%s", err, text)
	}
	return m.ComputeC4ID().String()
}

// lines maps each entry's path to its canonical line.
func lines(t *testing.T, text string) map[string]string {
	t.Helper()
	m, err := c4m.Unmarshal([]byte(text))
	if err != nil {
		t.Fatalf("decode: %v\n%s", err, text)
	}
	out := map[string]string{}
	for p, e := range c4m.EntryPaths(m.Entries) {
		out[p] = e.Canonical()
	}
	return out
}

// snapshot is every path under root with its content (files) or a mark
// (folders), so a test can see that nothing was written.
func snapshot(t *testing.T, root string) string {
	t.Helper()
	var out []string
	filepath.Walk(root, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		if fi.IsDir() {
			out = append(out, rel+"/")
		} else {
			b, _ := os.ReadFile(p)
			out = append(out, rel+"="+string(b))
		}
		return nil
	})
	sort.Strings(out)
	return strings.Join(out, "\n")
}

func TestPatchBuildsAFolderCarriedByReference(t *testing.T) {
	bin := buildC4(t)
	root := t.TempDir()
	env := map[string]string{"HOME": filepath.Join(root, "home"), "C4_STORE": filepath.Join(root, "store")}
	os.MkdirAll(env["HOME"], 0o755)
	tree, full := byrefFixture(t, bin, env, root)
	fm, _ := c4m.Unmarshal([]byte(full))
	fp := c4m.EntryPaths(fm.Entries)
	topID := fp["top/"].C4ID.String()
	topCat, _, code := runC4WithEnv(t, bin, env, "cat", topID)
	if code != 0 {
		t.Fatalf("c4 cat top/: exit %d", code)
	}
	topScan, _, _ := runC4WithEnv(t, bin, env, "id", filepath.Join(tree, "top"))

	cases := []struct {
		name, input, want string
	}{
		// mid/ below the top level; its stored listing carries deep/ by
		// reference in turn.
		{"below the top level", dropBelow(t, full, "top/mid/"), full},
		// top/ at the top level: its listing carries mid/, whose listing
		// carries deep/.
		{"nested, from the top level", dropBelow(t, full, "top/"), full},
		// What `c4 cat <folder ID>` writes: mid/ by reference at depth 0.
		{"c4 cat of a folder", topCat, topScan},
	}
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if descOf(t, c.input) != descOf(t, c.want) {
				t.Fatalf("fixture: the input is not the same description as the full tree")
			}
			in := filepath.Join(root, "in-"+string(rune('a'+i))+".c4m")
			os.WriteFile(in, []byte(c.input), 0o644)
			dest := filepath.Join(root, "rt-"+string(rune('a'+i)))
			changeset, stderr, code := runC4WithEnv(t, bin, env, "patch", in, dest+"/")
			if code != 0 {
				t.Fatalf("c4 patch: exit %d\n%s", code, stderr)
			}
			rescan, _, _ := runC4WithEnv(t, bin, env, "id", dest)
			if descOf(t, rescan) != descOf(t, c.want) {
				t.Errorf("built tree is not the description:\nbuilt:\n%s\nwant:\n%s", rescan, c.want)
			}
			// The printed changeset states what was built: past its first
			// line (the empty destination's ID) every line is the built
			// tree's line for that path.
			cs := changeset[strings.Index(changeset, "\n")+1:]
			built := lines(t, rescan)
			for p, l := range lines(t, cs) {
				if built[p] != l {
					t.Errorf("the changeset states %s as %q; built: %q", p, l, built[p])
				}
			}
		})
	}

	// Over an existing target whose folder differs: it ends exactly as the
	// description says.
	t.Run("over an existing target", func(t *testing.T) {
		in := filepath.Join(root, "existing.c4m")
		os.WriteFile(in, []byte(dropBelow(t, full, "top/mid/")), 0o644)
		dest := filepath.Join(root, "existing")
		writeTree(t, dest, map[string]string{
			"top/a.txt": "top a\n", "top/mid/m.txt": "CHANGED\n", "top/mid/extra.txt": "extra\n", "other/o.txt": "other\n",
		})
		if _, stderr, code := runC4WithEnv(t, bin, env, "patch", in, dest+"/"); code != 0 {
			t.Fatalf("c4 patch: exit %d\n%s", code, stderr)
		}
		rescan, _, _ := runC4WithEnv(t, bin, env, "id", dest)
		if descOf(t, rescan) != descOf(t, full) {
			t.Errorf("the existing target is not the description:\n%s", rescan)
		}
		if b, _ := os.ReadFile(filepath.Join(dest, "top", "mid", "m.txt")); string(b) != "mid file\n" {
			t.Errorf("top/mid/m.txt is %q", b)
		}
	})
}

// A listing no store holds is missing content: `c4 patch` exits 1, names
// the folder and its C4 ID, and writes nothing.
func TestPatchRefusesAFolderWhoseListingIsMissing(t *testing.T) {
	bin := buildC4(t)
	root := t.TempDir()
	env := map[string]string{"HOME": filepath.Join(root, "home"), "C4_STORE": filepath.Join(root, "store")}
	os.MkdirAll(env["HOME"], 0o755)
	tree, full := byrefFixture(t, bin, env, root)
	midID := c4m.EntryPaths(mustUnmarshal(t, full).Entries)["top/mid/"].C4ID.String()

	// A second store holding every file's bytes and no listing: `c4 id -s`
	// of a single file stores only that file.
	env2 := map[string]string{"HOME": env["HOME"], "C4_STORE": filepath.Join(root, "files-only")}
	filepath.Walk(tree, func(p string, fi os.FileInfo, err error) error {
		if err == nil && fi.Mode().IsRegular() {
			if _, stderr, code := runC4WithEnv(t, bin, env2, "id", "-s", p); code != 0 {
				t.Fatalf("store %s: %s", p, stderr)
			}
		}
		return nil
	})
	in := filepath.Join(root, "byref.c4m")
	os.WriteFile(in, []byte(dropBelow(t, full, "top/mid/")), 0o644)

	for _, c := range []struct {
		name     string
		existing map[string]string
	}{
		{"into a new folder", nil},
		{"over an existing target", map[string]string{"top/mid/m.txt": "CHANGED\n", "keep.txt": "keep\n"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			dest := filepath.Join(root, "dest-"+strings.ReplaceAll(c.name, " ", "-"))
			if c.existing != nil {
				writeTree(t, dest, c.existing)
			}
			before := snapshot(t, dest)
			out, stderr, code := runC4WithEnv(t, bin, env2, "patch", in, dest+"/")
			if code == 0 {
				t.Errorf("c4 patch exits 0 without mid/'s listing\n%s", stderr)
			}
			if !strings.Contains(stderr, "top/mid/") || !strings.Contains(stderr, midID) {
				t.Errorf("stderr does not name top/mid/ and its C4 ID %s:\n%s", midID, stderr)
			}
			if out != "" {
				t.Errorf("a changeset was printed:\n%s", out)
			}
			if after := snapshot(t, dest); after != before {
				t.Errorf("the destination changed:\nbefore:\n%s\nafter:\n%s", before, after)
			}
		})
	}
}

func mustUnmarshal(t *testing.T, text string) *c4m.Manifest {
	t.Helper()
	m, err := c4m.Unmarshal([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// A listing is content, found wherever its C4 ID is: a folder the
// destination already holds, with the C4 ID derived from what the
// destination scan lists under it, is that folder and needs no change, so
// no store is needed for it. Its C4 ID is derived from the scanned
// children: every file is hashed, or under -c taken from the guide when its
// size and mtime match, and the folder's own line is never trusted.
func TestPatchFindsAFolderListingInTheDestination(t *testing.T) {
	bin := buildC4(t)
	root := t.TempDir()
	home := filepath.Join(root, "home")
	os.MkdirAll(home, 0o755)
	noStore := map[string]string{"HOME": home, "C4_STORE": ""}
	at := time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)
	settle := func(dir string) {
		filepath.Walk(dir, func(p string, _ os.FileInfo, err error) error {
			if err == nil {
				os.Chtimes(p, at, at)
			}
			return nil
		})
	}
	files := map[string]string{
		"top/a.txt": "top a\n", "top/mid/m.txt": "mid file\n",
		"top/mid/deep/d.txt": "deep\n", "other/o.txt": "other\n",
	}
	src := filepath.Join(root, "src")
	writeTree(t, src, files)
	settle(src)
	full, stderr, code := runC4WithEnv(t, bin, noStore, "id", src)
	if code != 0 {
		t.Fatalf("c4 id: exit %d\n%s", code, stderr)
	}
	fullPath := filepath.Join(root, "full.c4m")
	os.WriteFile(fullPath, []byte(full), 0o644)
	byref := filepath.Join(root, "byref.c4m")
	os.WriteFile(byref, []byte(dropBelow(t, full, "top/mid/")), 0o644)
	midID := c4m.EntryPaths(mustUnmarshal(t, full).Entries)["top/mid/"].C4ID.String()

	t.Run("the destination holds the folder", func(t *testing.T) {
		dest := filepath.Join(root, "same")
		writeTree(t, dest, files)
		settle(dest)
		before := snapshot(t, dest)
		if _, stderr, code := runC4WithEnv(t, bin, noStore, "patch", byref, dest+"/"); code != 0 {
			t.Fatalf("c4 patch: exit %d\n%s", code, stderr)
		}
		if after := snapshot(t, dest); after != before {
			t.Errorf("the destination changed:\nbefore:\n%s\nafter:\n%s", before, after)
		}
	})

	// Every file is hashed, so a folder whose bytes differ is not the one
	// described, whatever its sizes and times say; with no store it is
	// refused.
	t.Run("the destination's folder differs only in bytes", func(t *testing.T) {
		dest := filepath.Join(root, "bytes")
		writeTree(t, dest, files)
		os.WriteFile(filepath.Join(dest, "top", "mid", "m.txt"), []byte("MID FILE\n"), 0o644)
		settle(dest)
		before := snapshot(t, dest)
		_, stderr, code := runC4WithEnv(t, bin, noStore, "patch", byref, dest+"/")
		if code == 0 || !strings.Contains(stderr, midID) {
			t.Errorf("c4 patch: exit %d, want a refusal naming %s\n%s", code, midID, stderr)
		}
		if after := snapshot(t, dest); after != before {
			t.Errorf("the destination changed:\nbefore:\n%s\nafter:\n%s", before, after)
		}
	})

	// Under -c with a change elsewhere, the guided scan lists the files and
	// states no folder C4 ID; the folder's ID is derived from its children,
	// and it is found. The change elsewhere removes a file, which with no
	// store is done only under --no-store (since 1.0.28; through 1.0.27 it
	// was removed without it, kept nowhere).
	t.Run("under -c, a change elsewhere", func(t *testing.T) {
		dest := filepath.Join(root, "guided")
		writeTree(t, dest, files)
		os.WriteFile(filepath.Join(dest, "other", "extra.txt"), []byte("extra\n"), 0o644)
		settle(dest)
		if _, stderr, code := runC4WithEnv(t, bin, noStore, "patch", "--no-store", "-c", fullPath, byref, dest+"/"); code != 0 {
			t.Fatalf("c4 patch -c: exit %d\n%s", code, stderr)
		}
		if _, err := os.Stat(filepath.Join(dest, "other", "extra.txt")); err == nil {
			t.Errorf("other/extra.txt, which the description lacks, is still there")
		}
		if b, _ := os.ReadFile(filepath.Join(dest, "top", "mid", "m.txt")); string(b) != "mid file\n" {
			t.Errorf("top/mid/m.txt is %q", b)
		}
	})
}
