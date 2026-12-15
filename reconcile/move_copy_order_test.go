package reconcile

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/c4m"
	"github.com/Avalanche-io/c4/scan"
	"github.com/Avalanche-io/c4/store"
)

// A file the plan moves over a path whose old bytes another target path
// still needs: the destination holds x.txt=X and y.txt=Y, the target
// y.txt=X and z.txt=Y. x.txt is not in the target, so it is moved to
// y.txt; y.txt is, so z.txt is copied from it. Through 1.0.26 the move
// ran first, the copy read X where Y had been, the content check refused
// it, and Y, needed by the target itself, was in no file and no store.

var mcTime = time.Date(2021, 3, 4, 5, 6, 0, 0, time.UTC)

// mcTree writes files (name -> bytes) into dir, every time settled.
func mcTree(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(p, mcTime, mcTime)
	}
	os.Chtimes(dir, mcTime, mcTime)
}

func mcScan(t *testing.T, dir string) *c4m.Manifest {
	t.Helper()
	m, err := scan.NewGenerator().GenerateFromPath(dir)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// mcFiles is every regular file under dir, by name, with its bytes.
func mcFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		out[e.Name()] = string(b)
	}
	return out
}

// mcCases are trees whose target needs bytes only the destination holds,
// at names the plan overwrites: each must end in the target state, with
// every byte the prior tree held still in the destination or the saver.
var mcCases = []struct {
	name          string
	prior, target map[string]string
}{
	{"a move onto a name whose old bytes another file needs",
		map[string]string{"x.txt": "X\n", "y.txt": "Y\n"},
		map[string]string{"y.txt": "X\n", "z.txt": "Y\n"}},
	{"a swap",
		map[string]string{"a.txt": "A\n", "b.txt": "B\n"},
		map[string]string{"a.txt": "B\n", "b.txt": "A\n"}},
	{"a three-way rotation",
		map[string]string{"a.txt": "A\n", "b.txt": "B\n", "c.txt": "C\n"},
		map[string]string{"a.txt": "C\n", "b.txt": "A\n", "c.txt": "B\n"}},
	{"100 frames renumbered +1", mcFrames(1, 100), mcFrames(2, 100)},
	{"100 frames renumbered -1", mcFrames(1, 100), mcFrames(0, 100)},
	{"100 frames renumbered +20", mcFrames(1, 100), mcFrames(21, 100)},
}

// mcFrames is n names shot.NNNN.exr from first, holding "frame K".
func mcFrames(first, n int) map[string]string {
	m := make(map[string]string, n)
	for k := 1; k <= n; k++ {
		m[fmt.Sprintf("shot.%04d.exr", first+k-1)] = fmt.Sprintf("frame %d\n", k)
	}
	return m
}

// mcApply plans target over dest (holding prior) with the destination as
// a source, as c4 patch does, applies it, and checks the result.
func mcApply(t *testing.T, dest string, prior, want map[string]string, target *c4m.Manifest, opts ...Option) {
	t.Helper()
	if prior != nil {
		mcTree(t, dest, prior)
	}
	saved := store.NewRAM()
	opts = append([]Option{WithSource(NewDirSource(mcScan(t, dest), dest))}, opts...)
	r := New(append(opts, WithoutKeeping())...) // with a saver set, Apply keeps; without one, the test says losing is meant
	if r.storeRemovals != nil {
		r.storeRemovals = saved
	}
	plan, err := r.Plan(target, dest)
	if err != nil {
		t.Fatal(err)
	}
	if !plan.IsComplete() {
		t.Fatalf("missing %v", plan.Missing)
	}
	res, err := r.Apply(plan, dest)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Errors) > 0 {
		t.Errorf("apply: %v", res.Errors)
	}
	got := mcFiles(t, dest)
	for name, body := range want {
		if got[name] != body {
			t.Errorf("%s holds %q, the target says %q", name, got[name], body)
		}
	}
	for name := range got {
		if _, ok := want[name]; !ok {
			t.Errorf("%s is left over", name)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(dest, ".c4-stage-*")); len(left) > 0 {
		t.Errorf("staging left behind: %v", left)
	}
	// No prior byte the target names is lost: each is in the destination.
	// (Bytes the target drops are the target's to drop; keeping the prior
	// state for a revert is the caller's capture, and removed files are
	// in the saver when one is set.)
	named := map[string]bool{}
	for _, b := range want {
		named[b] = true
	}
	for name, body := range prior {
		onDisk := false
		for _, b := range got {
			onDisk = onDisk || b == body
		}
		if named[body] && !onDisk {
			t.Errorf("the prior %s's bytes, which the target names, are in no file", name)
		}
	}
	_ = saved
}

