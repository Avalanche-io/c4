package reconcile

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/store"
)

// Apply opens a folder that lacks owner write for the work inside it and
// sets it back afterwards. A folder the same Apply removed has nothing to
// set back: it is skipped, not reported. On the 1.0.27 line before this
// change, never released, Apply reported "folder … left owner-writable: its
// mode … was not set back: … no such file or directory" for it, and `c4
// patch` exited 1 on a run that did everything it planned.

// removedOpenedScene: dest holds keep/ (read-only, the target adds a file
// in it) and sub/x.txt (the target doesn't name sub/, so both go).
func removedOpenedScene(t *testing.T) (dest string, target *c4m.Manifest, src *store.RAM) {
	t.Helper()
	dest = t.TempDir()
	at := time.Date(2021, 3, 4, 5, 6, 0, 0, time.UTC)
	os.MkdirAll(filepath.Join(dest, "keep"), 0o755)
	os.MkdirAll(filepath.Join(dest, "sub"), 0o755)
	os.WriteFile(filepath.Join(dest, "sub", "x.txt"), []byte("x\n"), 0o644)
	src = store.NewRAM()
	body := "new in keep\n"
	id, err := src.Put(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	target = c4m.NewManifest()
	target.AddEntry(&c4m.Entry{Name: "keep/", Mode: os.ModeDir | 0o555, Timestamp: at, Size: -1})
	target.AddEntry(&c4m.Entry{Name: "new.txt", Mode: 0o644, Timestamp: at, Size: int64(len(body)), C4ID: id, Depth: 1})
	target.SortEntries()
	return dest, target, src
}

func checkRemovedOpened(t *testing.T, dest string, res *Result, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Errors) != 0 {
		t.Errorf("errors %q, want none: the folder removed has nothing to set back", res.Errors)
	}
	if res.Removed != 2 {
		t.Errorf("removed %d, want 2 (sub/x.txt and sub/)", res.Removed)
	}
	if _, err := os.Lstat(filepath.Join(dest, "sub")); err == nil {
		t.Errorf("sub/ is still there")
	}
	if b, err := os.ReadFile(filepath.Join(dest, "keep", "new.txt")); err != nil || string(b) != "new in keep\n" {
		t.Errorf("keep/new.txt = %q (%v)", b, err)
	}
	// The folder opened and kept is set back to its recorded mode.
	if info, err := os.Stat(filepath.Join(dest, "keep")); err != nil || info.Mode().Perm() != 0o555 {
		t.Errorf("keep/ is %v (%v), want its recorded 0555", info.Mode().Perm(), err)
	}
	os.Chmod(filepath.Join(dest, "keep"), 0o755)
}

// A read-only folder the plan removes: no error, everything done.
func TestApplyDoesNotSetBackAFolderItRemoved(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a folder's mode bits don't limit writing into it on Windows")
	}
	dest, target, src := removedOpenedScene(t)
	os.Chmod(filepath.Join(dest, "sub"), 0o555)
	os.Chmod(filepath.Join(dest, "keep"), 0o555)
	r := New(WithSource(src), WithoutKeeping())
	plan, err := r.Plan(target, dest)
	if err != nil {
		t.Fatal(err)
	}
	res, err := r.Apply(plan, dest)
	checkRemovedOpened(t, dest, res, err)
}

// The probe's case: the folder made unreadable (0000) after the plan,
// before Apply. Apply opens it, removes it, and reports nothing for it.
func TestApplyDoesNotSetBackAFolderMadeUnreadableAndRemoved(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a folder's mode bits don't limit writing into it on Windows")
	}
	dest, target, src := removedOpenedScene(t)
	os.Chmod(filepath.Join(dest, "keep"), 0o555)
	r := New(WithSource(src), WithoutKeeping())
	plan, err := r.Plan(target, dest)
	if err != nil {
		t.Fatal(err)
	}
	os.Chmod(filepath.Join(dest, "sub"), 0)
	defer os.Chmod(filepath.Join(dest, "sub"), 0o755)
	res, err := r.Apply(plan, dest)
	checkRemovedOpened(t, dest, res, err)
}
