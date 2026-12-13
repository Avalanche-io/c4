package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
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

// meantLists holds every C4_STORE list a test built on purpose with
// storeList; checkStoreEnv passes a comma only in one of these.
var (
	meantMu    sync.Mutex
	meantLists = map[string]bool{}
)

// storeList joins dirs into a C4_STORE list of several stores, and records
// that the commas in it are meant. A test that wants more than one store
// builds its C4_STORE with storeList; any other comma is a mistake.
func storeList(t testing.TB, dirs ...string) string {
	t.Helper()
	for _, d := range dirs {
		if strings.Contains(d, ",") {
			t.Fatalf("store %q holds a comma itself; make it with scratchDir", d)
		}
	}
	v := strings.Join(dirs, ",")
	meantMu.Lock()
	meantLists[v] = true
	meantMu.Unlock()
	return v
}

// checkStoreEnv fails t if value, a C4_STORE a test gives a c4 process,
// has a problem storeEnvProblem names.
func checkStoreEnv(t testing.TB, value string) {
	t.Helper()
	if p := storeEnvProblem(value); p != "" {
		t.Fatal(p)
	}
}

// storeEnvProblem says what is wrong with value as a test's C4_STORE, or
// "": a comma the test did not mean (one not built with storeList), or a
// member that is a relative path. A comma in a scratch path splits a store
// into an accidental pair, one of them relative (see scratchDir).
func storeEnvProblem(value string) string {
	meantMu.Lock()
	meant := meantLists[value]
	meantMu.Unlock()
	if strings.Contains(value, ",") && !meant {
		return fmt.Sprintf("C4_STORE %q holds a comma the test did not mean: it is read as a list of stores; build the path from scratchDir, or a list with storeList", value)
	}
	for _, m := range strings.Split(value, ",") {
		if m == "" || strings.Contains(m, "://") || filepath.IsAbs(m) {
			continue
		}
		return fmt.Sprintf("C4_STORE %q has a relative member %q; build the path from scratchDir", value, m)
	}
	return ""
}

// requireStored fails t unless the one store folder dir holds the object
// id. The folder is opened as itself, never through C4_STORE, which would
// split a comma in its path: a test that names one store checks that that
// store, and no accidental pair, received what the run stored.
func requireStored(t *testing.T, dir, id string) {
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
	if n := countObjects(t, dir); n == 0 {
		t.Errorf("the store the test names, %s, holds no objects", dir)
	}
}

// The guard every runner applies: a comma a test didn't mean, or a relative
// member, is refused; a list built with storeList, and a scratchDir path,
// pass. A subtest named like the ones that leaked gives a t.TempDir path
// with a comma in it, which the guard refuses.
func TestStoreEnvGuard(t *testing.T) {
	t.Run("a swap, with the store", func(t *testing.T) {
		leaky := filepath.Join(t.TempDir(), "store")
		if !strings.Contains(leaky, ",") {
			t.Fatalf("expected a comma in %q", leaky)
		}
		if storeEnvProblem(leaky) == "" {
			t.Errorf("a t.TempDir store with a comma passed: %q", leaky)
		}
		if p := storeEnvProblem(filepath.Join(scratchDir(t), "store")); p != "" {
			t.Errorf("a scratchDir store was refused: %s", p)
		}
	})
	a, b := filepath.Join(scratchDir(t), "A"), filepath.Join(scratchDir(t), "B")
	if p := storeEnvProblem(storeList(t, a, b)); p != "" {
		t.Errorf("a list built with storeList was refused: %s", p)
	}
	if storeEnvProblem(b+","+a) == "" {
		t.Errorf("a list not built with storeList passed")
	}
	if storeEnvProblem("store") == "" {
		t.Errorf("a relative store passed")
	}
}
