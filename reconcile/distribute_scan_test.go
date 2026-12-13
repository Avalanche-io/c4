//go:build !windows
// +build !windows

package reconcile

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/scan"
	"github.com/Avalanche-io/c4/store"
)

// Distribute takes its tree from the scanner. Through 1.0.26 it walked the
// source itself and left out, without a word, links, named pipes, files it
// couldn't open and folders it couldn't list.

func dsMust(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func dsTree(t *testing.T) string {
	t.Helper()
	src := t.TempDir()
	dsMust(t, os.MkdirAll(filepath.Join(src, "sub"), 0o755))
	dsMust(t, os.WriteFile(filepath.Join(src, "a.txt"), []byte("a\n"), 0o644))
	dsMust(t, os.WriteFile(filepath.Join(src, "sub", "b.txt"), []byte("b\n"), 0o644))
	return src
}

func dsStoreObjects(t *testing.T, dir string) int {
	t.Helper()
	n := 0
	filepath.Walk(dir, func(_ string, fi os.FileInfo, err error) error {
		if err == nil && fi.Mode().IsRegular() {
			n++
		}
		return nil
	})
	return n
}

// Links are carried into folder targets as the scan recorded them, and the
// copy scans back to the manifest Distribute returns, which is the source's
// scan.
func TestDistributeCarriesLinks_CopyScansBackToTheSource(t *testing.T) {
	src := dsTree(t)
	dsMust(t, os.Symlink("a.txt", filepath.Join(src, "link")))
	dsMust(t, os.Symlink("sub", filepath.Join(src, "dirlink")))

	dst := filepath.Join(t.TempDir(), "copy")
	storeDir := t.TempDir()
	s, err := store.NewTreeStore(storeDir)
	dsMust(t, err)
	res, err := Distribute(src, ToDir(dst), ToStore(s))
	dsMust(t, err)
	for _, tr := range res.Targets {
		if len(tr.Errors) != 0 {
			t.Errorf("target %s: errors %v; want none", tr.Target, tr.Errors)
		}
	}

	for name, want := range map[string]string{"link": "a.txt", "dirlink": "sub"} {
		got, err := os.Readlink(filepath.Join(dst, name))
		if err != nil || got != want {
			t.Errorf("copy's %s: Readlink %q, %v; want a link to %q", name, got, err, want)
		}
	}

	srcScan, err := scan.Dir(src, scan.WithMode(scan.ModeFull))
	dsMust(t, err)
	if res.Manifest.ComputeC4ID() != srcScan.ComputeC4ID() {
		t.Errorf("the returned manifest is not the source's scan")
	}
	dstScan, err := scan.Dir(dst, scan.WithMode(scan.ModeFull))
	dsMust(t, err)
	if dstScan.ComputeC4ID() != srcScan.ComputeC4ID() {
		var a, b strings.Builder
		c4m.NewEncoder(&a).Encode(srcScan)
		c4m.NewEncoder(&b).Encode(dstScan)
		t.Errorf("the copy doesn't scan back to the source:\nsource:\n%s\ncopy:\n%s", a.String(), b.String())
	}
}

// What the scan couldn't take refuses the whole copy before any target is
// touched: an unreadable file, a named pipe, and a folder it can't list.
func TestDistributeRefusesWhatTheScanCouldNotTake(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads past file modes")
	}
	for name, c := range map[string]struct {
		setup func(src string)
		want  string
	}{
		"unreadable file": {func(src string) {
			dsMust(t, os.WriteFile(filepath.Join(src, "u.txt"), []byte("u\n"), 0o644))
			dsMust(t, os.Chmod(filepath.Join(src, "u.txt"), 0))
		}, "1 entry couldn't be read: u.txt; no target was touched"},
		"named pipe": {func(src string) {
			dsMust(t, syscall.Mkfifo(filepath.Join(src, "fifo"), 0o644))
		}, "1 entry couldn't be read: fifo; no target was touched"},
		"unlistable folder": {func(src string) {
			dsMust(t, os.MkdirAll(filepath.Join(src, "locked"), 0o755))
			dsMust(t, os.WriteFile(filepath.Join(src, "locked", "s.txt"), []byte("s\n"), 0o644))
			dsMust(t, os.Chmod(filepath.Join(src, "locked"), 0))
		}, "locked"},
	} {
		t.Run(name, func(t *testing.T) {
			src := dsTree(t)
			c.setup(src)
			t.Cleanup(func() {
				os.Chmod(filepath.Join(src, "locked"), 0o755)
				os.Chmod(filepath.Join(src, "u.txt"), 0o644)
			})
			dst := filepath.Join(t.TempDir(), "copy")
			storeDir := t.TempDir()
			s, err := store.NewTreeStore(storeDir)
			dsMust(t, err)
			// Under a deadline: a named pipe that got past the refusal would
			// block the copy forever (opening it waits for a writer).
			type outcome struct {
				res *DistributeResult
				err error
			}
			done := make(chan outcome, 1)
			go func() {
				// A panic here would end the whole test binary with no
				// named failure; report it as the outcome instead.
				defer func() {
					if r := recover(); r != nil {
						done <- outcome{nil, fmt.Errorf("Distribute panicked: %v", r)}
					}
				}()
				res, err := Distribute(src, ToDir(dst), ToStore(s))
				done <- outcome{res, err}
			}()
			var res *DistributeResult
			select {
			case o := <-done:
				res, err = o.res, o.err
			case <-time.After(30 * time.Second):
				t.Fatalf("Distribute didn't return within 30s; want it refused before reading anything")
			}
			if err == nil {
				t.Fatalf("Distribute succeeded (result %+v); want it refused", res.Targets)
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Errorf("error %q lacks %q", err, c.want)
			}
			if _, statErr := os.Stat(dst); !os.IsNotExist(statErr) {
				t.Errorf("the folder target was made (stat: %v)", statErr)
			}
			if n := dsStoreObjects(t, storeDir); n != 0 {
				t.Errorf("the store holds %d objects; want none", n)
			}
		})
	}
}

