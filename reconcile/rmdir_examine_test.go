package reconcile

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/c4m"
)

// A folder Apply is to remove is removed only when it is empty. One that
// is not empty is kept and skipped, by design, and one already gone has
// nothing to do. One that can't be examined (a folder above it is now a
// file, or it can't be read) is kept, and the error names it: nothing can
// say whether it is empty. Through 1.0.26 that case was counted as skipped
// with no error.

func rmdirOnce(t *testing.T, dir, path string) (*Result, error) {
	t.Helper()
	plan := &Plan{Operations: []Operation{{Type: OpRmdir, Path: path}}}
	return New().Apply(plan, dir)
}

func TestRmdirKeepsWhatItCannotExamineAndSaysSo(t *testing.T) {
	type want struct {
		removed, skipped int
		errNames         bool // an error naming the path
		gone             bool
	}
	cases := []struct {
		name string
		prep func(dir string) string
		want want
		skip func() string
	}{
		{"not empty: kept, skipped", func(d string) string {
			p := filepath.Join(d, "full")
			os.MkdirAll(p, 0o755)
			os.WriteFile(filepath.Join(p, "f"), []byte("f"), 0o644)
			return p
		}, want{0, 1, false, false}, nil},
		{"a folder above it is now a file: kept, an error naming it", func(d string) string {
			p := filepath.Join(d, "parent", "child")
			os.MkdirAll(p, 0o755)
			os.RemoveAll(filepath.Join(d, "parent"))
			os.WriteFile(filepath.Join(d, "parent"), []byte("now a file"), 0o644)
			return p
		}, want{0, 0, true, false}, func() string {
			if runtime.GOOS == "windows" {
				return "on Windows a path through a file reads as not found (as for a file removal)"
			}
			return ""
		}},
		{"unreadable: kept, an error naming it", func(d string) string {
			p := filepath.Join(d, "locked")
			os.MkdirAll(p, 0o755)
			os.WriteFile(filepath.Join(p, "f"), []byte("f"), 0o644)
			os.Chmod(p, 0)
			return p
		}, want{0, 0, true, false}, func() string {
			if runtime.GOOS == "windows" {
				return "Windows reads a folder whatever its mode bits"
			}
			if os.Geteuid() == 0 {
				return "root reads a folder whatever its mode bits"
			}
			return ""
		}},
		{"already gone: nothing to do, skipped", func(d string) string {
			return filepath.Join(d, "gone")
		}, want{0, 1, false, true}, nil},
		{"empty: removed", func(d string) string {
			p := filepath.Join(d, "empty")
			os.MkdirAll(p, 0o755)
			return p
		}, want{1, 0, false, true}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.skip != nil {
				if why := c.skip(); why != "" {
					t.Skip(why)
				}
			}
			dir := t.TempDir()
			p := c.prep(dir)
			defer os.Chmod(p, 0o755)
			res, err := rmdirOnce(t, dir, p)
			if err != nil {
				t.Fatal(err)
			}
			if res.Removed != c.want.removed || res.Skipped != c.want.skipped {
				t.Errorf("removed %d skipped %d, want %d and %d", res.Removed, res.Skipped, c.want.removed, c.want.skipped)
			}
			named := false
			for _, e := range res.Errors {
				named = named || strings.Contains(e.Error(), p)
			}
			if named != c.want.errNames {
				t.Errorf("errors %q; an error naming %s: %v, want %v", res.Errors, p, named, c.want.errNames)
			}
			if !c.want.errNames && len(res.Errors) != 0 {
				t.Errorf("errors %q, want none", res.Errors)
			}
			_, statErr := os.Lstat(p)
			if gone := os.IsNotExist(statErr); gone != c.want.gone && c.want.gone {
				t.Errorf("the path is still there")
			}
		})
	}
}

// A real plan: the destination holds a/b/ (empty) and the target names
// nothing, so Plan removes both folders. Before Apply, a/ is replaced by a
// file: removing a/b/ can't be examined, and that is an error naming it.
func TestARealPlanReportsAFolderItCouldNotExamine(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("on Windows a path through a file reads as not found (as for a file removal)")
	}
	dest := t.TempDir()
	os.MkdirAll(filepath.Join(dest, "a", "b"), 0o755)
	os.WriteFile(filepath.Join(dest, "keep.txt"), []byte("k\n"), 0o644)
	ts := time.Date(2021, 3, 4, 5, 6, 0, 0, time.UTC)
	os.Chtimes(filepath.Join(dest, "keep.txt"), ts, ts)
	target := c4m.NewManifest()
	target.AddEntry(&c4m.Entry{Name: "keep.txt", Mode: 0o644, Timestamp: ts, Size: 2, C4ID: c4.Identify(strings.NewReader("k\n"))})
	target.SortEntries()
	r := New()
	plan, err := r.Plan(target, dest)
	if err != nil {
		t.Fatal(err)
	}
	os.RemoveAll(filepath.Join(dest, "a"))
	os.WriteFile(filepath.Join(dest, "a"), []byte("now a file\n"), 0o644)
	res, err := r.Apply(plan, dest)
	if err != nil {
		t.Fatal(err)
	}
	named := false
	for _, e := range res.Errors {
		named = named || strings.Contains(e.Error(), filepath.Join(dest, "a", "b"))
	}
	if !named {
		t.Errorf("Apply's errors %q do not name a/b, which could not be examined", res.Errors)
	}
}
