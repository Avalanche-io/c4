package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// realHome is the runner's own home directory, recorded before TestMain
// replaces it, so a test can check that nothing the suite runs touches it.
var realHome string

// TestMain gives every c4 process these tests start a home of its own, so
// no test reads or writes the real ~/.c4 of whoever runs the suite. The
// store is found from the home directory, and Go's os.UserHomeDir reads
// HOME on Unix but USERPROFILE on Windows: a test that set only HOME
// stored into the runner's real profile on Windows, and the no-store test
// that ran after it then found that store (Windows CI, 2026-11-11). Tests
// still set C4_STORE, HOME or USERPROFILE themselves where they need to;
// their settings come later in the environment and win.
func TestMain(m *testing.M) {
	realHome, _ = os.UserHomeDir()
	dir, err := os.MkdirTemp("", "c4-cli-test-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	// The go command that buildC4 runs finds its caches from the home
	// directory too: pin them to where they are now before moving it.
	if out, err := exec.Command("go", "env", "GOCACHE", "GOMODCACHE", "GOPATH").Output(); err == nil {
		vals := strings.Split(strings.TrimSpace(string(out)), "\n")
		for i, k := range []string{"GOCACHE", "GOMODCACHE", "GOPATH"} {
			if i < len(vals) && strings.TrimSpace(vals[i]) != "" {
				os.Setenv(k, strings.TrimSpace(vals[i]))
			}
		}
	}
	home := filepath.Join(dir, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Setenv("HOME", home)
	os.Setenv("USERPROFILE", home)
	os.Unsetenv("C4_STORE")
	os.Unsetenv("C4_STORE_AUTO")

	// Nothing the suite runs may create anything in this package's source
	// folder, the working folder of every c4 process a test starts. Through
	// 2026-12-13 a comma in a scratch path made C4_STORE a pair whose
	// relative member landed here (see scratchDir).
	before := packageEntries()
	code := m.Run()
	if made := newEntries(before, packageEntries()); len(made) > 0 {
		fmt.Fprintf(os.Stderr, "FAIL: the suite created %d entries in the package folder: %s\n", len(made), strings.Join(made, ", "))
		if code == 0 {
			code = 1
		}
	}
	os.RemoveAll(dir)
	os.Exit(code)
}

// packageEntries lists the names in the working folder, this package's
// source folder when go test runs it.
func packageEntries() map[string]bool {
	names := map[string]bool{}
	ents, err := os.ReadDir(".")
	if err != nil {
		return names
	}
	for _, e := range ents {
		names[e.Name()] = true
	}
	return names
}

// newEntries returns the names in after that are not in before, sorted.
func newEntries(before, after map[string]bool) []string {
	var made []string
	for n := range after {
		if !before[n] {
			made = append(made, n)
		}
	}
	sort.Strings(made)
	return made
}

// childEnv is the environment for a c4 a test starts with env on top of the
// suite's own. A test that names a home of its own names it for both
// platforms: os.UserHomeDir reads HOME on Unix but USERPROFILE on Windows,
// so a test that set only HOME still shared the suite's home there and
// found a store an earlier test had set up (Windows CI, 2026-11-11).
//
// It fails t if the C4_STORE it would give has a relative member (see
// checkStoreEnv).
func childEnv(t testing.TB, env map[string]string) []string {
	t.Helper()
	if v, ok := env["C4_STORE"]; ok {
		checkStoreEnv(t, v)
	}
	out := os.Environ()
	for k, v := range env {
		out = append(out, k+"="+v)
	}
	if home, ok := env["HOME"]; ok {
		if _, set := env["USERPROFILE"]; !set {
			out = append(out, "USERPROFILE="+home)
		}
	}
	return out
}