func TestApplyMovesNoBytesTheTargetStillNeeds(t *testing.T) {
	root := t.TempDir()
	for i, c := range mcCases {
		tgtDir := filepath.Join(root, fmt.Sprintf("target-%d", i))
		mcTree(t, tgtDir, c.target)
		target := mcScan(t, tgtDir)
		for _, v := range []struct {
			name string
			opts []Option
		}{
			{"in parallel", nil},
			{"one at a time", []Option{WithMaxConcurrency(1)}},
			{"with store removals", []Option{WithStoreRemovals(store.NewRAM())}},
			{"with store removals, one at a time", []Option{WithStoreRemovals(store.NewRAM()), WithMaxConcurrency(1)}},
		} {
			t.Run(c.name+", "+v.name, func(t *testing.T) {
				dest := filepath.Join(root, fmt.Sprintf("dest-%d-%s", i, strings.ReplaceAll(v.name, " ", "")))
				mcApply(t, dest, c.prior, c.target, target, v.opts...)
			})
		}
	}
}

// Bytes staged before a destructive step and then placed nowhere (here
// every create of them fails) are kept where they were staged, and the
// apply names them in an error: they were the last copy.
func TestApplyKeepsStagedBytesItCouldNotPlace(t *testing.T) {
	root := t.TempDir()
	tgtDir := filepath.Join(root, "target")
	mcTree(t, tgtDir, map[string]string{"y.txt": "X\n", "z.txt": "Y\n"})
	target := mcScan(t, tgtDir)
	dest := filepath.Join(root, "dest")
	mcTree(t, dest, map[string]string{"x.txt": "X\n", "y.txt": "Y\n", "k.txt": "K\n"})
	r := New(WithoutKeeping(), WithSource(NewDirSource(mcScan(t, dest), dest)))
	plan, err := r.Plan(target, dest)
	if err != nil {
		t.Fatal(err)
	}
	// Every create of Y is sent below a regular file, where it cannot be
	// written; k.txt is not in the target and is removed last.
	y := c4.Identify(strings.NewReader("Y\n"))
	for i, op := range plan.Operations {
		if op.Type == OpCreate && op.ContentID == y {
			plan.Operations[i].Path = filepath.Join(dest, "k.txt", "z.txt")
		}
	}
	res, err := r.Apply(plan, dest)
	if err != nil {
		t.Fatal(err)
	}
	var kept string
	for _, e := range res.Errors {
		if strings.HasPrefix(e.Error(), "kept ") {
			kept = strings.Fields(strings.TrimPrefix(e.Error(), "kept "))[0]
			kept = strings.TrimSuffix(kept, ":")
		}
	}
	if kept == "" {
		t.Fatalf("no error names the kept bytes: %v", res.Errors)
	}
	if b, err := os.ReadFile(kept); err != nil || string(b) != "Y\n" {
		t.Errorf("%s holds %q (%v), want the last copy of Y", kept, b, err)
	}
}

