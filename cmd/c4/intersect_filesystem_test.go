package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Avalanche-io/c4"
	"github.com/Avalanche-io/c4/c4m"
)

// intersectTree builds, under root/tree, a settled tree with no links:
// top.exr, docs/readme.txt, and shots/ (mode 0750, an old time of its own)
// holding s010/{a.exr, b.exr} and s020/c.exr. Every folder's time differs
// from its children's.
func intersectTree(t *testing.T, root string) string {
	t.Helper()
	dir := filepath.Join(root, "tree")
	for _, d := range []string{"docs", "shots/s010", "shots/s020"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	at := func(y int) time.Time { return time.Date(y, 1, 2, 3, 4, 5, 0, time.UTC) }
	for _, f := range []struct {
		path, body string
		year       int
	}{
		{"top.exr", "top\n", 2020},
		{"docs/readme.txt", "readme\n", 2021},
		{"shots/s010/a.exr", "frame a\n", 2022},
		{"shots/s010/b.exr", "frame b\n", 2023},
		{"shots/s020/c.exr", "frame c\n", 2024},
	} {
		p := filepath.Join(dir, f.path)
		if err := os.WriteFile(p, []byte(f.body), 0o644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(p, at(f.year), at(f.year))
	}
	if err := os.Chmod(filepath.Join(dir, "shots"), 0o750); err != nil {
		t.Fatal(err)
	}
	for _, d := range []struct {
		path string
		year int
	}{{"shots/s010", 2017}, {"shots/s020", 2016}, {"shots", 2012}, {"docs", 2019}, {".", 2015}} {
		os.Chtimes(filepath.Join(dir, d.path), at(d.year), at(d.year))
	}
	return dir
}

// realFolder makes, at dest, the filesystem a selection describes: the
// files named in files, copied from src with the mode and time full
// states for them, every folder above them and each folder in empty
// (left empty), each with the mode full states for it and the time
// folderTime gives (a null time is written as the epoch, which a scan
// reads back as null).
func realFolder(t *testing.T, src, dest string, full *c4m.Manifest, files, empty []string, folderTime func(path string) time.Time) {
	t.Helper()
	fp := c4m.EntryPaths(full.Entries)
	dirs := map[string]bool{}
	for _, p := range append(append([]string{}, files...), empty...) {
		for q := parentPath(p); q != ""; q = parentPath(q) {
			dirs[q] = true
		}
	}
	for _, d := range empty {
		dirs[d] = true
	}
	for d := range dirs {
		if err := os.MkdirAll(filepath.Join(dest, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range files {
		data, err := os.ReadFile(filepath.Join(src, f))
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dest, f)
		if err := os.WriteFile(p, data, fp[f].Mode.Perm()); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(p, fp[f].Timestamp, fp[f].Timestamp)
	}
	// Folders deepest first, after their contents are written.
	var order []string
	for d := range dirs {
		order = append(order, d)
	}
	sort.Slice(order, func(i, j int) bool { return strings.Count(order[i], "/") > strings.Count(order[j], "/") })
	for _, d := range order {
		e := fp[d]
		if e == nil {
			t.Fatalf("the source has no %s", d)
		}
		p := filepath.Join(dest, d)
		os.Chmod(p, e.Mode.Perm())
		ft := folderTime(d)
		if ft.IsZero() {
			ft = time.Unix(0, 0)
		}
		os.Chtimes(p, ft, ft)
	}
	os.Chtimes(dest, time.Unix(1e9, 0), time.Unix(1e9, 0))
}

// storedDescID is a description's C4 ID on this line: c4 id -s's stored: line
// (c4 id -q prints nothing on 1.0.x).
func storedDescID(t *testing.T, bin string, env map[string]string, path string) string {
	t.Helper()
	_, stderr, code := runC4WithEnv(t, bin, env, "id", "-s", "-q", path)
	if code != 0 {
		t.Fatalf("c4 id -s %s: exit %d\n%s", path, code, stderr)
	}
	return storedID(t, stderr)
}

// A folder's time in an intersection (the maintainer, 2026-11-24: "now
// is the mod time of a c4m being created now unless the specific item in
// question has a known other value", and "the mod time should NEVER be
// based on contents"): one that is unchanged keeps its stated time, a null
// one included; every folder the operation makes or changes takes one
// instant, read once per run; nothing is filled from contents. An emptied
// folder is size 0 with the empty listing's C4 ID and the operation's
// time, and mode is always the second argument's.
func TestIntersectFolderTimes(t *testing.T) {
	ts := func(y int) time.Time { return time.Date(y, 1, 2, 3, 4, 5, 0, time.UTC) }
	id := func(s string) c4.ID { return c4.Identify(strings.NewReader(s)) }
	build := func(docsTime time.Time) *c4m.Manifest {
		b := c4m.NewManifest()
		b.AddEntry(&c4m.Entry{Mode: 0o755 | os.ModeDir, Timestamp: docsTime, Size: -1, Name: "docs/"})
		b.AddEntry(&c4m.Entry{Mode: 0o644, Timestamp: ts(2021), Size: 7, Depth: 1, Name: "readme.txt", C4ID: id("readme\n")})
		b.AddEntry(&c4m.Entry{Mode: 0o750 | os.ModeDir, Timestamp: ts(2012), Size: -1, Name: "shots/"})
		b.AddEntry(&c4m.Entry{Mode: 0o755 | os.ModeDir, Timestamp: ts(2017), Size: -1, Depth: 1, Name: "s010/"})
		b.AddEntry(&c4m.Entry{Mode: 0o644, Timestamp: ts(2022), Size: 8, Depth: 2, Name: "a.exr", C4ID: id("frame a\n")})
		b.AddEntry(&c4m.Entry{Mode: 0o644, Timestamp: ts(2023), Size: 8, Depth: 2, Name: "b.exr", C4ID: id("frame b\n")})
		b.AddEntry(&c4m.Entry{Mode: 0o755 | os.ModeDir, Timestamp: ts(2016), Size: -1, Depth: 1, Name: "s020/"})
		b.AddEntry(&c4m.Entry{Mode: 0o644, Timestamp: ts(2024), Size: 8, Depth: 2, Name: "c.exr", C4ID: id("frame c\n")})
		// Kept whole inside the changed shots/, with a null time of its own.
		b.AddEntry(&c4m.Entry{Mode: 0o755 | os.ModeDir, Timestamp: c4m.NullTimestamp(), Size: -1, Depth: 1, Name: "s030/"})
		b.AddEntry(&c4m.Entry{Mode: 0o644, Timestamp: ts(2025), Size: 8, Depth: 2, Name: "d.exr", C4ID: id("frame d\n")})
		normaliseManifest(b) // b's folder sizes and C4 IDs, as a scan states them
		return b
	}
	// docs/ is kept whole, s010/ loses b.exr, s020/ is emptied.
	keep := map[string]bool{"docs/readme.txt": true, "shots/s010/a.exr": true, "shots/s020/": true, "shots/s030/d.exr": true}
	defer func(f func() time.Time) { intersectNow = f }(intersectNow)
	// A clock that moves on every read: one read per run gives every made
	// or changed folder the same instant; a read per folder would not.
	tick := ts(2026)
	intersectNow = func() time.Time { tick = tick.Add(time.Second); return tick.Add(500 * time.Millisecond) }

	for _, c := range []struct {
		name     string
		docsTime time.Time
	}{
		{"stated times", ts(2019)},
		{"an unchanged folder with a null time", c4m.NullTimestamp()},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := build(c.docsTime)
			bp := c4m.EntryPaths(b.Entries)
			r := intersection(c4m.NewManifest(), b, keep)
			now := tick.Truncate(time.Second) // the one read, truncated to whole seconds
			rp := c4m.EntryPaths(r.Entries)
			for f, want := range map[string]time.Time{
				"docs/":       bp["docs/"].Timestamp, // unchanged: its own, null kept null
				"shots/":      now,
				"shots/s010/": now,
				"shots/s020/": now, // emptied: the operation's time, never null
				// Unchanged, nested in a changed folder, with a null time:
				// kept null, never filled from d.exr's.
				"shots/s030/": c4m.NullTimestamp(),
			} {
				got := rp[f]
				if got == nil {
					t.Fatalf("no %s", f)
				}
				if !got.Timestamp.Equal(want) && !(got.TimestampIsNull() && bp[f].TimestampIsNull()) {
					t.Errorf("%s time %s, want %s", f, got.Timestamp, want)
				}
				if got.Mode != bp[f].Mode {
					t.Errorf("%s mode %s, the second argument's %s", f, got.Mode, bp[f].Mode)
				}
			}
			if d := rp["docs/"]; d.C4ID != bp["docs/"].C4ID || d.Size != bp["docs/"].Size {
				t.Errorf("unchanged docs/ is %s, the second argument's %s", d.Canonical(), bp["docs/"].Canonical())
			}
			if e := rp["shots/s020/"]; e.Size != 0 || e.C4ID != id("") || e.TimestampIsNull() {
				t.Errorf("the emptied s020/ is %s, want size 0, the empty listing's ID and a time", e.Canonical())
			}
			for f, e := range rp {
				if !e.IsDir() && e.Canonical() != bp[f].Canonical() {
					t.Errorf("%s is not the second argument's line: %s", f, e.Canonical())
				}
			}
			// Unchanged in an input: a result fed back as the first
			// argument keeps every folder's time under a later clock.
			again := intersection(r, b, keep)
			t1, _ := c4m.Marshal(r)
			t2, _ := c4m.Marshal(again)
			if string(t1) != string(t2) {
				t.Errorf("intersecting again with the result changes it:\n%s\n---\n%s", t1, t2)
			}
		})
	}
}

// `c4 intersect` gives the c4m of the new filesystem (the maintainer,
// 2026-11-24: "Point is you want a new filesystem that represents the
// intersection, so necessarily you need the correct new system's full
// directory structure ... If a folder remains, but it has no files, then
// the size should be zero not null and not the previous size"). For each
// selection, a real folder holding exactly the kept files, its folders
// with the second argument's mode and time and empty where nothing in
// them is kept, scans to the intersect output, byte for byte and by
// description ID. Through 06f5f8f every folder in the output was made up
// with a null mode, size and time, and a folder named alone selected
// nothing.
func TestIntersectIsTheNewFilesystem(t *testing.T) {
	bin := buildC4Hooked(t) // C4_TEST_NOW sets the clock intersect reads
	root := t.TempDir()
	clock1 := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	clock2 := time.Date(2026, 11, 25, 13, 30, 0, 0, time.UTC)
	env := map[string]string{"HOME": filepath.Join(root, "home"), "USERPROFILE": filepath.Join(root, "home"), "C4_STORE": filepath.Join(root, "store"), "C4_TEST_NOW": clock1.Format(time.RFC3339)}
	env2 := map[string]string{}
	for k, v := range env {
		env2[k] = v
	}
	env2["C4_TEST_NOW"] = clock2.Format(time.RFC3339)
	os.MkdirAll(env["HOME"], 0o755)
	tree := intersectTree(t, root)

	run := func(t *testing.T, stdin string, args ...string) string {
		t.Helper()
		var out, stderr string
		var code int
		if stdin == "" {
			out, stderr, code = runC4WithEnv(t, bin, env, args...)
		} else {
			out, stderr, code = runC4WithStdinEnv(t, bin, env, stdin, args...)
		}
		if code != 0 {
			t.Fatalf("c4 %s: exit %d\n%s", strings.Join(args, " "), code, stderr)
		}
		return out
	}
	write := func(t *testing.T, name, text string) string {
		t.Helper()
		p := filepath.Join(root, name)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	fullText := run(t, "", "id", tree)
	full := write(t, "FULL.c4m", fullText)
	fm, err := c4m.Unmarshal([]byte(fullText))
	if err != nil {
		t.Fatal(err)
	}
	fp := c4m.EntryPaths(fm.Entries)
	// An A for intersect id: a file holding c.exr's bytes, at another path.
	other := filepath.Join(root, "other")
	os.MkdirAll(other, 0o755)
	os.WriteFile(filepath.Join(other, "copy.bin"), []byte("frame c\n"), 0o644)
	idA := write(t, "A-ID.c4m", run(t, "", "id", other))

	cases := []struct {
		name         string
		args         func(t *testing.T) []string // the intersect arguments
		stdin        string                      // names, for intersect path -
		files, empty []string                    // the filesystem it must equal
	}{
		{"files in nested folders", nil, "docs/readme.txt\nshots/s010/a.exr\n",
			[]string{"docs/readme.txt", "shots/s010/a.exr"}, nil},
		{"a folder named alone", nil, "shots/s010/\n",
			nil, []string{"shots/s010/"}},
		{"a 0750 folder with an old time, named alone", nil, "shots/\n",
			nil, []string{"shots/"}},
		{"a root file and a folder", nil, "top.exr\nshots/s020/\n",
			[]string{"top.exr"}, []string{"shots/s020/"}},
		{"intersect id", func(t *testing.T) []string { return []string{"intersect", "id", idA, full} }, "",
			[]string{"shots/s020/c.exr"}, nil},
	}
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var resultText string
			if c.args != nil {
				resultText = run(t, "", c.args(t)...)
			} else {
				names := run(t, c.stdin, "paths")
				resultText = run(t, names, "intersect", "path", "-", full)
			}
			result := write(t, fmt.Sprintf("RESULT-%d.c4m", i), resultText)

			rm, err := c4m.Unmarshal([]byte(resultText))
			if err != nil {
				t.Fatalf("decode the result: %v\n%s", err, resultText)
			}
			rp := c4m.EntryPaths(rm.Entries)
			// A folder is unchanged when the new filesystem holds exactly
			// what the second argument holds under it; it keeps that time.
			// Every other folder was made or changed by the operation and
			// takes its time, the clock (the maintainer, 2026-11-24).
			kept := map[string]bool{}
			for _, p := range append(append([]string{}, c.files...), c.empty...) {
				kept[p] = true
				for q := parentPath(p); q != ""; q = parentPath(q) {
					kept[q] = true
				}
			}
			unchanged := func(d string) bool {
				for p := range fp {
					if strings.HasPrefix(p, d) && p != d && !kept[p] {
						return false
					}
				}
				return true
			}
			wantTime := func(d string, clock time.Time) time.Time {
				if unchanged(d) {
					return fp[d].Timestamp
				}
				return clock
			}
			for p, r := range rp {
				if r.IsDir() && !r.Timestamp.Equal(wantTime(p, clock1)) {
					t.Errorf("%s time %s, want %s (unchanged: %v)", p, r.Timestamp, wantTime(p, clock1), unchanged(p))
				}
			}
			real := filepath.Join(root, fmt.Sprintf("real-%d", i))
			realFolder(t, tree, real, fm, c.files, c.empty, func(d string) time.Time { return wantTime(d, clock1) })
			scanText := run(t, "", "id", real)
			sm, err := c4m.Unmarshal([]byte(scanText))
			if err != nil {
				t.Fatal(err)
			}
			sp := c4m.EntryPaths(sm.Entries)
			if len(sp) != len(rp) {
				t.Errorf("the result holds %d entries, the real folder %d:\nintersect:\n%s\nscan:\n%s", len(rp), len(sp), resultText, scanText)
			}
			for p, s := range sp {
				r := rp[p]
				switch {
				case r == nil:
					t.Errorf("%s is in the real folder, not in the result", p)
				case r.Mode != s.Mode || r.Size != s.Size || r.C4ID != s.C4ID:
					t.Errorf("%s: result %s %d %s, real folder %s %d %s", p, r.Mode, r.Size, r.C4ID, s.Mode, s.Size, s.C4ID)
				}
			}
			if got, want := storedDescID(t, bin, env, result), storedDescID(t, bin, env, real); got != want {
				t.Errorf("description ID %s, the real folder's %s", got, want)
			}

			// The round trip on this line's own tools.
			out := filepath.Join(root, fmt.Sprintf("out-%d", i))
			os.MkdirAll(out, 0o755)
			run(t, "", "patch", result, out+string(filepath.Separator))
			if got, want := storedDescID(t, bin, env, out), storedDescID(t, bin, env, result); got != want {
				t.Errorf("patched into an empty folder and scanned: %s, the result is %s", got, want)
			}

			// Another run, another clock: only the made or changed folders'
			// times differ, and the C4 IDs that follow from them (a time is
			// written at one width, so sizes do not move). Identical output
			// across runs is not expected; with the same clock it is.
			var second string
			if c.args != nil {
				second, _, _ = runC4WithEnv(t, bin, env2, c.args(t)...)
			} else {
				names, _, _ := runC4WithStdinEnv(t, bin, env2, c.stdin, "paths")
				second, _, _ = runC4WithStdinEnv(t, bin, env2, names, "intersect", "path", "-", full)
			}
			sm2, err := c4m.Unmarshal([]byte(second))
			if err != nil {
				t.Fatal(err)
			}
			sp2 := c4m.EntryPaths(sm2.Entries)
			for p, r := range rp {
				o := sp2[p]
				switch {
				case o == nil:
					t.Errorf("second run: %s missing", p)
				case !r.IsDir() && o.Canonical() != r.Canonical():
					t.Errorf("second run: %s differs: %s / %s", p, r.Canonical(), o.Canonical())
				case r.IsDir() && (o.Mode != r.Mode || o.Size != r.Size || !o.Timestamp.Equal(wantTime(p, clock2))):
					t.Errorf("second run: %s is %s, want mode and size as the first run's and time %s", p, o.Canonical(), wantTime(p, clock2))
				}
			}

			// Idempotent, under the other clock too: every folder of
			// RESULT is unchanged in RESULT, so keeps its time.
			if c.args == nil {
				if again, _, _ := runC4WithEnv(t, bin, env2, "intersect", "path", result, full); again != resultText {
					t.Errorf("intersect path RESULT FULL is not RESULT:\n%s\n---\n%s", resultText, again)
				}
			}
			// The normaliser leaves it as it is: `c4 id RESULT.c4m` gives
			// its bytes back, with nothing on stderr.
			if norm, stderr, code := runC4WithEnv(t, bin, env, "id", result); code != 0 || norm != resultText || stderr != "" {
				t.Errorf("c4 id RESULT: exit %d, stderr %q; the normaliser changes it:\n%s", code, stderr, norm)
			}
		})
	}

	// Unchanged, and still open questions: a name the second argument
	// lacks selects nothing, and selecting nothing gives the empty c4m.
	t.Run("absent and empty selections are unchanged", func(t *testing.T) {
		if out := run(t, run(t, "nope/x.exr\n", "paths"), "intersect", "path", "-", full); out != "" {
			t.Errorf("an absent name selected:\n%s", out)
		}
		hollow := filepath.Join(root, "hollow")
		os.MkdirAll(hollow, 0o755)
		empty := write(t, "EMPTY.c4m", run(t, "", "id", hollow))
		if out := run(t, "", "intersect", "path", empty, full); out != "" {
			t.Errorf("no names selected:\n%s", out)
		}
	})
}

