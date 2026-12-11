package main

import (
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Avalanche-io/c4/c4m"
)

// A folded range's ID list through the expansion `c4 cat -r`, `c4 patch -r`,
// `c4 patch FILE DIR` and reconcile.Plan share (internal/listings.Expand).
// A list the input holds
// inline is never dropped ("it is an error to drop the frame IDs in any
// context", the maintainer, 2026-11-13); a list held by reference, as a
// folder's stored listing holds its ranges, is inlined from the store, as
// the folder's listing is ("Everything that you would expect of the
// creation and retention of that subdirectory c4m file you would also
// expect of the frame id list", the same day); and a list in neither place
// leaves the range one folded line ("no list, no expansion"). Every input is
// a scan, `c4 cat` output, or the c4m package.

// framesTree writes plates/f.001.exr to f.003.exr under root with settled
// times, and returns root.
func framesTree(t *testing.T, root string) string {
	t.Helper()
	dir := filepath.Join(root, "plates")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i, body := range []string{"frame 1\n", "frame 2\n", "frame 3\n"} {
		p := filepath.Join(dir, "f.00"+string(rune('1'+i))+".exr")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)
	filepath.Walk(root, func(p string, _ os.FileInfo, err error) error {
		if err == nil {
			os.Chtimes(p, at, at)
		}
		return nil
	})
	return root
}

// withoutLists is text with its inline range lists removed, through the
// c4m package: the same entries, each range carried without its list.
func withoutLists(t *testing.T, text string) string {
	t.Helper()
	m := mustUnmarshal(t, text)
	m.RangeData = nil
	out, err := c4m.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// copyStoreWithout copies the store at src to dst, leaving out the object
// whose name is id.
func copyStoreWithout(t *testing.T, src, dst, id string) {
	t.Helper()
	filepath.Walk(src, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(src, p)
		to := filepath.Join(dst, rel)
		if fi.IsDir() {
			return os.MkdirAll(to, 0o755)
		}
		if fi.Name() == id {
			return nil
		}
		in, err := os.Open(p)
		if err != nil {
			t.Fatal(err)
		}
		defer in.Close()
		out, err := os.Create(to)
		if err != nil {
			t.Fatal(err)
		}
		defer out.Close()
		_, err = io.Copy(out, in)
		return err
	})
}

// (a) A list the input holds inline stays with its range, whether or not
// any store has it. Through 1.0.26 the expansion returned a new manifest
// without it: `c4 cat -r` of an -S scan, stored or not, wrote the range
// without its list, and where no store held the list its frame IDs were
// lost.
func TestExpandKeepsAnInlineRangeList(t *testing.T) {
	bin := buildC4(t)
	root := t.TempDir()
	home := filepath.Join(root, "home")
	os.MkdirAll(home, 0o755)
	tree := framesTree(t, filepath.Join(root, "tree"))

	t.Run("an -S scan no store holds", func(t *testing.T) {
		empty := map[string]string{"HOME": home, "C4_STORE": filepath.Join(root, "empty-store")}
		scan, stderr, code := runC4WithEnv(t, bin, empty, "id", "-S", tree)
		if code != 0 {
			t.Fatalf("c4 id -S: exit %d\n%s", code, stderr)
		}
		in := filepath.Join(root, "s.c4m")
		os.WriteFile(in, []byte(scan), 0o644)
		out, stderr, code := runC4WithEnv(t, bin, empty, "cat", "-r", in)
		if code != 0 || out != scan {
			t.Errorf("c4 cat -r: exit %d, stderr %q; want the scan back, its list included:\ngot:\n%s\nwant:\n%s", code, stderr, out, scan)
		}

		// Through c4 patch: a store with the frames' bytes and no list, so
		// the list can come only from the description.
		frames := map[string]string{"HOME": home, "C4_STORE": filepath.Join(root, "frames-store")}
		filepath.Walk(tree, func(p string, fi os.FileInfo, err error) error {
			if err == nil && fi.Mode().IsRegular() {
				runC4WithEnv(t, bin, frames, "id", "-s", p)
			}
			return nil
		})
		dest := filepath.Join(root, "built")
		if _, stderr, code := runC4WithEnv(t, bin, frames, "patch", in, dest+"/"); code != 0 {
			t.Fatalf("c4 patch: exit %d\n%s", code, stderr)
		}
		if b, _ := os.ReadFile(filepath.Join(dest, "plates", "f.002.exr")); string(b) != "frame 2\n" {
			t.Errorf("plates/f.002.exr is %q", b)
		}
	})

	t.Run("cat -r of a stored -S scan is the scan", func(t *testing.T) {
		env := map[string]string{"HOME": home, "C4_STORE": filepath.Join(root, "store")}
		scan, stderr, code := runC4WithEnv(t, bin, env, "id", "-S", "-s", tree)
		if code != 0 {
			t.Fatalf("c4 id -S -s: exit %d\n%s", code, stderr)
		}
		out, stderr2, code := runC4WithEnv(t, bin, env, "cat", "-r", storedID(t, stderr))
		if code != 0 || out != scan {
			t.Errorf("c4 cat -r <root>: exit %d, stderr %q:\ngot:\n%s\nwant (the scan):\n%s", code, stderr2, out, scan)
		}
	})
}

// (b) A folder's stored listing holds its ranges by reference: the range
// line, with the list stored apart under the range's C4 ID. Expanding the
// folder inlines that list from the store, as the folder's own listing is
// inlined. Where neither the input nor the store holds it, the range stays
// one folded line: nothing refused, nothing made up.
func TestExpandInlinesAStoredRangeList(t *testing.T) {
	bin := buildC4(t)
	root := t.TempDir()
	home := filepath.Join(root, "home")
	os.MkdirAll(home, 0o755)
	store := filepath.Join(root, "store")
	env := map[string]string{"HOME": home, "C4_STORE": store}
	tree := framesTree(t, filepath.Join(root, "tree"))
	scan, stderr, code := runC4WithEnv(t, bin, env, "id", "-S", "-s", tree)
	if code != 0 {
		t.Fatalf("c4 id -S -s: exit %d\n%s", code, stderr)
	}
	in := filepath.Join(root, "byref.c4m")
	os.WriteFile(in, []byte(dropBelow(t, scan, "plates/")), 0o644)

	t.Run("the list in the store", func(t *testing.T) {
		out, stderr, code := runC4WithEnv(t, bin, env, "cat", "-r", in)
		if code != 0 || out != scan {
			t.Errorf("c4 cat -r: exit %d, stderr %q:\ngot:\n%s\nwant (the scan):\n%s", code, stderr, out, scan)
		}
	})

	t.Run("the list nowhere", func(t *testing.T) {
		var rangeID string
		for _, e := range mustUnmarshal(t, scan).Entries {
			if e.IsSequence {
				rangeID = e.C4ID.String()
			}
		}
		if rangeID == "" {
			t.Fatalf("fixture: no folded range:\n%s", scan)
		}
		noList := filepath.Join(root, "store-without-list")
		copyStoreWithout(t, store, noList, rangeID)
		env2 := map[string]string{"HOME": home, "C4_STORE": noList}
		if _, _, code := runC4WithEnv(t, bin, env2, "cat", rangeID); code == 0 {
			t.Fatalf("fixture: the list is still in the store copy")
		}
		out, stderr, code := runC4WithEnv(t, bin, env2, "cat", "-r", in)
		if want := withoutLists(t, scan); code != 0 || out != want {
			t.Errorf("c4 cat -r: exit %d, stderr %q; want plates/ expanded and its range one folded line:\ngot:\n%s\nwant:\n%s", code, stderr, out, want)
		}
	})
}
