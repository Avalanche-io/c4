package reconcile

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/scan"
	"github.com/Avalanche-io/c4/store"
)

// A real Plan measures how a destination folder folds names by making a
// throwaway folder inside it, which changes the folder's time. A folder is
// probed only where the target gives it a name it doesn't already list
// under exactly that spelling, and a probed folder gets its time back. Through 1.0.26 every folder whose target listed two
// or more children was probed and kept the time of planning: a settled
// tree's re-plan was not empty, and a refused run left the destination
// changed.

// countProbes counts the probe folders made while the test runs, and the
// folders they were made in.
func countProbes(t *testing.T) *[]string {
	t.Helper()
	var at []string
	orig := makeProbeDir
	makeProbeDir = func(dir, pattern string) (string, error) {
		at = append(at, dir)
		return orig(dir, pattern)
	}
	t.Cleanup(func() { makeProbeDir = orig })
	return &at
}

// probeFolderTimes is every folder's mtime under root, root included.
func probeFolderTimes(t *testing.T, root string) map[string]time.Time {
	t.Helper()
	out := map[string]time.Time{}
	filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err == nil && info.IsDir() {
			out[p] = info.ModTime()
		}
		return nil
	})
	return out
}

func changedFolders(before, after map[string]time.Time) []string {
	var out []string
	for p, t0 := range before {
		if t1, ok := after[p]; !ok || !t1.Equal(t0) {
			out = append(out, p)
		}
	}
	return out
}