// A folded range named whole is kept with its ID list, as the scan of a
// real folder holding its frames writes it; naming some of its frames
// selects nothing of it, as before (an open question).
func TestIntersectKeepsANamedRange(t *testing.T) {
	bin := buildC4Hooked(t)
	root := t.TempDir()
	clock := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	env := map[string]string{"HOME": filepath.Join(root, "home"), "USERPROFILE": filepath.Join(root, "home"), "C4_STORE": filepath.Join(root, "store"), "C4_TEST_NOW": clock.Format(time.RFC3339)}
	os.MkdirAll(env["HOME"], 0o755)
	tree := filepath.Join(root, "tree")
	os.MkdirAll(filepath.Join(tree, "plates"), 0o755)
	at := time.Date(2020, 5, 6, 7, 8, 9, 0, time.UTC)
	var frames []string
	for i := 1; i <= 3; i++ {
		name := fmt.Sprintf("plates/f.%03d.exr", i)
		frames = append(frames, name)
		p := filepath.Join(tree, name)
		os.WriteFile(p, []byte(fmt.Sprintf("frame %d\n", i)), 0o644)
		os.Chtimes(p, at, at)
	}
	os.WriteFile(filepath.Join(tree, "plates", "notes.txt"), []byte("notes\n"), 0o644)
	os.Chtimes(filepath.Join(tree, "plates", "notes.txt"), at, at)
	old := time.Date(2010, 1, 1, 0, 0, 0, 0, time.UTC)
	os.Chtimes(filepath.Join(tree, "plates"), old, old)

	fullText, stderr, code := runC4WithEnv(t, bin, env, "id", "-S", tree)
	if code != 0 {
		t.Fatalf("c4 id -S: exit %d\n%s", code, stderr)
	}
	full := filepath.Join(root, "FULL.c4m")
	os.WriteFile(full, []byte(fullText), 0o644)
	fm, _ := c4m.Unmarshal([]byte(fullText))
	var rng string
	for p, e := range c4m.EntryPaths(fm.Entries) {
		if e.IsSequence {
			rng = p
		}
	}
	if rng == "" || len(fm.RangeData) != 1 {
		t.Fatalf("fixture: no folded range with its list:\n%s", fullText)
	}

	names, _, _ := runC4WithStdinEnv(t, bin, env, rng+"\n", "paths")
	got, stderr, code := runC4WithStdinEnv(t, bin, env, names, "intersect", "path", "-", full)
	if code != 0 {
		t.Fatalf("intersect: exit %d\n%s", code, stderr)
	}
	real := filepath.Join(root, "real")
	os.MkdirAll(filepath.Join(real, "plates"), 0o755)
	for _, f := range frames {
		data, _ := os.ReadFile(filepath.Join(tree, f))
		os.WriteFile(filepath.Join(real, f), data, 0o644)
		os.Chtimes(filepath.Join(real, f), at, at)
	}
	// plates/ lost notes.txt: the operation changed it, so its time is
	// the operation's.
	os.Chtimes(filepath.Join(real, "plates"), clock, clock)
	want, _, _ := runC4WithEnv(t, bin, env, "id", "-S", real)
	if got != want {
		t.Errorf("the range named whole is not the -S scan of a folder holding its frames:\nintersect:\n%s\nscan:\n%s", got, want)
	}

	part, _, _ := runC4WithStdinEnv(t, bin, env, frames[0]+"\n", "paths")
	if out, _, _ := runC4WithStdinEnv(t, bin, env, part, "intersect", "path", "-", full); out != "" {
		t.Errorf("a frame of a folded range selected:\n%s", out)
	}
}

