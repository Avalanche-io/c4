package reconcile

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/store"
)

// A folder carried by reference whose listing a source holds but couldn't
// read is not missing content: Plan refuses, naming the listing's C4 ID
// and the source's error, and nothing is planned. A listing no source
// holds is Missing, as before. Through 64a0a8d both came back as Missing,
// so a direct caller (c4sh, the operator) was told the listing wasn't
// there when the store couldn't be read.

var errListingRead = errors.New("read refused (simulated)")

// unreadableListings refuses to read the objects in ids, with
// errListingRead, and holds everything else in its RAM store.
type unreadableListings struct {
	*store.RAM
	ids map[c4.ID]bool
}

func (u *unreadableListings) Has(id c4.ID) bool { return !u.ids[id] && u.RAM.Has(id) }

func (u *unreadableListings) Open(id c4.ID) (io.ReadCloser, error) {
	if u.ids[id] {
		return nil, errListingRead
	}
	return u.RAM.Open(id)
}

// putter is a store byrefTarget fills: a RAM store or a TreeStore.
type putter interface {
	Put(io.Reader) (c4.ID, error)
}

// byrefTarget is the tree's scan with top/mid/ and other/ carried by
// reference, s filled with every file's bytes and the listings of
// top/mid/ and top/mid/deep/ (other/'s only when withOther).
func byrefTarget(t *testing.T, withOther bool, s putter) (*c4m.Manifest, *c4m.Entry, *c4m.Entry) {
	t.Helper()
	src := filepath.Join(t.TempDir(), "src")
	full := byrefTree(t, src, false)
	mid, deep, other := entryAt(t, full, "top/mid/"), entryAt(t, full, "top/mid/deep/"), entryAt(t, full, "other/")
	filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil || !info.Mode().IsRegular() {
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := s.Put(f); err != nil {
			t.Fatal(err)
		}
		return nil
	})
	listings := []*c4m.Entry{mid, deep}
	if withOther {
		listings = append(listings, other)
	}
	for _, dir := range listings {
		if _, err := s.Put(strings.NewReader(listingOf(t, full, dir))); err != nil {
			t.Fatal(err)
		}
	}
	target := byReference(t, byReference(t, full, "top/mid/"), "other/")
	return target, mid, other
}

func emptyDest(t *testing.T) string {
	t.Helper()
	dest := filepath.Join(t.TempDir(), "dest")
	if err := os.Mkdir(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	return dest
}

func TestPlanRefusesAListingItCouldNotRead(t *testing.T) {
	t.Run("unreadable", func(t *testing.T) {
		s := store.NewRAM()
		target, mid, _ := byrefTarget(t, true, s)
		src := &unreadableListings{s, map[c4.ID]bool{mid.C4ID: true}}
		dest := emptyDest(t)
		plan, err := New(WithSource(src)).Plan(target, dest)
		if err == nil {
			t.Fatalf("Plan with a listing it couldn't read: no error; Missing %v", plan.Missing)
		}
		if !errors.Is(err, errListingRead) {
			t.Errorf("error %q does not carry the source's error", err)
		}
		if !strings.Contains(err.Error(), mid.C4ID.String()) {
			t.Errorf("error %q does not name the listing's C4 ID", err)
		}
		if plan != nil {
			t.Errorf("a plan came back with the error: %d operations", len(plan.Operations))
		}
		if names, _ := os.ReadDir(dest); len(names) != 0 {
			t.Errorf("the destination changed: %d entries", len(names))
		}
	})
	t.Run("absent", func(t *testing.T) {
		s := store.NewRAM()
		target, _, other := byrefTarget(t, false, s)
		plan, err := New(WithSource(s)).Plan(target, emptyDest(t))
		if err != nil {
			t.Fatalf("Plan with a listing no source holds: %v, want it Missing", err)
		}
		if len(plan.Missing) != 1 || plan.Missing[0] != other.C4ID {
			t.Fatalf("Missing %v, want [%s]", plan.Missing, other.C4ID)
		}
	})
	t.Run("unreadable and absent", func(t *testing.T) {
		s := store.NewRAM()
		target, mid, _ := byrefTarget(t, false, s)
		src := &unreadableListings{s, map[c4.ID]bool{mid.C4ID: true}}
		plan, err := New(WithSource(src)).Plan(target, emptyDest(t))
		if err == nil || !errors.Is(err, errListingRead) {
			t.Fatalf("Plan with one listing unreadable and one absent: %v (plan %v), want the read refused", err, plan)
		}
	})
}
