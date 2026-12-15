package reconcile

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/scan"
	"github.com/Avalanche-io/c4/store"
)

// A folder carried by reference (its line and C4 ID, no children listed)
// is built from its listing by Plan, for every caller of the reconciler:
// from the destination when the folder there already derives to that C4
// ID, else from a source, verified; with neither, the listing is missing
// content and nothing is planned. Through 1.0.26 Plan left such a folder
// opaque, so materialising one into a new destination built it empty and
// reported success, and one already there in another state was left so.

var byrefTime = time.Date(2021, 3, 4, 5, 6, 0, 0, time.UTC)

// byrefTree writes root/top/{a.txt, mid/{m.txt, deep/d.txt}} plus
// root/other/o.txt, settles every time, and returns its scan.
func byrefTree(t *testing.T, root string, seq bool) *c4m.Manifest {
	t.Helper()
	files := map[string]string{
		"top/a.txt":          "a\n",
		"top/mid/m.txt":      "mid file\n",
		"top/mid/deep/d.txt": "deep file\n",
		"other/o.txt":        "o\n",
	}
	if seq {
		for _, n := range []string{"f.0001.exr", "f.0002.exr", "f.0003.exr"} {
			files["top/mid/"+n] = "frame " + n + "\n"
		}
	}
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
	return scanSeq(t, root, seq)
}

// settle dates every file and folder under root, deepest first.
func settle(t *testing.T, root string) {
	t.Helper()
	var paths []string
	filepath.Walk(root, func(p string, _ os.FileInfo, err error) error {
		if err == nil {
			paths = append(paths, p)
		}
		return nil
	})
	for i := len(paths) - 1; i >= 0; i-- {
		os.Chtimes(paths[i], byrefTime, byrefTime)
	}
}

func scanSeq(t *testing.T, root string, seq bool) *c4m.Manifest {
	t.Helper()
	m, err := scan.NewGeneratorWithOptions(scan.WithSequenceDetection(seq)).GenerateFromPath(root)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// entryAt is the entry of m at path (a folder's path ends in "/").
func entryAt(t *testing.T, m *c4m.Manifest, path string) *c4m.Entry {
	t.Helper()
	e := c4m.EntryPaths(m.Entries)[path]
	if e == nil {
		t.Fatalf("no %s in the scan", path)
	}
	return e
}

// listingOf is the folder's listing as stored: the canonical one-level
// text of its children, through the c4m package. Its C4 ID must be the
// folder line's, or the test is wrong.
func listingOf(t *testing.T, m *c4m.Manifest, dir *c4m.Entry) string {
	t.Helper()
	sub := c4m.NewManifest()
	for _, c := range m.Children(dir) {
		cp := *c
		cp.Depth = 0
		sub.AddEntry(&cp)
	}
	sub.Canonicalize()
	sub.SortEntries()
	text := sub.Canonical()
	if id := c4.Identify(strings.NewReader(text)); id != dir.C4ID {
		t.Fatalf("the listing of %s has C4 ID %s, its line says %s", dir.Name, id, dir.C4ID)
	}
	return text
}

// byReference is m with every entry under the folder at path dropped,
// through the c4m API: the folder stays one line with its C4 ID. It is the
// same description as m.
func byReference(t *testing.T, m *c4m.Manifest, path string) *c4m.Manifest {
	t.Helper()
	dir := entryAt(t, m, path)
	out := c4m.NewManifest()
	under := false
	for _, e := range m.Entries {
		if under && e.Depth <= dir.Depth {
			under = false
		}
		if under {
			continue
		}
		cp := *e
		out.AddEntry(&cp)
		if e == dir {
			under = true
		}
	}
	out.RangeData = m.RangeData
	if out.ComputeC4ID() != m.ComputeC4ID() {
		t.Fatal("the by-reference form is not the same description")
	}
	return out
}

// storeContent puts every file's bytes under root into a RAM store.
func storeContent(t *testing.T, root string) *store.RAM {
	t.Helper()
	s := store.NewRAM()
	filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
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
	return s
}

func put(t *testing.T, s *store.RAM, text string) {
	t.Helper()
	if _, err := s.Put(strings.NewReader(text)); err != nil {
		t.Fatal(err)
	}
}

// planApply plans target into dest from s and applies it when complete.
func planApplyByRef(t *testing.T, target *c4m.Manifest, s *store.RAM, dest string) *Plan {
	t.Helper()
	r := New(WithSource(s), WithoutKeeping()) // the tests overwrite files they don't need
	plan, err := r.Plan(target, dest)
	if err != nil {
		t.Fatal(err)
	}
	if !plan.IsComplete() {
		return plan
	}
	res, err := r.Apply(plan, dest)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Errors) > 0 {
		t.Fatalf("apply: %v", res.Errors)
	}
	return plan
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("%v", err)
	}
	return string(b)
}