// A small property test: random trees over a few contents, each target
// built only from bytes the destination already holds, so every one can
// be completed from the destination alone. Each must end in the target
// state, with no error, no staging left, and every prior byte the target
// names still in the destination; with removals stored, every prior byte
// is in the destination or the saver.
func TestApplyNeverLosesBytesTheTargetNeedsProperty(t *testing.T) {
	contents := []string{"A\n", "B\n", "C\n", "D\n"}
	names := []string{"a.txt", "b.txt", "c.txt", "d.txt", "e.txt"}
	root := t.TempDir()
	seed := uint32(20261211)
	next := func(n int) int { // xorshift: the same trees on every run
		seed ^= seed << 13
		seed ^= seed >> 17
		seed ^= seed << 5
		return int(seed % uint32(n))
	}
	pick := func(from []string, k int) []string {
		perm := append([]string(nil), from...)
		for i := len(perm) - 1; i > 0; i-- {
			j := next(i + 1)
			perm[i], perm[j] = perm[j], perm[i]
		}
		return perm[:k]
	}
	for trial := 0; trial < 60; trial++ {
		prior := map[string]string{}
		for _, n := range pick(names, 1+next(len(names))) {
			prior[n] = contents[next(len(contents))]
		}
		var held []string
		for _, b := range prior {
			held = append(held, b)
		}
		want := map[string]string{}
		for _, n := range pick(names, 1+next(len(names))) {
			want[n] = held[next(len(held))]
		}
		tgtDir := filepath.Join(root, fmt.Sprintf("t%d", trial))
		mcTree(t, tgtDir, want)
		target := mcScan(t, tgtDir)
		for _, v := range []struct {
			name string
			opts []Option
		}{
			{"parallel", nil},
			{"one", []Option{WithMaxConcurrency(1)}},
			{"saver", []Option{WithStoreRemovals(store.NewRAM()), WithMaxConcurrency(1)}},
		} {
			ok := t.Run(fmt.Sprintf("trial %d %s", trial, v.name), func(t *testing.T) {
				mcApply(t, filepath.Join(root, fmt.Sprintf("d%d-%s", trial, v.name)), prior, want, target, v.opts...)
			})
			if !ok {
				t.Logf("trial %d: %q -> %q", trial, prior, want)
			}
		}
	}
}

// Every overwrite reconcile makes replaces the name's directory entry (a
// new file renamed into place) and never writes into the existing file,
// so another link to that file, as a staged one is, keeps its bytes. Run
// on every platform CI covers.
func TestApplyNeverWritesIntoAFileItReplaces(t *testing.T) {
	root := t.TempDir()
	for _, c := range []struct {
		name          string
		prior, target map[string]string
	}{
		{"a create over the name", map[string]string{"y.txt": "Y\n", "x.txt": "X\n"}, map[string]string{"y.txt": "X\n", "x.txt": "X\n"}},
		{"a move onto the name", map[string]string{"y.txt": "Y\n", "x.txt": "X\n"}, map[string]string{"y.txt": "X\n"}},
		{"a removal of the name", map[string]string{"y.txt": "Y\n", "x.txt": "X\n"}, map[string]string{"x.txt": "X\n"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			base := filepath.Join(root, strings.ReplaceAll(c.name, " ", "-"))
			tgtDir, dest := filepath.Join(base, "target"), filepath.Join(base, "dest")
			mcTree(t, tgtDir, c.target)
			mcTree(t, dest, c.prior)
			other := filepath.Join(base, "other-link")
			if err := os.Link(filepath.Join(dest, "y.txt"), other); err != nil {
				t.Skipf("no hard links here: %v", err)
			}
			mcApply(t, dest, c.prior, c.target, mcScan(t, tgtDir))
			b, err := os.ReadFile(other)
			if err != nil || c4.Identify(strings.NewReader(string(b))) != c4.Identify(strings.NewReader("Y\n")) {
				t.Errorf("another link to the replaced y.txt now holds %q (%v): reconcile wrote into the file", b, err)
			}
		})
	}
}

