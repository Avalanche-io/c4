package reconcile

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/store"
)

// A c4m whose first line names a base (a patch over an external base, as
// `c4 diff A.c4m B/` writes it) holds only the section after that base.
// c4m.Decode keeps the base as Manifest.Base and leaves it unread; the
// section alone is not the tree. Plan refuses such a manifest, naming the
// base, before anything is planned or touched: through 1.0.27 it took the
// section for the whole tree, so every file only the base named was
// planned for removal. A manifest resolved with c4m.DecodeResolved (its
// base read and applied) is planned as before.

// basedFixture writes A (one.txt, two.txt, sub/s.txt) and B (one.txt
// changed, sub/new.txt added), stores A's files and A's listings in a tree
// store as `c4 id -s` does (the root's one-level listing and every
// folder's), and returns the store, B's scan, A's tree, and the text of
// `c4 diff A B`.
func basedFixture(t *testing.T) (st *store.TreeStore, b *c4m.Manifest, aDir string, d1 []byte) {
	t.Helper()
	work := t.TempDir()
	aDir, bDir := filepath.Join(work, "A"), filepath.Join(work, "B")
	write := func(root string, files map[string]string) {
		for p, body := range files {
			full := filepath.Join(root, filepath.FromSlash(p))
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		settle(t, root)
	}
	write(aDir, map[string]string{"one.txt": "a", "two.txt": "t", "sub/s.txt": "s"})
	write(bDir, map[string]string{"one.txt": "changed", "two.txt": "t", "sub/s.txt": "s", "sub/new.txt": "n"})
	a := scanSeq(t, aDir, false)
	b = scanSeq(t, bDir, false)

	st, err := store.NewTreeStore(filepath.Join(work, "store"))
	if err != nil {
		t.Fatal(err)
	}
	put := func(data []byte) {
		if _, err := st.Put(bytes.NewReader(data)); err != nil {
			t.Fatal(err)
		}
	}
	for _, body := range []string{"a", "t", "s", "changed", "n"} {
		put([]byte(body))
	}
	listing := func(children []*c4m.Entry) []byte {
		l := c4m.NewManifest()
		for _, c := range children {
			cp := *c
			cp.Depth = 0
			l.AddEntry(&cp)
		}
		var buf bytes.Buffer
		if err := l.WriteCanonical(&buf); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	var top []*c4m.Entry
	for _, e := range a.Entries {
		if e.Depth == 0 {
			top = append(top, e)
		}
		if e.IsDir() {
			put(listing(a.Children(e)))
		}
	}
	put(listing(top))

	pr := c4m.PatchDiff(a, b)
	var buf bytes.Buffer
	if err := c4m.NewEncoder(&buf).EncodePatch(pr); err != nil {
		t.Fatal(err)
	}
	return st, b, aDir, buf.Bytes()
}

func marshalOf(t *testing.T, m *c4m.Manifest) string {
	t.Helper()
	out, err := c4m.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestPlanRefusesAManifestWhoseBaseIsUnread(t *testing.T) {
	st, _, aDir, d1 := basedFixture(t)
	m, err := c4m.NewDecoder(bytes.NewReader(d1)).Decode()
	if err != nil {
		t.Fatal(err)
	}
	if m.Base.IsNil() {
		t.Fatal("the decoded patch names no base")
	}
	before := marshalOf(t, scanSeq(t, aDir, false))

	r := New(WithSource(st), WithStoreRemovals(st))
	plan, err := r.Plan(m, aDir)
	if err == nil {
		res, aerr := r.Apply(plan, aDir)
		t.Fatalf("Plan took the section for the whole tree: %d operations, apply %v %v", len(plan.Operations), res, aerr)
	}
	if !errors.Is(err, c4m.ErrUnresolvedBase) {
		t.Errorf("error does not wrap c4m.ErrUnresolvedBase: %v", err)
	}
	if !strings.Contains(err.Error(), m.Base.String()) {
		t.Errorf("error does not name the base %s: %v", m.Base, err)
	}
	if after := marshalOf(t, scanSeq(t, aDir, false)); after != before {
		t.Errorf("the destination changed:\n%swas\n%s", after, before)
	}
}

func TestPlanTakesAResolvedBasedManifestAsBefore(t *testing.T) {
	st, b, aDir, d1 := basedFixture(t)
	m, err := c4m.DecodeResolved(bytes.NewReader(d1), st)
	if err != nil {
		t.Fatal(err)
	}
	r := New(WithSource(st), WithStoreRemovals(st))
	plan, err := r.Plan(m, aDir)
	if err != nil {
		t.Fatal(err)
	}
	if !plan.IsComplete() {
		t.Fatalf("missing %v", plan.Missing)
	}
	if _, err := r.Apply(plan, aDir); err != nil {
		t.Fatal(err)
	}
	if got, want := marshalOf(t, scanSeq(t, aDir, false)), marshalOf(t, b); got != want {
		t.Errorf("the destination scans as\n%swant\n%s", got, want)
	}
}