func TestPlanBuildsAFolderCarriedByReference(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src")
	full := byrefTree(t, src, false)
	mid := entryAt(t, full, "top/mid/")
	deep := entryAt(t, full, "top/mid/deep/")
	byref := byReference(t, full, "top/mid/")
	midListing, deepListing := listingOf(t, full, mid), listingOf(t, full, deep)

	t.Run("built in full from its stored listing, at every depth", func(t *testing.T) {
		s := storeContent(t, src)
		put(t, s, midListing)
		put(t, s, deepListing)
		dest := filepath.Join(root, "full")
		planApplyByRef(t, byref, s, dest)
		if got := readFile(t, filepath.Join(dest, "top", "mid", "deep", "d.txt")); got != "deep file\n" {
			t.Errorf("top/mid/deep/d.txt holds %q", got)
		}
		if scanSeq(t, dest, false).ComputeC4ID() != full.ComputeC4ID() {
			t.Error("the materialised tree is not the description")
		}
	})

	t.Run("refused, its listing missing content, with no listing anywhere", func(t *testing.T) {
		s := storeContent(t, src)
		dest := filepath.Join(root, "refused")
		plan := planApplyByRef(t, byref, s, dest)
		found := false
		for _, id := range plan.Missing {
			found = found || id == mid.C4ID
		}
		if !found || len(plan.Operations) != 0 {
			t.Errorf("planned %d operations, missing %v: want none planned and %s (top/mid/'s listing) missing", len(plan.Operations), plan.Missing, mid.C4ID)
		}
		if _, err := os.Stat(dest); !os.IsNotExist(err) {
			t.Errorf("%s was written: %v", dest, err)
		}
	})

	t.Run("a nested listing missing is refused too", func(t *testing.T) {
		s := storeContent(t, src)
		put(t, s, midListing)
		plan := planApplyByRef(t, byref, s, filepath.Join(root, "nested"))
		found := false
		for _, id := range plan.Missing {
			found = found || id == deep.C4ID
		}
		if !found || len(plan.Operations) != 0 {
			t.Errorf("planned %d operations, missing %v: want none planned and %s (top/mid/deep/'s listing) missing", len(plan.Operations), plan.Missing, deep.C4ID)
		}
	})

	t.Run("a destination already in that state needs nothing, with no source at all", func(t *testing.T) {
		dest := filepath.Join(root, "held")
		planApplyByRef(t, full, storeContent(t, src), dest)
		plan := planApplyByRef(t, byref, store.NewRAM(), dest)
		if !plan.IsComplete() {
			t.Fatalf("missing %v: the destination already holds top/mid/", plan.Missing)
		}
		if scanSeq(t, dest, false).ComputeC4ID() != full.ComputeC4ID() {
			t.Error("the destination changed")
		}
	})

	t.Run("a destination folder in another state is built to its listing", func(t *testing.T) {
		dest := filepath.Join(root, "changed")
		planApplyByRef(t, full, storeContent(t, src), dest)
		if err := os.WriteFile(filepath.Join(dest, "top", "mid", "m.txt"), []byte("CHANGED\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		s := storeContent(t, src)
		put(t, s, midListing)
		put(t, s, deepListing)
		planApplyByRef(t, byref, s, dest)
		if got := readFile(t, filepath.Join(dest, "top", "mid", "m.txt")); got != "mid file\n" {
			t.Errorf("top/mid/m.txt holds %q", got)
		}
	})

	t.Run("a stored listing that does not match its C4 ID is not used", func(t *testing.T) {
		s := storeContent(t, src)
		put(t, s, deepListing)
		// A store that answers mid's C4 ID with other bytes.
		bad := &lyingStore{RAM: s, id: mid.C4ID, body: deepListing}
		r := New(WithSource(bad))
		plan, err := r.Plan(byref, filepath.Join(root, "lying"))
		if err == nil || !strings.Contains(err.Error(), mid.C4ID.String()) {
			t.Errorf("plan %v, err %v: want an error naming %s, whose stored bytes are not its own", plan, err, mid.C4ID)
		}
	})

	t.Run("a folder in both the destination and the store gives the plan of the full description", func(t *testing.T) {
		dest := filepath.Join(root, "both")
		planApplyByRef(t, full, storeContent(t, src), dest)
		s := storeContent(t, src)
		put(t, s, midListing)
		put(t, s, deepListing)
		ops := func(m *c4m.Manifest) []string {
			plan, err := New(WithSource(s)).Plan(m, dest)
			if err != nil || !plan.IsComplete() {
				t.Fatalf("err %v, missing %v", err, plan.Missing)
			}
			var out []string
			for _, op := range plan.Operations {
				out = append(out, fmt.Sprintf("%d %s", op.Type, op.Path))
			}
			// Compared as a set: Plan lists operations of one kind in the
			// order it ranges over the target's paths, a map, so two plans
			// of one input can list them in different orders.
			sort.Strings(out)
			return out
		}
		if a, b := strings.Join(ops(byref), "\n"), strings.Join(ops(full), "\n"); a != b {
			t.Errorf("by reference plans:\n%s\nthe full description plans:\n%s", a, b)
		}
	})
}

// lyingStore answers one C4 ID with other bytes.
type lyingStore struct {
	*store.RAM
	id   c4.ID
	body string
}

func (l *lyingStore) Has(id c4.ID) bool { return id == l.id || l.RAM.Has(id) }

func (l *lyingStore) Open(id c4.ID) (io.ReadCloser, error) {
	if id == l.id {
		return io.NopCloser(strings.NewReader(l.body)), nil
	}
	return l.RAM.Open(id)
}

func TestPlanBuildsARangeInAFolderCarriedByReference(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src")
	full := byrefTree(t, src, true)
	mid := entryAt(t, full, "top/mid/")
	deep := entryAt(t, full, "top/mid/deep/")
	var rng *c4m.Entry
	for _, c := range full.Children(mid) {
		if c.IsSequence {
			rng = c
		}
	}
	if rng == nil || full.RangeData[rng.C4ID] == "" {
		t.Fatalf("the scan did not fold top/mid/'s frames with their ID list")
	}
	list := full.RangeData[rng.C4ID]
	midListing, deepListing := listingOf(t, full, mid), listingOf(t, full, deep)
	rescanEquals := func(t *testing.T, dest string) {
		t.Helper()
		if got := readFile(t, filepath.Join(dest, "top", "mid", "f.0002.exr")); got != "frame f.0002.exr\n" {
			t.Errorf("top/mid/f.0002.exr holds %q", got)
		}
		if scanSeq(t, dest, true).ComputeC4ID() != full.ComputeC4ID() {
			t.Error("the materialised tree is not the description")
		}
	}

	t.Run("its ID list by reference is read from the store", func(t *testing.T) {
		byref := byReference(t, full, "top/mid/")
		byref.RangeData = nil // as stored: the list is held by reference
		s := storeContent(t, src)
		put(t, s, midListing)
		put(t, s, deepListing)
		put(t, s, list)
		dest := filepath.Join(root, "stored")
		planApplyByRef(t, byref, s, dest)
		rescanEquals(t, dest)
	})

	t.Run("with no list anywhere it stays folded, and its list is missing content", func(t *testing.T) {
		byref := byReference(t, full, "top/mid/")
		byref.RangeData = nil // as stored: the list is held by reference
		s := storeContent(t, src)
		put(t, s, midListing)
		put(t, s, deepListing)
		plan := planApplyByRef(t, byref, s, filepath.Join(root, "nolist"))
		noList := false
		for _, p := range plan.Ranges {
			noList = noList || (p.ID == rng.C4ID && p.Reason == RangeNoList)
		}
		if !noList || len(plan.Operations) != 0 {
			t.Errorf("planned %d operations, ranges %v: want none planned and %s's list missing", len(plan.Operations), plan.Ranges, rng.Name)
		}
	})

	t.Run("an inline list survives the expansion of a folder beside it", func(t *testing.T) {
		byref := byReference(t, full, "top/mid/deep/")
		if byref.RangeData[rng.C4ID] == "" {
			t.Fatal("the input does not hold the list inline")
		}
		s := storeContent(t, src) // the list is in no store
		put(t, s, deepListing)
		dest := filepath.Join(root, "inline")
		planApplyByRef(t, byref, s, dest)
		rescanEquals(t, dest)
	})
}