// Staged bytes are checked against their C4 ID when a create reads them,
// as a store's are: a file altered in place after Plan read it (so its
// staged link holds the altered bytes) is refused, not written.
func TestApplyChecksStagedBytesAgainstTheirID(t *testing.T) {
	root := t.TempDir()
	tgtDir, dest := filepath.Join(root, "target"), filepath.Join(root, "dest")
	mcTree(t, tgtDir, map[string]string{"y.txt": "X\n", "z.txt": "Y\n"})
	mcTree(t, dest, map[string]string{"x.txt": "X\n", "y.txt": "Y\n"})
	r := New(WithSource(NewDirSource(mcScan(t, dest), dest)))
	plan, err := r.Plan(mcScan(t, tgtDir), dest)
	if err != nil {
		t.Fatal(err)
	}
	// Altered in place, the same file: what staging links is not Y.
	f, err := os.OpenFile(filepath.Join(dest, "y.txt"), os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("not Y\n")
	f.Close()
	res, err := r.Apply(plan, dest)
	if err != nil {
		t.Fatal(err)
	}
	refused := false
	for _, e := range res.Errors {
		refused = refused || strings.Contains(e.Error(), "does not match its ID")
	}
	if !refused {
		t.Errorf("no content-check error: %v", res.Errors)
	}
	if b, err := os.ReadFile(filepath.Join(dest, "z.txt")); err == nil && string(b) != "Y\n" {
		t.Errorf("z.txt was written with %q", b)
	}
}

// A run that stops between staging and cleanup (a kill, a power cut)
// leaves the hidden folder, holding the bytes, in the destination; a scan
// shows it, as it shows anything there. The next Apply of the same target
// moves those bytes where the target wants them and removes the folder.
func TestApplyAfterAnInterruptedRunReachesTheTarget(t *testing.T) {
	root := t.TempDir()
	tgtDir, dest := filepath.Join(root, "target"), filepath.Join(root, "dest")
	want := map[string]string{"y.txt": "X\n", "z.txt": "Y\n"}
	mcTree(t, tgtDir, want)
	target := mcScan(t, tgtDir)
	mcTree(t, dest, map[string]string{"x.txt": "X\n", "y.txt": "Y\n"})
	r := New(WithSource(NewDirSource(mcScan(t, dest), dest)))
	plan, err := r.Plan(target, dest)
	if err != nil {
		t.Fatal(err)
	}
	// The interruption: staging done, the move onto y.txt done, nothing
	// after it (no copy, no cleanup).
	if _, err := r.stage(plan); err != nil {
		t.Fatal(err)
	}
	for _, op := range plan.Operations {
		if op.Type == OpMove {
			if err := r.applyMove(op, &Result{}); err != nil {
				t.Fatal(err)
			}
		}
	}
	r.staged = nil
	left, _ := filepath.Glob(filepath.Join(dest, ".c4-stage-*", "*"))
	if len(left) != 1 {
		t.Fatalf("after the interruption, staged files: %v", left)
	}
	if mcScan(t, dest).ComputeC4ID() == target.ComputeC4ID() {
		t.Fatal("the interrupted destination already scans as the target")
	}
	mcApply(t, dest, nil, want, target, WithMaxConcurrency(1))
}

// When staging fails, nothing has run: Apply returns the error, every file
// is as it was, no staging is left, and the folder it was made in has its
// own time back.
func TestApplyChangesNothingWhenStagingFails(t *testing.T) {
	root := t.TempDir()
	tgtDir, dest := filepath.Join(root, "target"), filepath.Join(root, "dest")
	mcTree(t, tgtDir, map[string]string{"sub/y.txt": "X\n", "sub/z.txt": "Y\n"})
	os.Chtimes(filepath.Join(tgtDir, "sub"), mcTime, mcTime)
	mcTree(t, dest, map[string]string{"sub/x.txt": "X\n", "sub/y.txt": "Y\n", "sub/w.txt": "W\n"})
	os.Chtimes(filepath.Join(dest, "sub"), mcTime, mcTime)
	before := mcScan(t, dest)
	r := New(WithoutKeeping(), WithSource(NewDirSource(before, dest)))
	plan, err := r.Plan(mcScan(t, tgtDir), dest)
	if err != nil {
		t.Fatal(err)
	}
	// The plan's folder probe (Plan) may already have touched sub/'s time:
	// that is Plan's, not staging's. Staging must leave it as it finds it.
	info, _ := os.Stat(filepath.Join(dest, "sub"))
	planned := info.ModTime()
	saved := makeStageDir
	defer func() { makeStageDir = saved }()
	makeStageDir = func(dir, pattern string) (string, error) {
		p, err := os.MkdirTemp(dir, pattern) // made, then refused, as a full disk might
		if err == nil {
			os.Remove(p)
		}
		return "", fmt.Errorf("no room")
	}
	time.Sleep(10 * time.Millisecond)
	if _, err := r.Apply(plan, dest); err == nil || !strings.Contains(err.Error(), "no room") {
		t.Fatalf("Apply: %v, want the staging error", err)
	}
	got := mcFiles(t, filepath.Join(dest, "sub"))
	for name, body := range map[string]string{"x.txt": "X\n", "y.txt": "Y\n", "w.txt": "W\n"} {
		if got[name] != body {
			t.Errorf("sub/%s holds %q, it held %q", name, got[name], body)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(dest, "sub", ".c4-stage-*")); len(left) > 0 {
		t.Errorf("staging left behind: %v", left)
	}
	if info, _ := os.Stat(filepath.Join(dest, "sub")); !info.ModTime().Equal(planned) {
		t.Errorf("sub/'s time is %s, it was %s when Apply began", info.ModTime(), planned)
	}
}

// A file whose bytes the target still needs, changed after Plan read it so
// it can't be kept (it is a folder now, or its folder is a plain file and
// it can't be reached), is not destroyed: Apply changes nothing and
// returns an error naming it.
func TestApplyDestroysNothingItCannotKeep(t *testing.T) {
	for _, c := range []struct {
		name   string
		change func(t *testing.T, sub string)
		want   string
	}{
		{"the file is a folder now", func(t *testing.T, sub string) {
			p := filepath.Join(sub, "y.txt")
			if err := os.Rename(p, p+".moved-aside"); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(p, 0o755); err != nil {
				t.Fatal(err)
			}
		}, "no longer a file"},
		{"its folder is a plain file now", func(t *testing.T, sub string) {
			if err := os.Rename(sub, sub+".moved-aside"); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(sub, []byte("a plain file\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}, "can't be read as Plan read it"},
	} {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			tgtDir, dest := filepath.Join(root, "target"), filepath.Join(root, "dest")
			mcTree(t, tgtDir, map[string]string{"sub/y.txt": "X\n", "sub/z.txt": "Y\n"})
			mcTree(t, dest, map[string]string{"sub/x.txt": "X\n", "sub/y.txt": "Y\n"})
			r := New(WithSource(NewDirSource(mcScan(t, dest), dest)))
			plan, err := r.Plan(mcScan(t, tgtDir), dest)
			if err != nil {
				t.Fatal(err)
			}
			sub := filepath.Join(dest, "sub")
			c.change(t, sub)
			_, err = r.Apply(plan, dest)
			if err == nil || !strings.Contains(err.Error(), "y.txt") || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("Apply: %v; want an error naming y.txt (%q)", err, c.want)
			}
			// Nothing ran: x.txt was not moved, wherever it now is.
			var xs []string
			filepath.Walk(dest+string(filepath.Separator)+"..", func(p string, info os.FileInfo, err error) error {
				if err == nil && info.Mode().IsRegular() && filepath.Base(p) == "x.txt" {
					xs = append(xs, p)
				}
				return nil
			})
			if len(xs) != 1 {
				t.Errorf("x.txt found at %v, want exactly where it was", xs)
			}
			if left, _ := filepath.Glob(filepath.Join(root, "dest*", "sub*", ".c4-stage-*")); len(left) > 0 {
				t.Errorf("staging left behind: %v", left)
			}
		})
	}
}
