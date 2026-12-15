package reconcile

import (
	"io/ioutil"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Avalanche-io/c4/c4m"
)

// A name that changes kind is written: a regular file replaced by a folder
// of its name, and a folder by a file. Through 1.0.26 (and on the 1.0.27
// line before this change) Plan never planned the old entry's removal (it
// took x and x/ for one name), so the folder's mkdir met the file, or the
// file's create met the folder, and the run failed part way with rc 1.
// Now the old entry is cleared first: moves out of it, then removes at and
// under it, then its rmdir, before the mkdirs; a plan with no kind change
// is ordered as before.

var kindStamp = time.Date(2021, 3, 4, 5, 6, 0, 0, time.UTC)

// kindTree writes files (rel path -> bytes) under root/name, every file
// and folder at kindStamp, and returns the folder.
func kindTree(t *testing.T, root, name string, files map[string]string) string {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for rel, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := ioutil.WriteFile(p, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err == nil {
			os.Chtimes(p, kindStamp, kindStamp)
		}
		return nil
	})
	return dir
}

// kindApply plans target (a scan of the tree want) onto dst and applies it.
// The content sources are dst itself and want with the files named in
// onlyInDest removed first, so those bytes can come only from the
// destination: through a move, or from what staging kept.
func kindApply(t *testing.T, want, dst string, onlyInDest ...string) (*c4m.Manifest, *Result) {
	t.Helper()
	target := fileFolderScan(t, want)
	for _, rel := range onlyInDest {
		if err := os.Remove(filepath.Join(want, filepath.FromSlash(rel))); err != nil {
			t.Fatal(err)
		}
	}
	r := New(WithoutKeeping(), // the test replaces or removes files whose bytes it doesn't need
		WithSource(NewDirSource(fileFolderScan(t, dst), dst)),
		WithSource(NewDirSource(fileFolderScan(t, want), want)),
	)
	p, err := r.Plan(target, dst)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	res, err := r.Apply(p, dst)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	return target, res
}

// expectIs checks that a scan of dst is target exactly.
func expectIs(t *testing.T, dst string, target *c4m.Manifest, res *Result) {
	t.Helper()
	if len(res.Errors) != 0 {
		t.Errorf("Apply errors: %v", res.Errors)
	}
	want, err := c4m.Marshal(target)
	if err != nil {
		t.Fatal(err)
	}
	if got := scanned(t, dst); got != string(want) {
		t.Errorf("a scan of the destination is not the target:\n%s\nwant:\n%s", got, want)
	}
}

func TestKindChangeFileToFolder(t *testing.T) {
	root := t.TempDir()
	want := kindTree(t, root, "want", map[string]string{"keep": "keep\n", "x/y": "y\n"})
	dst := kindTree(t, root, "D", map[string]string{"keep": "keep\n", "x": "a file named x\n"})
	target, res := kindApply(t, want, dst)
	expectIs(t, dst, target, res)
}

func TestKindChangeFolderToFile(t *testing.T) {
	root := t.TempDir()
	want := kindTree(t, root, "want", map[string]string{"keep": "keep\n", "x": "a file named x\n"})
	dst := kindTree(t, root, "D", map[string]string{"keep": "keep\n", "x/y": "y\n", "x/sub/z": "z\n"})
	target, res := kindApply(t, want, dst)
	expectIs(t, dst, target, res)
}

