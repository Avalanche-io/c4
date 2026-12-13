package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// c4 split reads one file and writes two. Through 1.0.26, when any two of
// the three paths were one file, it wrote over what it still needed: the
// input named as both outputs kept only the after section; a before file
// that was the input (by name, or through a hard link) left the input cut to
// the before section, and when the after file then couldn't be created, the
// after section was in no file; two outputs that were one file (by name,
// through a link, or on a volume that folds names) kept only the after
// section. Each exited 0, or 1 having already cut the input. Now any two of
// INPUT, BEFORE and AFTER being one file is refused before anything is
// written, both paths named.

type splitFixture struct {
	dir  string
	env  map[string]string
	in   string // the chain: a base and one patch
	orig []byte
}

func newSplitFixture(t *testing.T, bin string) splitFixture {
	t.Helper()
	dir := scratchDir(t)
	env := map[string]string{"HOME": filepath.Join(dir, "home"), "C4_STORE": filepath.Join(dir, "st")}
	os.MkdirAll(env["HOME"], 0o755)
	tree := func(name string, files map[string]string) string {
		root := filepath.Join(dir, name)
		for rel, body := range files {
			p := filepath.Join(root, filepath.FromSlash(rel))
			os.MkdirAll(filepath.Dir(p), 0o755)
			if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return root
	}
	t1 := tree("t1", map[string]string{"a.txt": "a\n", "sub/b.txt": "b\n"})
	t2 := tree("t2", map[string]string{"a.txt": "a\n", "sub/b.txt": "b\n", "c.txt": "c\n"})
	base, se, code := runC4Env(t, bin, env, "", "id", t1)
	if code != 0 {
		t.Fatalf("c4 id: %d %s", code, se)
	}
	os.WriteFile(filepath.Join(dir, "base.c4m"), []byte(base), 0o644)
	next, se, code := runC4Env(t, bin, env, "", "id", t2)
	if code != 0 {
		t.Fatalf("c4 id: %d %s", code, se)
	}
	os.WriteFile(filepath.Join(dir, "next.c4m"), []byte(next), 0o644)
	patch, se, code := runC4Env(t, bin, env, "", "diff", filepath.Join(dir, "base.c4m"), filepath.Join(dir, "next.c4m"))
	if code != 0 {
		t.Fatalf("c4 diff: %d %s", code, se)
	}
	chain := []byte(base + patch)
	in := filepath.Join(dir, "F.c4m")
	if err := os.WriteFile(in, chain, 0o644); err != nil {
		t.Fatal(err)
	}
	return splitFixture{dir: dir, env: env, in: in, orig: chain}
}

// path joins rel under the fixture. A rel holding ".." is kept as spelled
// (filepath.Join would clean it), so a test can name one file two ways.
func (f splitFixture) path(rel string) string {
	if strings.Contains(rel, "..") {
		return f.dir + string(filepath.Separator) + filepath.FromSlash(rel)
	}
	return filepath.Join(f.dir, filepath.FromSlash(rel))
}

func TestSplitRefusesAnyTwoPathsThatAreOneFile(t *testing.T) {
	bin := buildC4(t)
	type shape struct {
		name          string
		setup         func(t *testing.T, f splitFixture)
		before, after string // relative to the fixture; "F.c4m" is the input
		windowsSkip   string
	}
	shapes := []shape{
		{name: "input named as both outputs", before: "F.c4m", after: "F.c4m"},
		{name: "input as before, after in a folder that doesn't exist", before: "F.c4m", after: "nodir/A.c4m"},
		{name: "input as before, after in a read-only folder", before: "F.c4m", after: "ro/A.c4m",
			setup: func(t *testing.T, f splitFixture) {
				os.Mkdir(f.path("ro"), 0o555)
				t.Cleanup(func() { os.Chmod(f.path("ro"), 0o755) })
			}, windowsSkip: "a read-only folder is POSIX permission bits"},
		{name: "input as before, after a new file", before: "F.c4m", after: "A.c4m"},
		{name: "input as after", before: "B.c4m", after: "F.c4m"},
		{name: "input as after, before in a folder that doesn't exist", before: "nodir/B.c4m", after: "F.c4m"},
		{name: "one new file as both outputs", before: "B.c4m", after: "B.c4m"},
		{name: "after a symbolic link to the input", before: "B.c4m", after: "L.c4m",
			setup: func(t *testing.T, f splitFixture) {
				if err := os.Symlink("F.c4m", f.path("L.c4m")); err != nil {
					t.Skip(err)
				}
			}},
		{name: "after a symbolic link to the before file, not yet made", before: "B.c4m", after: "LB.c4m",
			setup: func(t *testing.T, f splitFixture) {
				if err := os.Symlink("B.c4m", f.path("LB.c4m")); err != nil {
					t.Skip(err)
				}
			}},
		{name: "before a hard link to the input", before: "H.c4m", after: "A.c4m",
			setup: func(t *testing.T, f splitFixture) {
				if err := os.Link(f.in, f.path("H.c4m")); err != nil {
					t.Skip(err)
				}
			}},
		{name: "an existing file as both outputs", before: "existing.c4m", after: "existing.c4m",
			setup: func(t *testing.T, f splitFixture) {
				os.WriteFile(f.path("existing.c4m"), []byte("keep me\n"), 0o644)
			}},
		{name: "one new file through a linked folder", before: "B.c4m", after: "dl/B.c4m",
			setup: func(t *testing.T, f splitFixture) {
				if err := os.Symlink(".", f.path("dl")); err != nil {
					t.Skip(err)
				}
			}},
		{name: "two spellings of one new file", before: "B.c4m", after: "./sub/../B.c4m",
			setup: func(t *testing.T, f splitFixture) { os.Mkdir(f.path("sub"), 0o755) }},
	}
	for _, s := range shapes {
		t.Run(s.name, func(t *testing.T) {
			if runtime.GOOS == "windows" && s.windowsSkip != "" {
				t.Skip(s.windowsSkip)
			}
			f := newSplitFixture(t, bin)
			if s.setup != nil {
				s.setup(t, f)
			}
			snap := snapshotDir(t, f.dir)
			_, stderr, code := runC4Env(t, bin, f.env, "", "split", f.in, "1", f.path(s.before), f.path(s.after))
			if code != 1 {
				t.Fatalf("exit %d, want 1 (refused); stderr:\n%s", code, stderr)
			}
			if !strings.Contains(stderr, "one file") || !strings.Contains(stderr, f.path(s.before)) && !strings.Contains(stderr, f.path(s.after)) {
				t.Errorf("stderr doesn't name the clash:\n%s", stderr)
			}
			if !strings.Contains(stderr, "nothing was written") {
				t.Errorf("stderr doesn't say nothing was written:\n%s", stderr)
			}
			got, err := os.ReadFile(f.in)
			if err != nil || string(got) != string(f.orig) {
				t.Errorf("the input changed (%v):\n%s", err, got)
			}
			if diff := snap.diff(t, f.dir); diff != "" {
				t.Errorf("the refusal changed the folder:\n%s", diff)
			}
		})
	}
}

// Two names that don't exist yet are one file on a volume that folds names.
// Whether this one does is measured here the same way: if B.c4m and b.c4m
// are one file, the split is refused; if not, it writes both.
func TestSplitOutputsThatTheVolumeFoldsIntoOne(t *testing.T) {
	bin := buildC4(t)
	f := newSplitFixture(t, bin)
	probe := t.TempDir()
	os.WriteFile(filepath.Join(probe, "Q.txt"), nil, 0o644)
	_, err := os.Stat(filepath.Join(probe, "q.txt"))
	folds := err == nil
	snap := snapshotDir(t, f.dir)
	_, stderr, code := runC4Env(t, bin, f.env, "", "split", f.in, "1", f.path("B.c4m"), f.path("b.c4m"))
	if !folds {
		if code != 0 {
			t.Fatalf("this volume keeps B.c4m and b.c4m apart, so the split should succeed: exit %d\n%s", code, stderr)
		}
		return
	}
	if code != 1 || !strings.Contains(stderr, "one file") {
		t.Fatalf("exit %d, want 1 naming the clash:\n%s", code, stderr)
	}
	if diff := snap.diff(t, f.dir); diff != "" {
		t.Errorf("the refusal changed the folder (the measurement must leave nothing):\n%s", diff)
	}
}

// Three different files: nothing is refused. When the after file can't be
// created, the before file is written and the input is untouched, as
// through 1.0.26.
func TestSplitThreeFilesAfterCannotBeCreated(t *testing.T) {
	bin := buildC4(t)
	f := newSplitFixture(t, bin)
	_, stderr, code := runC4Env(t, bin, f.env, "", "split", f.in, "1", f.path("B.c4m"), f.path("nodir/A.c4m"))
	if code != 1 || !strings.Contains(stderr, "Error creating") {
		t.Fatalf("exit %d, want 1 naming the after file:\n%s", code, stderr)
	}
	if b, err := os.ReadFile(f.path("B.c4m")); err != nil || len(b) == 0 {
		t.Errorf("the before file wasn't written: %v", err)
	}
	if got, _ := os.ReadFile(f.in); string(got) != string(f.orig) {
		t.Errorf("the input changed:\n%s", got)
	}
}

// Three different files split the chain: before plus after is the input.
func TestSplitThreeFilesStillSplits(t *testing.T) {
	bin := buildC4(t)
	f := newSplitFixture(t, bin)
	_, stderr, code := runC4Env(t, bin, f.env, "", "split", f.in, "1", f.path("B.c4m"), f.path("A.c4m"))
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, stderr)
	}
	b, _ := os.ReadFile(f.path("B.c4m"))
	a, _ := os.ReadFile(f.path("A.c4m"))
	if string(b)+string(a) != string(f.orig) {
		t.Errorf("before + after isn't the input:\nbefore:\n%s\nafter:\n%s\ninput:\n%s", b, a, f.orig)
	}
}

