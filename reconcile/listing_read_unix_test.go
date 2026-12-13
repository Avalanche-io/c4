//go:build !windows
// +build !windows

package reconcile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Avalanche-io/c4/store"
)

// The same through a real store: a TreeStore whose object for a folder's
// listing can't be opened (mode 000) refuses the plan with the store's own
// permission error, naming the listing's C4 ID.
func TestPlanRefusesAListingInAStoreItCannotRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores the file's mode")
	}
	ts, err := store.NewTreeStore(filepath.Join(t.TempDir(), "st"))
	if err != nil {
		t.Fatal(err)
	}
	target, mid, _ := byrefTarget(t, true, ts)
	obj, ok := ts.ContentPath(mid.C4ID)
	if !ok {
		t.Fatal("the listing is not in the store")
	}
	if err := os.Chmod(obj, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(obj, 0o644) })
	plan, err := New(WithSource(ts)).Plan(target, emptyDest(t))
	if err == nil {
		t.Fatalf("Plan with the listing's object unreadable: no error; Missing %v", plan.Missing)
	}
	if !errors.Is(err, fs.ErrPermission) {
		t.Errorf("error %q is not the store's permission error", err)
	}
	if !strings.Contains(err.Error(), mid.C4ID.String()) {
		t.Errorf("error %q does not name the listing's C4 ID", err)
	}
}
