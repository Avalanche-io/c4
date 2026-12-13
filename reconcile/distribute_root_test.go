//go:build !windows
// +build !windows

package reconcile

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Avalanche-io/c4/scan"
)

// Each folder target's root exists after Distribute, even for an empty
// source, as mkdir -p makes it. Through 1.0.26 an empty source made no
// folder target at all.

func drMust(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// An empty source gives every folder target an empty folder with the
// source root's mode and time, and the copy scans back to the source.
func TestDistributeEmptySourceMakesEachFolderTarget(t *testing.T) {
	src := t.TempDir()
	srcTime := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	drMust(t, os.Chmod(src, 0o750))
	drMust(t, os.Chtimes(src, srcTime, srcTime))

	base := t.TempDir()
	dsts := []string{filepath.Join(base, "one"), filepath.Join(base, "deeper", "two")}
	res, err := Distribute(src, ToDir(dsts[0]), ToDir(dsts[1]))
	drMust(t, err)
	srcScan, err := scan.Dir(src, scan.WithMode(scan.ModeFull))
	drMust(t, err)

	for i, dst := range dsts {
		if len(res.Targets[i].Errors) != 0 {
			t.Errorf("target %s: errors %v", dst, res.Targets[i].Errors)
		}
		fi, err := os.Stat(dst)
		if err != nil || !fi.IsDir() {
			t.Fatalf("folder target %s not made: %v", dst, err)
		}
		entries, _ := os.ReadDir(dst)
		if len(entries) != 0 {
			t.Errorf("%s holds %d entries; want none", dst, len(entries))
		}
		if fi.Mode().Perm() != 0o750 {
			t.Errorf("%s has mode %v; want the source root's 0750", dst, fi.Mode().Perm())
		}
		if !fi.ModTime().Equal(srcTime) {
			t.Errorf("%s has time %v; want the source root's %v", dst, fi.ModTime(), srcTime)
		}
		dstScan, err := scan.Dir(dst, scan.WithMode(scan.ModeFull))
		drMust(t, err)
		if dstScan.ComputeC4ID() != srcScan.ComputeC4ID() {
			t.Errorf("%s doesn't scan back to the source", dst)
		}
	}
}

// A folder target that already exists is left as it was: mkdir -p doesn't
// change an existing folder, and a target may be a mount point.
func TestDistributeLeavesAnExistingFolderTargetsRootAlone(t *testing.T) {
	src := t.TempDir()
	drMust(t, os.WriteFile(filepath.Join(src, "a.txt"), []byte("a\n"), 0o644))
	srcTime := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	drMust(t, os.Chtimes(src, srcTime, srcTime))

	dst := t.TempDir()
	dstTime := time.Date(2025, 6, 7, 8, 9, 10, 0, time.UTC)
	drMust(t, os.Chmod(dst, 0o711))

	res, err := Distribute(src, ToDir(dst))
	drMust(t, err)
	if len(res.Targets[0].Errors) != 0 {
		t.Fatalf("errors %v", res.Targets[0].Errors)
	}
	// The root's time moves when a file is written into it; set a known
	// time after the copy to check that Distribute itself sets none.
	drMust(t, os.Chtimes(dst, dstTime, dstTime))
	res, err = Distribute(t.TempDir(), ToDir(dst))
	drMust(t, err)
	fi, err := os.Stat(dst)
	drMust(t, err)
	if fi.Mode().Perm() != 0o711 {
		t.Errorf("existing root's mode became %v; want 0711 left as it was", fi.Mode().Perm())
	}
	if !fi.ModTime().Equal(dstTime) {
		t.Errorf("existing root's time became %v; want %v left as it was", fi.ModTime(), dstTime)
	}
}

// A root the copy makes for a source with contents takes the source root's
// mode and time too, set after its contents are written.
func TestDistributeNewRootTakesTheSourceRootsModeAndTime(t *testing.T) {
	src := t.TempDir()
	drMust(t, os.WriteFile(filepath.Join(src, "a.txt"), []byte("a\n"), 0o644))
	srcTime := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	drMust(t, os.Chmod(src, 0o755))
	drMust(t, os.Chtimes(src, srcTime, srcTime))

	dst := filepath.Join(t.TempDir(), "copy")
	_, err := Distribute(src, ToDir(dst))
	drMust(t, err)
	fi, err := os.Stat(dst)
	drMust(t, err)
	if fi.Mode().Perm() != 0o755 || !fi.ModTime().Equal(srcTime) {
		t.Errorf("new root: mode %v, time %v; want 0755 and %v", fi.Mode().Perm(), fi.ModTime(), srcTime)
	}
}