// c4 patch FILE OUT writes FILE's resolved state to OUT. Through 1.0.26,
// OUT the same file as FILE (by name or through a link) replaced a chain
// with its flattened state, exit 0, the base state and patches gone. Now it
// is refused before anything is written.
func TestPatchRefusesWritingOverItsInput(t *testing.T) {
	bin := buildC4(t)
	for _, name := range []string{"same name", "a hard link to the input"} {
		t.Run(name, func(t *testing.T) {
			f := newSplitFixture(t, bin)
			out := f.in
			if name != "same name" {
				out = f.path("H.c4m")
				if err := os.Link(f.in, out); err != nil {
					t.Skip(err)
				}
			}
			snap := snapshotDir(t, f.dir)
			_, stderr, code := runC4Env(t, bin, f.env, "", "patch", f.in, out)
			if code != 1 || !strings.Contains(stderr, "one file") {
				t.Fatalf("exit %d, want 1 naming the clash:\n%s", code, stderr)
			}
			if got, _ := os.ReadFile(f.in); string(got) != string(f.orig) {
				t.Errorf("the input changed:\n%s", got)
			}
			if diff := snap.diff(t, f.dir); diff != "" {
				t.Errorf("the refusal changed the folder:\n%s", diff)
			}
		})
	}
	t.Run("a different file is still written", func(t *testing.T) {
		f := newSplitFixture(t, bin)
		_, stderr, code := runC4Env(t, bin, f.env, "", "patch", f.in, f.path("OUT.c4m"))
		if code != 0 {
			t.Fatalf("exit %d:\n%s", code, stderr)
		}
		if b, err := os.ReadFile(f.path("OUT.c4m")); err != nil || len(b) == 0 {
			t.Errorf("OUT.c4m wasn't written: %v", err)
		}
	})
}

