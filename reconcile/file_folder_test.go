package reconcile

import (
	"io/ioutil"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/scan"
)

// A filesystem folder can't hold a file x and a folder x/ at once, so Plan
// refuses a target that names both in one folder, before anything changes.
// Such a target arises from a patch made for another state (a diff adding
// x/ put after a state holding file x). Through 1.0.26 Plan planned the
// folder over the file: the run failed with "mkdir …/x: not a directory",
// and the folder's mode and time were set on the existing file
// (-rw-r--r-- became -rwxr-xr-x). The description is left as it is; a
// destination that can't hold it refuses it, as a name the folder folds
// onto another is refused.

func fileFolderScan(t *testing.T, dir string) *c4m.Manifest {
	t.Helper()
	m, err := scan.NewGenerator().GenerateFromPath(dir)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func fileFolderWrite(t *testing.T, root string, files map[string]string) {
	t.Helper()
	stamp := time.Date(2021, 3, 4, 5, 6, 0, 0, time.UTC)
	for rel, body := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := ioutil.WriteFile(p, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(p, stamp, stamp)
	}
	for _, d := range []string{"t0", "t1", "D", "Dd", "Dd/x"} {
		os.Chtimes(filepath.Join(root, d), stamp, stamp)
	}
}

// fileFolderCase makes t0 = {o, x (file)}, t1 = {o, x/ = {y}}, D a copy of
// t0 and Dd a copy of t1, and returns t1's scan and a target naming file x
// and folder x/ side by side: t0's scan with t1's x/ and y added, through
// the c4m API.
func fileFolderCase(t *testing.T) (root string, t1, both *c4m.Manifest) {
	t.Helper()
	root = t.TempDir()
	fileFolderWrite(t, root, map[string]string{
		"t0/o": "o\n", "t0/x": "xfile\n",
		"t1/o": "o\n", "t1/x/y": "y\n",
		"D/o": "o\n", "D/x": "xfile\n",
		"Dd/o": "o\n", "Dd/x/y": "y\n",
	})
	both = fileFolderScan(t, filepath.Join(root, "t0"))
	t1 = fileFolderScan(t, filepath.Join(root, "t1"))
	for _, e := range t1.Entries {
		if e.Name == "x/" || e.Depth > 0 {
			c := *e
			both.AddEntry(&c)
		}
	}
	return root, t1, both
}

// scanned is a destination as a scan sees it, with each entry's mode, for
// comparing before and after a run.
func scanned(t *testing.T, dir string) string {
	t.Helper()
	b, err := c4m.Marshal(fileFolderScan(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestPlanRefusesAFileAndAFolderOfOneName(t *testing.T) {
	root, t1, both := fileFolderCase(t)
	for _, dest := range []string{"D", "Dd"} {
		t.Run("onto "+dest, func(t *testing.T) {
			dst := filepath.Join(root, dest)
			before := scanned(t, dst)
			r := New(WithSource(NewDirSource(t1, filepath.Join(root, "t1"))))
			p, err := r.Plan(both, dst)
			if err == nil {
				t.Fatalf("Plan: no error, %d operations, for a target naming file x and folder x/ in one folder", len(p.Operations))
			}
			for _, want := range []string{"x", "x/", "both"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("Plan error %q does not name %q", err, want)
				}
			}
			if after := scanned(t, dst); after != before {
				t.Errorf("the destination changed in a refused plan:\nbefore:\n%s\nafter:\n%s", before, after)
			}
		})
	}
}

// A replace of a file by a folder of its name, or of a folder by a file,
// is written, and the result is the target exactly: no mode or time
// of one kind is carried onto the other. Through 1.0.26 the replace failed
// part way, and the folder's mkdir met the file, was counted as skipped,
// and the folder's mode and time were set on the file (-rw-r--r-- became
// -rwxr-xr-x).

type statSeen struct {
	mode  os.FileMode
	mtime time.Time
	isDir bool
}

func statOf(t *testing.T, p string) statSeen {
	t.Helper()
	info, err := os.Lstat(p)
	if err != nil {
		t.Fatal(err)
	}
	return statSeen{info.Mode(), info.ModTime(), info.IsDir()}
}

func TestReplacingAFileWithAFolderIsWrittenExactly(t *testing.T) {
	root, t1, _ := fileFolderCase(t)
	dst := filepath.Join(root, "D")
	x := filepath.Join(dst, "x")
	before := statOf(t, x)
	r := New(WithoutKeeping(), WithSource(NewDirSource(t1, filepath.Join(root, "t1"))))
	p, err := r.Plan(t1, dst)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	res, err := r.Apply(p, dst)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(res.Errors) != 0 {
		t.Fatalf("Apply errors: %v", res.Errors)
	}
	// Compared with the target tree's own x/, not a constant: on Windows a
	// folder reads back as drwxrwxrwx.
	if after, want := statOf(t, x), statOf(t, filepath.Join(root, "t1", "x")); !after.isDir || after.mode != want.mode || before.isDir {
		t.Errorf("x after the replace: %+v (was %+v), want the folder x/ with its recorded mode %v", after, before, want.mode)
	}
	if got, want := scanned(t, dst), scanned(t, filepath.Join(root, "t1")); got != want {
		t.Errorf("D after the replace:\n%s\nwant t1:\n%s", got, want)
	}
}

func TestReplacingAFolderWithAFileIsWrittenExactly(t *testing.T) {
	root, _, _ := fileFolderCase(t)
	t0 := fileFolderScan(t, filepath.Join(root, "t0"))
	dst := filepath.Join(root, "Dd")
	x := filepath.Join(dst, "x")
	// The folder's own mode and time differ from the file entry's, so
	// either being set on it would show.
	if err := os.Chmod(x, 0700); err != nil {
		t.Fatal(err)
	}
	old := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(x, old, old); err != nil {
		t.Fatal(err)
	}
	r := New(WithoutKeeping(), WithSource(NewDirSource(t0, filepath.Join(root, "t0"))))
	p, err := r.Plan(t0, dst)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	res, err := r.Apply(p, dst)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(res.Errors) != 0 {
		t.Fatalf("Apply errors: %v", res.Errors)
	}
	// Compared with the target tree's own x, not a constant: on Windows a
	// file reads back as -rw-rw-rw-.
	if after, want := statOf(t, x), statOf(t, filepath.Join(root, "t0", "x")); after.isDir || after.mode != want.mode {
		t.Errorf("x after the replace: %+v, want the file x with its recorded mode %v", after, want.mode)
	}
	if got, want := scanned(t, dst), scanned(t, filepath.Join(root, "t0")); got != want {
		t.Errorf("Dd after the replace:\n%s\nwant t0:\n%s", got, want)
	}
}

// The guard itself, for operations Plan doesn't make today but a later
// ordering change (making the replace work) or another planner could: a
// folder entry's chmod and chtimes on a path holding a file, and a file
// entry's on a path holding a folder, are errors naming the path, with
// nothing set. The entries are real scan entries.
func TestApplySetsNoModeOrTimeOfOneKindOnTheOther(t *testing.T) {
	root, t1, _ := fileFolderCase(t)
	t0 := fileFolderScan(t, filepath.Join(root, "t0"))
	entry := func(m *c4m.Manifest, name string) *c4m.Entry {
		for _, e := range m.Entries {
			if e.Name == name {
				return e
			}
		}
		t.Fatalf("no entry %s", name)
		return nil
	}
	folderX, fileX := entry(t1, "x/"), entry(t0, "x")
	onFile := filepath.Join(root, "D", "x") // a file
	onDir := filepath.Join(root, "Dd", "x") // a folder
	if err := os.Chmod(onDir, 0700); err != nil {
		t.Fatal(err)
	}
	beforeFile, beforeDir := statOf(t, onFile), statOf(t, onDir)
	for _, tc := range []struct {
		dest string
		ops  []Operation
	}{
		{"D", []Operation{{Type: OpChmod, Path: onFile, Entry: folderX}, {Type: OpChtimes, Path: onFile, Entry: folderX}}},
		{"Dd", []Operation{{Type: OpChmod, Path: onDir, Entry: fileX}, {Type: OpChtimes, Path: onDir, Entry: fileX}}},
	} {
		res, err := New().Apply(&Plan{Operations: tc.ops}, filepath.Join(root, tc.dest))
		if err != nil {
			t.Fatalf("Apply onto %s: %v", tc.dest, err)
		}
		if len(res.Errors) != len(tc.ops) {
			t.Errorf("onto %s: %d errors, want one per operation: %v", tc.dest, len(res.Errors), res.Errors)
		}
	}
	if after := statOf(t, onFile); after != beforeFile {
		t.Errorf("the file x changed: %+v, was %+v", after, beforeFile)
	}
	if after := statOf(t, onDir); after != beforeDir {
		t.Errorf("the folder x changed: %+v, was %+v", after, beforeDir)
	}
}