// A kind change crossed with a rename, where staging and ordering meet.
func TestKindChangeCrossedWithARename(t *testing.T) {
	t.Run("x moves to y while x becomes a folder", func(t *testing.T) {
		root := t.TempDir()
		want := kindTree(t, root, "want", map[string]string{"keep": "keep\n", "y": "bytes of x\n", "x/z": "z\n"})
		dst := kindTree(t, root, "D", map[string]string{"keep": "keep\n", "x": "bytes of x\n"})
		target, res := kindApply(t, want, dst, "y")
		expectIs(t, dst, target, res)
	})
	t.Run("x/y moves to x while x becomes a file", func(t *testing.T) {
		root := t.TempDir()
		want := kindTree(t, root, "want", map[string]string{"keep": "keep\n", "x": "bytes of y\n"})
		dst := kindTree(t, root, "D", map[string]string{"keep": "keep\n", "x/y": "bytes of y\n"})
		target, res := kindApply(t, want, dst, "x")
		expectIs(t, dst, target, res)
	})
	t.Run("x/y moves to z while x becomes a file", func(t *testing.T) {
		root := t.TempDir()
		want := kindTree(t, root, "want", map[string]string{"keep": "keep\n", "x": "a new file x\n", "z": "bytes of y\n"})
		dst := kindTree(t, root, "D", map[string]string{"keep": "keep\n", "x/y": "bytes of y\n"})
		target, res := kindApply(t, want, dst, "z")
		expectIs(t, dst, target, res)
	})
}

// On a folder that folds names (APFS, NTFS), a kind change whose new name
// differs from the old only in case is refused or written exactly: never
// a silent overwrite, and never a stray of either spelling.
func TestKindChangeUnderAFoldedSpelling(t *testing.T) {
	probe := t.TempDir()
	if err := ioutil.WriteFile(filepath.Join(probe, "X"), nil, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(probe, "x")); err != nil {
		t.Skip("this filesystem doesn't fold case")
	}
	for _, tc := range []struct {
		name       string
		want, dest map[string]string
	}{
		{"file X becomes folder x/", map[string]string{"x/y": "y\n"}, map[string]string{"X": "a file named X\n"}},
		{"folder X/ becomes file x", map[string]string{"x": "a file named x\n"}, map[string]string{"X/y": "y\n"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			want := kindTree(t, root, "want", tc.want)
			dst := kindTree(t, root, "D", tc.dest)
			before := scanned(t, dst)
			target := fileFolderScan(t, want)
			r := New(WithoutKeeping(), WithSource(NewDirSource(target, want)), WithSource(NewDirSource(fileFolderScan(t, dst), dst)))
			p, err := r.Plan(target, dst)
			if err != nil {
				if after := scanned(t, dst); after != before {
					t.Errorf("refused, but the destination changed:\n%s\nwas:\n%s", after, before)
				}
				t.Logf("refused: %v", err)
				return
			}
			if len(p.Refused) > 0 {
				res, _ := r.Apply(p, dst)
				t.Logf("refused by the fold probe: %v (apply errors %v)", p.Refused, res.Errors)
				if after := scanned(t, dst); after != before {
					t.Errorf("refused, but the destination changed:\n%s\nwas:\n%s", after, before)
				}
				return
			}
			res, err := r.Apply(p, dst)
			if err != nil {
				t.Fatalf("Apply: %v", err)
			}
			expectIs(t, dst, target, res)
			if !t.Failed() {
				t.Logf("written exactly")
			}
		})
	}
}