// dirSnapshot records every name under a folder with its bytes (or link
// target) and the folder's own modification time, so a refusal can be
// shown to have left everything as it was.
type dirSnapshot struct {
	entries map[string]string
	mtime   int64
}

func snapshotDir(t *testing.T, dir string) dirSnapshot {
	t.Helper()
	s := dirSnapshot{entries: map[string]string{}}
	filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			l, _ := os.Readlink(p)
			s.entries[rel] = "-> " + l
		case info.IsDir():
			s.entries[rel] = "dir"
		default:
			b, _ := os.ReadFile(p)
			s.entries[rel] = string(b)
		}
		return nil
	})
	if info, err := os.Stat(dir); err == nil {
		s.mtime = info.ModTime().UnixNano()
	}
	return s
}

func (s dirSnapshot) diff(t *testing.T, dir string) string {
	t.Helper()
	now := snapshotDir(t, dir)
	var out []string
	for k, v := range s.entries {
		if w, ok := now.entries[k]; !ok {
			out = append(out, "gone: "+k)
		} else if w != v {
			out = append(out, "changed: "+k)
		}
	}
	for k := range now.entries {
		if _, ok := s.entries[k]; !ok {
			out = append(out, "new: "+k)
		}
	}
	if now.mtime != s.mtime {
		out = append(out, "the folder's modification time changed")
	}
	return strings.Join(out, "\n")
}