// probeScanOf is a full scan of dir (C4 IDs included).
func probeScanOf(t *testing.T, dir string) *c4m.Manifest {
	t.Helper()
	m, err := scan.NewGenerator().GenerateFromPath(dir)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func probeScanText(t *testing.T, dir string) string {
	t.Helper()
	b, err := c4m.Marshal(probeScanOf(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

var probeSettled = time.Date(2021, 3, 4, 5, 6, 0, 0, time.UTC)

func settleTree(t *testing.T, root string) {
	t.Helper()
	var dirs []string
	filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.IsDir() {
			dirs = append(dirs, p)
			return nil
		}
		os.Chtimes(p, probeSettled, probeSettled)
		return nil
	})
	for i := len(dirs) - 1; i >= 0; i-- {
		os.Chtimes(dirs[i], probeSettled, probeSettled)
	}
}

// A real re-plan of a tree already in its described state probes nothing,
// changes no folder's time, and plans nothing.
func TestARealReplanOfASettledTreeProbesNothing(t *testing.T) {
	dest := t.TempDir()
	for i := 0; i < 1000; i++ {
		d := filepath.Join(dest, fmt.Sprintf("f%04d", i))
		os.MkdirAll(d, 0o755)
		os.WriteFile(filepath.Join(d, "a.txt"), []byte(fmt.Sprintf("a %d\n", i)), 0o644)
		os.WriteFile(filepath.Join(d, "b.txt"), []byte(fmt.Sprintf("b %d\n", i)), 0o644)
	}
	settleTree(t, dest)
	target := probeScanOf(t, dest)
	before := probeFolderTimes(t, dest)
	probes := countProbes(t)
	plan, err := New(WithSource(store.NewRAM())).Plan(target, dest)
	if err != nil {
		t.Fatal(err)
	}
	if len(*probes) != 0 {
		t.Errorf("%d probes made, want 0 (first in %s)", len(*probes), (*probes)[0])
	}
	if ch := changedFolders(before, probeFolderTimes(t, dest)); len(ch) != 0 {
		t.Errorf("%d folder times changed by planning, want 0", len(ch))
	}
	if len(plan.Operations) != 0 {
		t.Errorf("%d operations planned for a settled tree, want 0 (first %v %s)", len(plan.Operations), plan.Operations[0].Type, plan.Operations[0].Path)
	}
}

// foldPairs are one name pair of each class the probe measures: case,
// Unicode forms (NFC and NFD), and ß and ss.
var foldPairs = [][2]string{
	{"README.md", "readme.md"},
	{"é.txt", "é.txt"},
	{"straße", "strasse"},
}

// A folder whose target holds a pair of each class is probed, and gets its
// time back.
func TestAFolderHoldingFoldPairsIsProbedAndKeepsItsTime(t *testing.T) {
	dest := t.TempDir()
	d := filepath.Join(dest, "d")
	os.MkdirAll(d, 0o755)
	settleTree(t, dest)
	ts := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	src := store.NewRAM()
	target := c4m.NewManifest()
	target.AddEntry(&c4m.Entry{Name: "d/", Mode: os.ModeDir | 0o755, Timestamp: probeSettled, Size: -1})
	for _, p := range foldPairs {
		for _, n := range p {
			c := fmt.Sprintf("bytes of %q\n", n)
			id, err := src.Put(strings.NewReader(c))
			if err != nil {
				t.Fatal(err)
			}
			target.AddEntry(&c4m.Entry{Name: n, Mode: 0o644, Timestamp: ts, Size: int64(len(c)), C4ID: id, Depth: 1})
		}
	}
	target.SortEntries()
	before := probeFolderTimes(t, dest)
	probes := countProbes(t)
	if _, err := New(WithSource(src)).Plan(target, dest); err != nil {
		t.Fatal(err)
	}
	probedD := false
	for _, at := range *probes {
		probedD = probedD || at == d
	}
	if !probedD {
		t.Errorf("d/ was not probed (probes at %v)", *probes)
	}
	if ch := changedFolders(before, probeFolderTimes(t, dest)); len(ch) != 0 {
		t.Errorf("planning changed these folders' times: %v", ch)
	}
	if entries, _ := os.ReadDir(d); len(entries) != 0 {
		t.Errorf("a probe was left in d/: %v", entries)
	}
}

// A folder that already holds a name exactly, where the target keeps it and
// adds one new name that may fold onto it, is probed: one new name against
// an existing one is still a pair.
func TestOneNewNameBesideAnExistingOneIsProbed(t *testing.T) {
	dest := t.TempDir()
	os.WriteFile(filepath.Join(dest, "Readme.md"), []byte("old\n"), 0o644)
	settleTree(t, dest)
	target := probeScanOf(t, dest)
	src := store.NewRAM()
	id, err := src.Put(strings.NewReader("new\n"))
	if err != nil {
		t.Fatal(err)
	}
	target.AddEntry(&c4m.Entry{Name: "README.md", Mode: 0o644, Timestamp: probeSettled, Size: 4, C4ID: id})
	target.SortEntries()
	probes := countProbes(t)
	if _, err := New(WithSource(src)).Plan(target, dest); err != nil {
		t.Fatal(err)
	}
	if len(*probes) != 1 {
		t.Errorf("%d probes, want 1, for README.md beside an existing Readme.md", len(*probes))
	}
}

// A run refused for missing content leaves the destination as a scan saw
// it before: two plain new names (nothing to measure), and a new pair that
// may fold (measured, and the folder's time given back).
func TestARefusedRunLeavesTheDestinationAsItWas(t *testing.T) {
	for _, tc := range []struct {
		name  string
		names [2]string
	}{
		{"two plain new names", [2]string{"x.txt", "y.txt"}},
		{"a new pair that may fold", [2]string{"New.txt", "new.txt"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dest := t.TempDir()
			os.MkdirAll(filepath.Join(dest, "sub"), 0o755)
			os.WriteFile(filepath.Join(dest, "sub", "a.txt"), []byte("a\n"), 0o644)
			settleTree(t, dest)
			prior := probeScanText(t, dest)
			target := probeScanOf(t, dest)
			for _, n := range tc.names {
				body := "nowhere: " + n + "\n"
				target.AddEntry(&c4m.Entry{Name: n, Mode: 0o644, Timestamp: probeSettled, Size: int64(len(body)), C4ID: c4.Identify(strings.NewReader(body)), Depth: 1})
			}
			target.SortEntries()
			plan, err := New(WithSource(store.NewRAM())).Plan(target, dest)
			if err != nil {
				t.Fatal(err)
			}
			if plan.IsComplete() {
				t.Fatalf("the plan is complete; its content is in no source")
			}
			if now := probeScanText(t, dest); now != prior {
				t.Errorf("a refused run changed the destination:\nbefore:\n%s\nafter:\n%s", prior, now)
			}
		})
	}
}

// Two names a folder already lists exactly are already told apart: a
// settled folder holding them is not measured again.
func TestAPairAlreadyListedExactlyIsNotProbed(t *testing.T) {
	a, b := "\u65e5.txt", "\u6708.txt" // 日.txt, 月.txt
	dest := t.TempDir()
	if pairFolds(t, dest, a, b) {
		t.Skip("this volume folds the pair")
	}
	os.WriteFile(filepath.Join(dest, a), []byte("a\n"), 0o644)
	os.WriteFile(filepath.Join(dest, b), []byte("b\n"), 0o644)
	settleTree(t, dest)
	target := probeScanOf(t, dest)
	probes := countProbes(t)
	if _, err := New(WithSource(store.NewRAM())).Plan(target, dest); err != nil {
		t.Fatal(err)
	}
	if len(*probes) != 0 {
		t.Errorf("%d probes for a pair the folder already lists exactly, want 0", len(*probes))
	}
}

// A new name beside one the folder lists only on disk (the target doesn't
// name it) is measured.
func TestANameOnlyOnDiskCountsAsASibling(t *testing.T) {
	dest := t.TempDir()
	os.WriteFile(filepath.Join(dest, "Readme.md"), []byte("old\n"), 0o644)
	settleTree(t, dest)
	src := store.NewRAM()
	target := c4m.NewManifest()
	for _, n := range []string{"README.md", "x.txt"} {
		id, err := src.Put(strings.NewReader(n + "\n"))
		if err != nil {
			t.Fatal(err)
		}
		target.AddEntry(&c4m.Entry{Name: n, Mode: 0o644, Timestamp: probeSettled, Size: int64(len(n) + 1), C4ID: id})
	}
	target.SortEntries()
	probes := countProbes(t)
	if _, err := New(WithSource(src)).Plan(target, dest); err != nil {
		t.Fatal(err)
	}
	if len(*probes) != 1 {
		t.Errorf("%d probes, want 1, for README.md beside Readme.md listed only on disk", len(*probes))
	}
}

// ligaturePairs are names APFS takes for one through its compatibility
// folding, outside case, ß/ss and the Unicode forms: ﬁ and fi, ﬀ and ff,
// ﬅ and st, ŉ and ʼn.
var ligaturePairs = [][2]string{
	{"file", "ﬁle"},
	{"ff.txt", "ﬀ.txt"},
	{"st.txt", "ﬅ.txt"},
	{"ʼn.txt", "ŉ.txt"},
}

// refusedBy plans target into a copy of the destination prep makes, and
// returns the refused paths, with every folder measured or with the skip.
func refusedBy(t *testing.T, target *c4m.Manifest, src *store.RAM, prep func(dir string), every bool) []string {
	t.Helper()
	dest := t.TempDir()
	prep(dest)
	measureEveryFolder = every
	defer func() { measureEveryFolder = false }()
	plan, err := New(WithSource(src)).Plan(target, dest)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range plan.Refused {
		got = append(got, r.Path)
	}
	sort.Strings(got)
	return got
}

// The skip may change only what planning writes, never its answer: for
// every pair in the fold tests and the ligatures, and every way the
// destination may already hold them, the names refused with the skip are
// the names refused with every folder measured.
func TestSkippingAMeasurementNeverChangesWhatIsRefused(t *testing.T) {
	src := store.NewRAM()
	put := func(name string) *c4m.Entry {
		c := "bytes of " + name + "\n"
		id, err := src.Put(strings.NewReader(c))
		if err != nil {
			t.Fatal(err)
		}
		return &c4m.Entry{Name: name, Mode: 0o644, Timestamp: probeSettled, Size: int64(len(c)), C4ID: id}
	}
	var pairs [][2]string
	pairs = append(pairs, collidingPairs...)
	pairs = append(pairs, foldPairs...)
	pairs = append(pairs, ligaturePairs...)
	for _, p := range pairs {
		a, b := p[0], p[1]
		for _, held := range []string{"nothing", "the first", "the second", "both"} {
			for _, names := range [][]string{{a, b}, {a, "other.txt"}, {b, "other.txt"}} {
				target := c4m.NewManifest()
				for _, n := range names {
					target.AddEntry(put(n))
				}
				target.SortEntries()
				prep := func(dir string) {
					write := func(n string) { os.WriteFile(filepath.Join(dir, n), []byte("held "+n+"\n"), 0o644) }
					switch held {
					case "the first":
						write(a)
					case "the second":
						write(b)
					case "both":
						write(a)
						write(b)
					}
					settleTree(t, dir)
				}
				skip := refusedBy(t, target, src, prep, false)
				every := refusedBy(t, target, src, prep, true)
				if !reflect.DeepEqual(skip, every) {
					t.Errorf("%q and %q, holding %s, target %q: refused %q with the skip, %q with every folder measured", a, b, held, names, skip, every)
				}
			}
		}
	}
}

// A ligature pair this volume takes for one is refused, as every other
// fold is: the byte-order last is written and the other refused, measured.
func TestALigaturePairIsRefusedWhereTheFolderFoldsIt(t *testing.T) {
	for _, p := range ligaturePairs {
		dest := t.TempDir()
		if !pairFolds(t, dest, p[0], p[1]) {
			t.Logf("this volume keeps %q and %q apart", p[0], p[1])
			continue
		}
		src := store.NewRAM()
		target := c4m.NewManifest()
		for _, n := range p {
			c := "bytes of " + n + "\n"
			id, err := src.Put(strings.NewReader(c))
			if err != nil {
				t.Fatal(err)
			}
			target.AddEntry(&c4m.Entry{Name: n, Mode: 0o644, Timestamp: probeSettled, Size: int64(len(c)), C4ID: id})
		}
		target.SortEntries()
		lo := p[0]
		if p[1] < lo {
			lo = p[1]
		}
		plan, err := New(WithSource(src)).Plan(target, dest)
		if err != nil {
			t.Fatal(err)
		}
		if len(plan.Refused) != 1 || plan.Refused[0].Path != lo {
			t.Errorf("%q and %q: refused %+v, want %q refused (measured)", p[0], p[1], plan.Refused, lo)
		}
	}
}

// One new name beside a thousand the folder already lists is measured.
func TestOneNewNameBesideAThousandIsMeasured(t *testing.T) {
	dest := t.TempDir()
	for i := 0; i < 1000; i++ {
		os.WriteFile(filepath.Join(dest, fmt.Sprintf("f%04d", i)), []byte(fmt.Sprintf("%d\n", i)), 0o644)
	}
	settleTree(t, dest)
	target := probeScanOf(t, dest)
	src := store.NewRAM()
	id, err := src.Put(strings.NewReader("new\n"))
	if err != nil {
		t.Fatal(err)
	}
	target.AddEntry(&c4m.Entry{Name: "new.txt", Mode: 0o644, Timestamp: probeSettled, Size: 4, C4ID: id})
	target.SortEntries()
	before := probeFolderTimes(t, dest)
	probes := countProbes(t)
	if _, err := New(WithSource(src)).Plan(target, dest); err != nil {
		t.Fatal(err)
	}
	if len(*probes) != 1 {
		t.Errorf("%d probes, want 1, for one new name beside a thousand listed", len(*probes))
	}
	if ch := changedFolders(before, probeFolderTimes(t, dest)); len(ch) != 0 {
		t.Errorf("planning changed these folders' times: %v", ch)
	}
}

// A pair inside a folder that doesn't exist yet is measured (at its
// nearest existing ancestor) and refused where that folder folds it, as it
// is with every folder measured.
func TestAFoldPairInANewFolderIsMeasured(t *testing.T) {
	src := store.NewRAM()
	for _, p := range append(append([][2]string{}, foldPairs...), ligaturePairs...) {
		target := c4m.NewManifest()
		target.AddEntry(&c4m.Entry{Name: "new/", Mode: os.ModeDir | 0o755, Timestamp: probeSettled, Size: -1})
		for _, n := range p {
			c := "bytes of " + n + "\n"
			id, err := src.Put(strings.NewReader(c))
			if err != nil {
				t.Fatal(err)
			}
			target.AddEntry(&c4m.Entry{Name: n, Mode: 0o644, Timestamp: probeSettled, Size: int64(len(c)), C4ID: id, Depth: 1})
		}
		target.SortEntries()
		empty := func(string) {}
		skip := refusedBy(t, target, src, empty, false)
		every := refusedBy(t, target, src, empty, true)
		if !reflect.DeepEqual(skip, every) {
			t.Errorf("%q and %q in a new folder: refused %q with the skip, %q with every folder measured", p[0], p[1], skip, every)
		}
		if pairFolds(t, t.TempDir(), p[0], p[1]) && len(skip) != 1 {
			t.Errorf("%q and %q in a new folder: refused %q, want one (this volume folds them)", p[0], p[1], skip)
		}
	}
}

// The test-only switch does measure a folder the skip passes over, so the
// equivalence above compares two different runs.
func TestMeasureEveryFolderMeasuresASettledFolder(t *testing.T) {
	dest := t.TempDir()
	os.WriteFile(filepath.Join(dest, "a.txt"), []byte("a\n"), 0o644)
	os.WriteFile(filepath.Join(dest, "b.txt"), []byte("b\n"), 0o644)
	settleTree(t, dest)
	target := probeScanOf(t, dest)
	probes := countProbes(t)
	measureEveryFolder = true
	defer func() { measureEveryFolder = false }()
	if _, err := New(WithSource(store.NewRAM())).Plan(target, dest); err != nil {
		t.Fatal(err)
	}
	if len(*probes) != 1 {
		t.Errorf("%d probes with every folder measured, want 1", len(*probes))
	}
}