// A plan with no kind change is ordered as before: every mkdir, then the
// moves, creates, symlinks, chmods, chtimes, removes and rmdirs, each kind
// in its own order. Shown on a renumber, a swap, and a mixed tree.
func TestPlanWithoutAKindChangeKeepsItsOrder(t *testing.T) {
	cases := []struct {
		name       string
		want, dest map[string]string
	}{
		{"renumber", map[string]string{"f.0002": "1\n", "f.0003": "2\n", "f.0004": "3\n"}, map[string]string{"f.0001": "1\n", "f.0002": "2\n", "f.0003": "3\n"}},
		{"swap", map[string]string{"a": "B\n", "b": "A\n"}, map[string]string{"a": "A\n", "b": "B\n"}},
		{"mixed", map[string]string{"keep": "k\n", "new/n": "n\n", "deep/a/b": "b\n", "moved": "m\n"}, map[string]string{"keep": "k\n", "old/o": "o\n", "gone": "g\n", "m": "m\n"}},
	}
	rank := map[Op]int{OpMkdir: 0, OpMove: 1, OpCreate: 2, OpSymlink: 3, OpChmod: 4, OpChtimes: 5, OpRemove: 6, OpRmdir: 7}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			want := kindTree(t, root, "want", tc.want)
			dst := kindTree(t, root, "D", tc.dest)
			target := fileFolderScan(t, want)
			p, err := New(WithSource(NewDirSource(target, want))).Plan(target, dst)
			if err != nil {
				t.Fatalf("Plan: %v", err)
			}
			for i := 1; i < len(p.Operations); i++ {
				a, b := p.Operations[i-1], p.Operations[i]
				if rank[a.Type] > rank[b.Type] {
					t.Fatalf("op %d (%v %s) comes after op %d (%v %s): the kinds are out of their order", i, b.Type, b.Path, i-1, a.Type, a.Path)
				}
				if a.Type != b.Type {
					continue
				}
				da, db := depthOf(a.Path), depthOf(b.Path)
				switch a.Type {
				case OpMkdir:
					if da > db || (da == db && a.Path > b.Path) {
						t.Errorf("mkdirs out of order: %s before %s", a.Path, b.Path)
					}
				case OpRemove, OpRmdir:
					if da < db || (da == db && a.Path > b.Path) {
						t.Errorf("%v out of order: %s before %s", a.Type, a.Path, b.Path)
					}
				default:
					if a.Path > b.Path {
						t.Errorf("%v out of order: %s before %s", a.Type, a.Path, b.Path)
					}
				}
			}
		})
	}
}

// On a folder that folds names, a target naming BOTH a file X and a folder
// x/ (or a folder X/ and a file x) in one folder, applied onto a
// destination holding the X it names, never clears that X: a kind-change
// clear applies only to a destination entry the target does not name
// under any spelling. The run changes nothing; a scan before equals a
// scan after. (Such a target can't be made on a folding disk, so it is
// built through the c4m API from two scans.)
func TestKindChangeNeverClearsAnEntryTheTargetNamesFolded(t *testing.T) {
	probe := t.TempDir()
	if err := ioutil.WriteFile(filepath.Join(probe, "X"), nil, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(probe, "x")); err != nil {
		t.Skip("this filesystem doesn't fold case")
	}
	for _, tc := range []struct {
		name          string
		first, second map[string]string // the two trees whose entries the target joins
		dest          map[string]string
	}{
		{"file X and folder x/, onto file X", map[string]string{"X": "a file named X\n"}, map[string]string{"x/y": "y\n"}, map[string]string{"X": "a file named X\n"}},
		{"folder X/ and file x, onto folder X/", map[string]string{"X/y": "y\n"}, map[string]string{"x": "a file named x\n"}, map[string]string{"X/y": "y\n"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			a := kindTree(t, root, "a", tc.first)
			b := kindTree(t, root, "b", tc.second)
			dst := kindTree(t, root, "D", tc.dest)
			target := fileFolderScan(t, a)
			for _, e := range fileFolderScan(t, b).Entries {
				c := *e
				target.AddEntry(&c)
			}
			before := scanned(t, dst)
			r := New(WithoutKeeping(), WithSource(NewDirSource(fileFolderScan(t, a), a)), WithSource(NewDirSource(fileFolderScan(t, b), b)))
			p, err := r.Plan(target, dst)
			if err != nil {
				t.Logf("refused: %v", err)
			} else {
				for _, op := range p.Operations {
					if (op.Type == OpRemove || op.Type == OpRmdir) && filepath.Base(op.Path) == "X" {
						t.Errorf("planned %v of %s, an entry the target names", op.Type, op.Path)
					}
				}
				res, err := r.Apply(p, dst)
				if err != nil {
					t.Fatalf("Apply: %v", err)
				}
				t.Logf("refused %v; apply errors %v", p.Refused, res.Errors)
			}
			if after := scanned(t, dst); after != before {
				t.Errorf("the destination changed:\n%s\nwas:\n%s", after, before)
			}
		})
	}
}