// A file whose bytes don't hash to the scan's C4 ID (it changed after the
// scan) is written to no target and is an error in every target.
func TestDistributeFileChangedAfterTheScanIsKeptByNoTarget(t *testing.T) {
	src := dsTree(t)
	path := filepath.Join(src, "a.txt")
	m, err := scan.Dir(src, scan.WithMode(scan.ModeFull))
	dsMust(t, err)
	var entry *c4m.Entry
	for p, e := range c4m.EntryPaths(m.Entries) {
		if p == "a.txt" {
			entry = e
		}
	}
	if entry == nil {
		t.Fatal("the scan lacks a.txt")
	}
	dsMust(t, os.WriteFile(path, []byte("changed\n"), 0o644))

	dst := filepath.Join(t.TempDir(), "copy")
	storeDir := t.TempDir()
	s, err := store.NewTreeStore(storeDir)
	dsMust(t, err)
	targets := []Target{ToDir(dst), ToStore(s)}
	results := make([]TargetResult, len(targets))
	failAll := func(err error) {
		for i := range results {
			results[i].Errors = append(results[i].Errors, err)
		}
	}
	fanOut(path, "a.txt", entry, []int{0}, []int{1}, targets, results, failAll)

	for _, tr := range results {
		if len(tr.Errors) != 1 || !strings.Contains(tr.Errors[0].Error(), "a.txt: couldn't be stored as scanned") {
			t.Errorf("target %d errors %v; want one naming a.txt as not stored as scanned", tr.Created, tr.Errors)
		}
		if tr.Created != 0 {
			t.Errorf("created %d; want 0", tr.Created)
		}
	}
	if _, err := os.Stat(filepath.Join(dst, "a.txt")); !os.IsNotExist(err) {
		t.Errorf("the folder target holds a.txt (stat: %v)", err)
	}
	if n := dsStoreObjects(t, storeDir); n != 0 {
		t.Errorf("the store holds %d objects; want none", n)
	}
}
