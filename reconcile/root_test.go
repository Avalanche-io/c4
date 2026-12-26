package reconcile

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/scan"
)

// The folder a run writes into exists afterwards, whatever the description
// holds. Through 1.0.28 an empty one made nothing, and said nothing.

var rootOld = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

// rootSource makes a source folder whose own mode and time are unlike a
// default's, so a destination that took them would show it.
func rootSource(t *testing.T, files ...string) (dir string, m *c4m.Manifest) {
	t.Helper()
	dir = t.TempDir()
	for _, f := range files {
		p := filepath.Join(dir, filepath.FromSlash(f))
		rootMust(t, os.MkdirAll(filepath.Dir(p), 0755))
		rootMust(t, os.WriteFile(p, []byte(f), 0644))
	}
	rootMust(t, os.Chmod(dir, 0700))
	rootMust(t, os.Chtimes(dir, rootOld, rootOld))
	return dir, rootScan(t, dir)
}

func rootMust(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func rootScan(t *testing.T, dir string) *c4m.Manifest {
	t.Helper()
	m, err := scan.Dir(dir, scan.WithMode(scan.ModeFull))
	rootMust(t, err)
	return m
}

func rootText(t *testing.T, m *c4m.Manifest) string {
	t.Helper()
	b, err := c4m.Marshal(m)
	rootMust(t, err)
	return string(b)
}

// Both routes, over an empty and a filled source, to a root spelled with
// and without a trailing slash and under a missing parent: the copy scans
// back to the source, and every new root is alike, made with the default
// mode and the time of the run, never the source folder's.
func TestTheDestinationFolderExistsAfterARun(t *testing.T) {
	plain := filepath.Join(t.TempDir(), "plain")
	rootMust(t, os.Mkdir(plain, 0755))
	def, err := os.Stat(plain)
	rootMust(t, err)

	apply := func(t *testing.T, src string, m *c4m.Manifest, dst string) {
		r := New(WithSource(NewDirSource(m, src)))
		plan, err := r.Plan(m, dst)
		rootMust(t, err)
		res, err := r.Apply(plan, dst)
		rootMust(t, err)
		if len(res.Errors) > 0 {
			t.Fatalf("errors: %v", res.Errors)
		}
	}
	distribute := func(t *testing.T, src string, _ *c4m.Manifest, dst string) {
		res, err := Distribute(src, ToDir(dst), ToDir(filepath.Join(t.TempDir(), "second")))
		rootMust(t, err)
		for _, tr := range res.Targets {
			if len(tr.Errors) > 0 {
				t.Fatalf("errors: %v", tr.Errors)
			}
		}
	}
	routes := map[string]func(*testing.T, string, *c4m.Manifest, string){"Apply": apply, "Distribute": distribute}
	sources := map[string][]string{"empty": nil, "filled": {"a.txt", "sub/b.txt"}}
	for route, run := range routes {
		for kind, files := range sources {
			for _, spelling := range []string{"new", "new/", "missing/parent/new/"} {
				t.Run(route+" "+kind+" "+spelling, func(t *testing.T) {
					src, m := rootSource(t, files...)
					// Joined by hand: filepath.Join would clean the slash away.
					dst := t.TempDir() + "/" + spelling
					before := time.Now().Add(-2 * time.Second)
					run(t, src, m, dst)
					fi, err := os.Stat(dst)
					if err != nil || !fi.IsDir() {
						t.Fatalf("no destination folder: %v", err)
					}
					if fi.Mode() != def.Mode() {
						t.Errorf("mode %v; want the default, %v", fi.Mode(), def.Mode())
					}
					if fi.ModTime().Before(before) {
						t.Errorf("time %v; want the time of the run", fi.ModTime())
					}
					if got, want := rootText(t, rootScan(t, dst)), rootText(t, m); got != want {
						t.Errorf("the copy scans as\n%swant\n%s", got, want)
					}
				})
			}
		}
	}
}

// A destination that already exists keeps its own mode and time.
func TestAnExistingDestinationFolderIsLeftAlone(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("folder modes aren't recorded on Windows")
	}
	src, m := rootSource(t)
	dst := t.TempDir()
	rootMust(t, os.Chmod(dst, 0711))
	rootMust(t, os.Chtimes(dst, rootOld, rootOld))
	r := New()
	plan, err := r.Plan(m, dst)
	rootMust(t, err)
	_, err = r.Apply(plan, dst)
	rootMust(t, err)
	_, err = Distribute(src, ToDir(dst))
	rootMust(t, err)
	fi, err := os.Stat(dst)
	rootMust(t, err)
	if fi.Mode().Perm() != 0711 || !fi.ModTime().Equal(rootOld) {
		t.Errorf("mode %v, time %v; want 0711 and %v kept", fi.Mode().Perm(), fi.ModTime(), rootOld)
	}
}

// A dry run makes nothing, and a root that can't be made is an error that
// names no success: Apply's own, or the one target's.
func TestADestinationFolderThatIsNotMade(t *testing.T) {
	src, m := rootSource(t, "a.txt")
	base := t.TempDir()
	r := New(WithDryRun(true))
	plan, err := r.Plan(c4m.NewManifest(), filepath.Join(base, "dry"))
	rootMust(t, err)
	_, err = r.Apply(plan, filepath.Join(base, "dry"))
	rootMust(t, err)
	if _, err := os.Lstat(filepath.Join(base, "dry")); !os.IsNotExist(err) {
		t.Errorf("a dry run made the destination: %v", err)
	}

	file := filepath.Join(base, "file")
	rootMust(t, os.WriteFile(file, []byte("kept"), 0644))
	good := filepath.Join(base, "good")
	res, err := Distribute(src, ToDir(filepath.Join(file, "under")), ToDir(good))
	rootMust(t, err)
	if len(res.Targets[0].Errors) != 1 || res.Targets[0].Created != 0 {
		t.Errorf("under a file: %d created, errors %v; want one error", res.Targets[0].Created, res.Targets[0].Errors)
	}
	if got, want := rootText(t, rootScan(t, good)), rootText(t, m); len(res.Targets[1].Errors) > 0 || got != want {
		t.Errorf("the other target: errors %v, scans as\n%s", res.Targets[1].Errors, got)
	}
	if b, _ := os.ReadFile(file); string(b) != "kept" {
		t.Errorf("the file in the way now holds %q", b)
	}
}
