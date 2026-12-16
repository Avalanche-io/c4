package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A store named in the config file is an absolute path, a path under the
// home folder (a leading "~/", or "~" alone), or an s3:// address. A
// config file has no current folder, so any other value is refused,
// naming the file and the value. Through 1.0.27 the value went to
// NewTreeStore as written: "store = ~/x" made a folder literally named
// "~" under wherever the command ran, and a relative value landed under
// that folder too. In C4_STORE a leading "~/" means the home folder the
// same way, and any other relative path stays relative to where the
// command runs, as for any path in an environment variable.

// configPathFixture gives the test a home of its own, a config file there
// holding lines, and a current folder of its own, which it returns.
func configPathFixture(t *testing.T, env string, lines ...string) (home, cwd string) {
	t.Helper()
	home = t.TempDir()
	cwd = t.TempDir()
	configSetenv(t, "HOME", home)
	configSetenv(t, "USERPROFILE", home)
	configSetenv(t, "C4_STORE", env)
	if len(lines) > 0 {
		if err := os.MkdirAll(filepath.Join(home, ".c4"), 0o755); err != nil {
			t.Fatal(err)
		}
		text := strings.Join(lines, "\n") + "\n" // the user's own config file
		if err := os.WriteFile(filepath.Join(home, ".c4", "config"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	was, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(cwd); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(was) })
	return home, cwd
}

// rootOf opens the configured store and returns its tree store's root.
func rootOf(t *testing.T) string {
	t.Helper()
	s, err := OpenStore()
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	ts, ok := s.(*TreeStore)
	if !ok {
		t.Fatalf("OpenStore gave %T", s)
	}
	c, err := OpenConfigured()
	if err != nil || c == nil || c.Root() != ts.Root() {
		t.Fatalf("OpenConfigured: %v, %v; OpenStore's root %s", c, err, ts.Root())
	}
	return ts.Root()
}

func emptyFolder(t *testing.T, dir string) {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(ents) != 0 {
		t.Errorf("%s holds %d entries, the first %q", dir, len(ents), ents[0].Name())
	}
}

func TestConfigStoreUnderHome(t *testing.T) {
	for _, tc := range []struct{ value, want string }{
		{"~/x", "x"},
		{"~/a/b", filepath.Join("a", "b")},
		{"~", ""},
	} {
		t.Run(tc.value, func(t *testing.T) {
			home, cwd := configPathFixture(t, "", "store = "+tc.value)
			if got, want := rootOf(t), filepath.Join(home, tc.want); got != want {
				t.Errorf("store = %s opens %s, want %s", tc.value, got, want)
			}
			emptyFolder(t, cwd)
		})
	}
}

func TestConfigStoreAbsolute(t *testing.T) {
	abs := filepath.Join(t.TempDir(), "s")
	_, cwd := configPathFixture(t, "", "store = "+abs)
	if got := rootOf(t); got != abs {
		t.Errorf("store = %s opens %s", abs, got)
	}
	emptyFolder(t, cwd)
}

func TestConfigStoreRelativeIsRefused(t *testing.T) {
	abs := filepath.Join(t.TempDir(), "s")
	for _, lines := range [][]string{
		{"store = rel/s"},
		{"store = s"},
		{"store = ./s"},
		{"store = ../s"},
		{"store = ~other/s"},
		{"store = " + abs, "store = rel/s"},
	} {
		bad := strings.TrimPrefix(lines[len(lines)-1], "store = ")
		t.Run(bad, func(t *testing.T) {
			home, cwd := configPathFixture(t, "", lines...)
			for _, open := range []struct {
				name string
				run  func() error
			}{
				{"OpenStore", func() error { _, err := OpenStore(); return err }},
				{"OpenConfigured", func() error { _, err := OpenConfigured(); return err }},
			} {
				err := open.run()
				config := filepath.Join(home, ".c4", "config")
				if err == nil || !strings.Contains(err.Error(), config) || !strings.Contains(err.Error(), bad) ||
					!strings.Contains(err.Error(), "a store in the config file is an absolute path, a path under ~/, or an s3:// address") {
					t.Errorf("%s with %q: %v; want a refusal naming %s and the value", open.name, lines, err, config)
				}
			}
			if !IsConfigured() {
				t.Error("IsConfigured says no store is configured")
			}
			emptyFolder(t, cwd)
		})
	}
}

func TestEnvStoreTildeAndRelative(t *testing.T) {
	home, cwd := configPathFixture(t, "~/y")
	if got, want := rootOf(t), filepath.Join(home, "y"); got != want {
		t.Errorf("C4_STORE=~/y opens %s, want %s", got, want)
	}
	emptyFolder(t, cwd)

	_, cwd = configPathFixture(t, "rel/s")
	got := rootOf(t)
	want := filepath.Join(cwd, "rel", "s")
	if got != "rel/s" && got != filepath.Join("rel", "s") && got != want {
		t.Errorf("C4_STORE=rel/s opens %s, want it relative to the current folder", got)
	}
	if info, err := os.Stat(want); err != nil || !info.IsDir() {
		t.Errorf("C4_STORE=rel/s made no store at %s: %v", want, err)
	}
}

// In C4_STORE a bare "~" is the home folder too, and "~user/..." is not
// expanded: it stays a relative path, as given.
func TestEnvStoreBareTildeAndTildeUser(t *testing.T) {
	home, cwd := configPathFixture(t, "~")
	if got := rootOf(t); got != home {
		t.Errorf("C4_STORE=~ opens %s, want %s", got, home)
	}
	emptyFolder(t, cwd)

	_, cwd = configPathFixture(t, "~other/s")
	if got := rootOf(t); got != filepath.FromSlash("~other/s") {
		t.Errorf("C4_STORE=~other/s opens %s, want it as given", got)
	}
	if info, err := os.Stat(filepath.Join(cwd, "~other", "s")); err != nil || !info.IsDir() {
		t.Errorf("C4_STORE=~other/s made no store under the current folder: %v", err)
	}
}
