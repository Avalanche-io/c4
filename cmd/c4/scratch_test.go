package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/store"
)

// scratchDir returns a scratch folder for t, removed when t ends, whose
// path holds no comma. t.TempDir names its folder after the test, and a
// subtest named "a swap, with the store" gives a path with a comma in it;
// C4_STORE is a comma-separated list of stores, so a store under such a
// folder is read as two: the path up to the comma, and a relative tail
// that a c4 process creates in its working folder, this package's source
// folder. Through 2026-12-13 fifteen subtests ran against that accidental
// pair and left empty folders in cmd/c4. Build every path a test puts in
// C4_STORE from scratchDir.
func scratchDir(t testing.TB) string {
	t.Helper()
	d, err := os.MkdirTemp("", "c4-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	return d
}

// checkStoreEnv fails t if value, a C4_STORE a test gives a c4 process,
// has a member that is a relative path: a comma in a scratch path splits
// it into a relative tail (see scratchDir). A deliberate list of stores,
// each an absolute path or a URL, passes.
func checkStoreEnv(t testing.TB, value string) {
	t.Helper()
	for _, m := range strings.Split(value, ",") {
		if m == "" || strings.Contains(m, "://") || filepath.IsAbs(m) {
			continue
		}
		t.Fatalf("C4_STORE %q has a relative member %q: a comma in a scratch path split it; build the path from scratchDir", value, m)
	}
}

// requireStored fails t unless the one store folder dir holds the object
// id. The folder is opened as itself, never through C4_STORE, which would
// split a comma in its path: a test that names one store checks that that
// store, and no accidental pair, received what the run stored.
func requireStored(t testing.TB, dir, id string) {
	t.Helper()
	ts, err := store.NewTreeStore(dir)
	if err != nil {
		t.Fatalf("open the store %s: %v", dir, err)
	}
	cid, err := c4.Parse(id)
	if err != nil {
		t.Fatalf("parse %q: %v", id, err)
	}
	if !ts.Has(cid) {
		t.Errorf("the store the test names, %s, does not hold %s", dir, id)
	}
}