// The time of a folder an operation makes or changes, measured under its
// default (A, the operation's time) and the alternative the maintainer is
// weighing (B, null), on one fixture, for three questions, and pinned as
// measured on release/1.0.27 0bfb081 (after the change that stopped
// filling a null folder time from contents, which made cell 3 measurable
// for B):
//  1. two runs at two clock times: the same C4 ID?
//  2. intersect of its own result with the same second argument: the
//     result again?
//  3. `c4 patch RESULT DIR/` into an empty folder and a rescan: the same
//     C4 ID?
func TestIntersectTimeAlternatives(t *testing.T) {
	bin := buildC4Hooked(t)
	root := t.TempDir()
	tree := intersectTree(t, root)
	base := map[string]string{"HOME": filepath.Join(root, "home"), "USERPROFILE": filepath.Join(root, "home"), "C4_STORE": filepath.Join(root, "store")}
	os.MkdirAll(base["HOME"], 0o755)
	full := filepath.Join(root, "FULL.c4m")
	fullText, stderr, code := runC4WithEnv(t, bin, base, "id", "-s", tree) // the content patch will need
	if code != 0 {
		t.Fatalf("scan: exit %d\n%s", code, stderr)
	}
	os.WriteFile(full, []byte(fullText), 0o644)
	names, _, _ := runC4WithStdinEnv(t, bin, base, "docs/readme.txt\nshots/s010/a.exr\n", "paths")

	yes := map[bool]string{true: "yes", false: "no"}
	got := map[string][3]bool{}
	// key names the files and folders each alternative writes: a plain
	// word, since a colon is not allowed in a Windows path.
	for _, alt := range []struct{ name, key, mode string }{{"A: the operation's time", "A", ""}, {"B: null", "B", "null"}} {
		env := func(clock string) map[string]string {
			e := map[string]string{"C4_TEST_NOW": clock}
			for k, v := range base {
				e[k] = v
			}
			if alt.mode != "" {
				e["C4_TEST_FOLDER_TIME"] = alt.mode
			}
			return e
		}
		e1, e2 := env("2026-11-24T12:00:00Z"), env("2026-11-25T13:30:00Z")
		r1, _, _ := runC4WithStdinEnv(t, bin, e1, names, "intersect", "path", "-", full)
		r2, _, _ := runC4WithStdinEnv(t, bin, e2, names, "intersect", "path", "-", full)
		p1 := filepath.Join(root, alt.key+"1.c4m")
		p2 := filepath.Join(root, alt.key+"2.c4m")
		os.WriteFile(p1, []byte(r1), 0o644)
		os.WriteFile(p2, []byte(r2), 0o644)
		same := storedDescID(t, bin, e1, p1) == storedDescID(t, bin, e1, p2)
		again, _, _ := runC4WithEnv(t, bin, e2, "intersect", "path", p1, full)
		out := filepath.Join(root, "out-"+alt.key)
		os.MkdirAll(out, 0o755)
		if _, stderr, code := runC4WithEnv(t, bin, e1, "patch", p1, out+string(filepath.Separator)); code != 0 {
			t.Fatalf("%s: patch exit %d\n%s", alt.name, code, stderr)
		}
		trip := storedDescID(t, bin, e1, out) == storedDescID(t, bin, e1, p1)
		got[alt.name] = [3]bool{same, again == r1, trip}
	}
	var table strings.Builder
	table.WriteString("| | 1. two clocks, same C4 ID | 2. intersect(RESULT, FULL) = RESULT | 3. patch and rescan, same C4 ID |\n| --- | --- | --- | --- |\n")
	for _, n := range []string{"A: the operation's time", "B: null"} {
		g := got[n]
		fmt.Fprintf(&table, "| %s | %s | %s | %s |\n", n, yes[g[0]], yes[g[1]], yes[g[2]])
	}
	t.Log("\n" + table.String())
	// A: two clocks give two IDs; idempotent; round-trips.
	// B: all three hold.
	for n, want := range map[string][3]bool{
		"A: the operation's time": {false, true, true},
		"B: null":                 {true, true, true},
	} {
		if got[n] != want {
			t.Errorf("%s: measured %v, pinned %v\n%s", n, got[n], want, table.String())
		}
	}
}
