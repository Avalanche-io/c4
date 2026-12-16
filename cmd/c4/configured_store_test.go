package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/Avalanche-io/c4"
)

// A configured store that can't be opened is not the same as no store.
// Through 1.0.26 every command took one for none: c4 patch SRC/ DEST/ and
// c4 patch C4M DEST/ changed DEST with no capture of its prior state,
// saying "no content store configured", exit 0; c4 patch DIR OUT.c4m and
// `echo data | c4` stored nothing, exit 0; c4 id -s said "none is
// configured" after naming the store that failed; c4 patch -r, c4 diff -r
// and a base backfill gave a reason that wasn't the store's. Now a
// configured store that can't be opened is an error wherever the store
// would be used: exit 1, before anything is written or changed, naming the
// store and why. Under --no-store it is an error only when the plan needs
// content the store would have served. No store configured is unchanged.

const storeOpenText = "the configured content store couldn't be opened"

type storeFixture struct {
	dir, bin string
	good     string // a working store
	tree     string // t: a.txt, sub/b.txt
	tree2    string // t2: t plus c.txt
	c4m      string // t2.c4m, every object in good
	based    string // a patch over t's description
	cs       string // the changeset of a patch of dest to t2
	descID   string // t's description ID
}

func newStoreFixture(t *testing.T) storeFixture {
	t.Helper()
	bin := buildC4(t)
	dir := t.TempDir()
	f := storeFixture{dir: dir, bin: bin, good: filepath.Join(dir, "good"),
		tree: filepath.Join(dir, "t"), tree2: filepath.Join(dir, "t2")}
	write := func(root string, files map[string]string) {
		for rel, body := range files {
			p := filepath.Join(root, filepath.FromSlash(rel))
			os.MkdirAll(filepath.Dir(p), 0o755)
			if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	write(f.tree, map[string]string{"a.txt": "a\n", "sub/b.txt": "b\n"})
	write(f.tree2, map[string]string{"a.txt": "a\n", "sub/b.txt": "B\n", "c.txt": "c\n"})
	env := f.env(t, "good")
	tc4m, se, code := runC4Env(t, bin, env, "", "id", "-s", f.tree)
	if code != 0 {
		t.Fatalf("c4 id -s: %d %s", code, se)
	}
	for _, l := range strings.Split(se, "\n") {
		if strings.HasPrefix(l, "stored: ") {
			f.descID = strings.TrimPrefix(l, "stored: ")
		}
	}
	os.WriteFile(filepath.Join(dir, "t.c4m"), []byte(tc4m), 0o644)
	t2c4m, se, code := runC4Env(t, bin, env, "", "id", "-s", f.tree2)
	if code != 0 {
		t.Fatalf("c4 id -s: %d %s", code, se)
	}
	f.c4m = filepath.Join(dir, "t2.c4m")
	os.WriteFile(f.c4m, []byte(t2c4m), 0o644)
	patch, se, code := runC4Env(t, bin, env, "", "diff", filepath.Join(dir, "t.c4m"), f.c4m)
	if code != 0 {
		t.Fatalf("c4 diff: %d %s", code, se)
	}
	f.based = filepath.Join(dir, "based.c4m")
	os.WriteFile(f.based, []byte(patch), 0o644)
	dest := filepath.Join(dir, "csdest")
	copyFixtureTree(t, f.tree, dest)
	cs, se, code := runC4Env(t, bin, env, "", "patch", f.c4m, dest+"/")
	if code != 0 {
		t.Fatalf("c4 patch: %d %s", code, se)
	}
	f.cs = filepath.Join(dir, "cs.c4m")
	os.WriteFile(f.cs, []byte(cs), 0o644)
	if f.descID == "" {
		t.Fatal("no stored: line from c4 id -s")
	}
	return f
}

// env gives a fresh HOME and the store for mode: "good", "none", or one of
// the broken forms: "file" (C4_STORE names a regular file), "ro" (under a
// folder that can't be written), "config" (~/.c4/config names a file).
func (f storeFixture) env(t *testing.T, mode string) map[string]string {
	t.Helper()
	home, err := os.MkdirTemp(f.dir, "home")
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"HOME": home, "USERPROFILE": home, "C4_STORE": ""}
	notADir := filepath.Join(f.dir, "not-a-store")
	os.WriteFile(notADir, []byte("a file\n"), 0o644)
	switch mode {
	case "good":
		env["C4_STORE"] = f.good
	case "file":
		env["C4_STORE"] = notADir
	case "ro":
		ro, err := os.MkdirTemp(f.dir, "ro")
		if err != nil {
			t.Fatal(err)
		}
		os.Chmod(ro, 0o555)
		t.Cleanup(func() { os.Chmod(ro, 0o755) })
		env["C4_STORE"] = filepath.Join(ro, "store")
	case "config":
		os.MkdirAll(filepath.Join(home, ".c4"), 0o755)
		os.WriteFile(filepath.Join(home, ".c4", "config"), []byte("store = "+notADir+"\n"), 0o644)
	}
	return env
}

func copyFixtureTree(t *testing.T, src, dst string) {
	t.Helper()
	filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		to := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(to, 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(to, b, 0o644)
	})
}

// treeState is every name under root with its bytes, so a refusal can be
// shown to have changed nothing.
func treeState(t *testing.T, root string) string {
	t.Helper()
	var lines []string
	filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		if info.IsDir() {
			lines = append(lines, rel+"/")
			return nil
		}
		b, _ := os.ReadFile(p)
		lines = append(lines, rel+" "+string(b))
		return nil
	})
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

func brokenModes() []string {
	modes := []string{"file", "config"}
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		modes = append(modes, "ro")
	}
	return modes
}

func TestAConfiguredStoreThatCannotBeOpenedIsAnError(t *testing.T) {
	f := newStoreFixture(t)
	type shape struct {
		name  string
		stdin string
		args  func(w string) []string
		dest  string // a folder (relative to w) that must be left as it was
		out   string // a file (relative to w) that must not be written
	}
	shapes := []shape{
		{name: "c4 id -s DIR", args: func(w string) []string { return []string{"id", "-s", f.tree} }},
		{name: "c4 FILE", args: func(w string) []string { return []string{filepath.Join(f.tree, "a.txt")} }},
		{name: "data on stdin", stdin: "data\n", args: func(w string) []string { return nil }},
		{name: "c4 patch DIR OUT.c4m", out: "out.c4m",
			args: func(w string) []string { return []string{"patch", f.tree, filepath.Join(w, "out.c4m")} }},
		{name: "c4 patch SRC/ DEST/", dest: "dest",
			args: func(w string) []string { return []string{"patch", f.tree2 + "/", filepath.Join(w, "dest") + "/"} }},
		{name: "c4 patch C4M DEST/", dest: "dest",
			args: func(w string) []string { return []string{"patch", f.c4m, filepath.Join(w, "dest") + "/"} }},
		{name: "c4 patch -r CHANGESET DEST/", dest: "dest2",
			args: func(w string) []string { return []string{"patch", "-r", f.cs, filepath.Join(w, "dest2") + "/"} }},
		{name: "c4 diff -r CHANGESET DEST/",
			args: func(w string) []string { return []string{"diff", "-r", f.cs, filepath.Join(w, "dest2") + "/"} }},
		{name: "c4 patch BASED.c4m (its base from the store)",
			args: func(w string) []string { return []string{"patch", f.based} }},
		{name: "c4 explain patch C4M DEST/", dest: "dest",
			args: func(w string) []string { return []string{"explain", "patch", f.c4m, filepath.Join(w, "dest") + "/"} }},
		{name: "c4 cat ID", args: func(w string) []string { return []string{"cat", f.descID} }},
	}
	for _, mode := range brokenModes() {
		for _, s := range shapes {
			t.Run(mode+"/"+s.name, func(t *testing.T) {
				w, _ := os.MkdirTemp(f.dir, "w")
				copyFixtureTree(t, f.tree, filepath.Join(w, "dest"))
				copyFixtureTree(t, f.tree2, filepath.Join(w, "dest2"))
				env := f.env(t, mode)
				before := treeState(t, w)
				stdout, stderr, code := runC4Env(t, f.bin, env, s.stdin, s.args(w)...)
				if code != 1 {
					t.Fatalf("exit %d, want 1\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
				}
				if !strings.Contains(stderr, storeOpenText) {
					t.Errorf("stderr doesn't say the configured store couldn't be opened:\n%s", stderr)
				}
				if !strings.Contains(stderr, "not-a-store") && !strings.Contains(stderr, string(filepath.Separator)+"store\"") {
					t.Errorf("stderr doesn't name the store:\n%s", stderr)
				}
				if strings.Contains(stderr, "none is configured") || strings.Contains(stderr, "no content store configured") {
					t.Errorf("stderr says no store is configured:\n%s", stderr)
				}
				if strings.Contains(stderr, "stored:") || stdout != "" {
					t.Errorf("something was printed or claimed before the refusal:\nstdout:\n%s\nstderr:\n%s", stdout, stderr)
				}
				if strings.Contains(stderr, "Warning: store error") {
					t.Errorf("the store's failure is a warning, then something else:\n%s", stderr)
				}
				if after := treeState(t, w); after != before {
					t.Errorf("the refusal changed the working folder:\nbefore:\n%s\nafter:\n%s", before, after)
				}
				if _, err := os.Stat(filepath.Join(env["HOME"], ".c4", "store")); err == nil {
					t.Errorf("a store was created under HOME")
				}
			})
		}
	}
}

// --no-store: the store is only a content source the user didn't ask to
// capture into. It is not opened unless the plan needs content it would
// serve; then the refusal names the open error.
func TestNoStoreUsesABrokenStoreOnlyWhenItNeedsIt(t *testing.T) {
	f := newStoreFixture(t)
	t.Run("the plan needs nothing from the store", func(t *testing.T) {
		w, _ := os.MkdirTemp(f.dir, "w")
		dest := filepath.Join(w, "dest")
		copyFixtureTree(t, f.tree2, dest) // every byte t2.c4m names is already here
		os.WriteFile(filepath.Join(dest, "extra.txt"), []byte("x\n"), 0o644)
		_, stderr, code := runC4Env(t, f.bin, f.env(t, "file"), "", "patch", "--no-store", f.c4m, dest+"/")
		if code != 0 {
			t.Fatalf("exit %d:\n%s", code, stderr)
		}
		if _, err := os.Stat(filepath.Join(dest, "extra.txt")); err == nil {
			t.Errorf("extra.txt wasn't removed: the patch didn't run")
		}
	})
	t.Run("a folder source: the plan needs nothing from the store", func(t *testing.T) {
		w, _ := os.MkdirTemp(f.dir, "w")
		dest := filepath.Join(w, "dest")
		copyFixtureTree(t, f.tree, dest)
		_, stderr, code := runC4Env(t, f.bin, f.env(t, "file"), "", "patch", "--no-store", f.tree2+"/", dest+"/")
		if code != 0 {
			t.Fatalf("exit %d:\n%s", code, stderr)
		}
		if b, err := os.ReadFile(filepath.Join(dest, "c.txt")); err != nil || string(b) != "c\n" {
			t.Errorf("DEST wasn't patched from the folder: %v", err)
		}
	})
	t.Run("the plan needs content only the store has", func(t *testing.T) {
		w, _ := os.MkdirTemp(f.dir, "w")
		dest := filepath.Join(w, "dest")
		copyFixtureTree(t, f.tree, dest) // c.txt and the new b.txt are only in the store
		before := treeState(t, w)
		_, stderr, code := runC4Env(t, f.bin, f.env(t, "file"), "", "patch", "--no-store", f.c4m, dest+"/")
		if code != 1 {
			t.Fatalf("exit %d, want 1:\n%s", code, stderr)
		}
		if !strings.Contains(stderr, storeOpenText) || !strings.Contains(stderr, "not-a-store") {
			t.Errorf("the refusal doesn't name the store's open error:\n%s", stderr)
		}
		if strings.Contains(stderr, "Missing content") || strings.Contains(stderr, "missing content") {
			t.Errorf("the refusal calls the content missing; the store couldn't be opened:\n%s", stderr)
		}
		if after := treeState(t, w); after != before {
			t.Errorf("the refusal changed DEST")
		}
	})
}

// A command that doesn't need the store is unaffected by a broken one.
func TestABrokenStoreDoesNotStopWhatNeverUsesIt(t *testing.T) {
	f := newStoreFixture(t)
	for _, args := range [][]string{
		{"id", f.tree},
		{"diff", filepath.Join(f.dir, "t.c4m"), f.c4m},
		{"merge", filepath.Join(f.dir, "t.c4m"), f.c4m},
	} {
		_, stderr, code := runC4Env(t, f.bin, f.env(t, "file"), "", args...)
		if code != 0 && !strings.Contains(stderr, "conflict") {
			t.Errorf("c4 %s: exit %d with a store it doesn't use:\n%s", strings.Join(args, " "), code, stderr)
		}
		if strings.Contains(stderr, storeOpenText) {
			t.Errorf("c4 %s named the store it doesn't use:\n%s", strings.Join(args, " "), stderr)
		}
	}
}

// No store configured: the forms that lose nothing proceed as before; a
// reconcile that would remove or overwrite a file refuses unless
// --no-store is given (since 1.0.28; through 1.0.27 it proceeded with a
// warning and kept nothing).
func TestNoStoreConfiguredIsUnchanged(t *testing.T) {
	f := newStoreFixture(t)
	t.Run("patch DIR OUT.c4m writes the description", func(t *testing.T) {
		w, _ := os.MkdirTemp(f.dir, "w")
		out := filepath.Join(w, "out.c4m")
		_, stderr, code := runC4Env(t, f.bin, f.env(t, "none"), "", "patch", f.tree, out)
		if code != 0 {
			t.Fatalf("exit %d:\n%s", code, stderr)
		}
		if b, err := os.ReadFile(out); err != nil || len(b) == 0 {
			t.Errorf("out.c4m wasn't written: %v", err)
		}
	})
	t.Run("patch SRC/ DEST/ that loses nothing proceeds, saying once that nothing was stored", func(t *testing.T) {
		w, _ := os.MkdirTemp(f.dir, "w")
		dest := filepath.Join(w, "dest")
		if err := os.MkdirAll(dest, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dest, "a.txt"), []byte("a\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, stderr, code := runC4Env(t, f.bin, f.env(t, "none"), "", "patch", f.tree2+"/", dest+"/")
		if code != 0 || strings.Count(stderr, notStoredNote+"\n") != 1 || strings.Contains(stderr, "prior state not stored") {
			t.Fatalf("exit %d:\n%s", code, stderr)
		}
		if b, err := os.ReadFile(filepath.Join(dest, "c.txt")); err != nil || string(b) != "c\n" {
			t.Errorf("DEST wasn't patched: %v", err)
		}
	})
	t.Run("patch SRC/ DEST/ that would overwrite refuses unless --no-store", func(t *testing.T) {
		w, _ := os.MkdirTemp(f.dir, "w")
		dest := filepath.Join(w, "dest")
		copyFixtureTree(t, f.tree, dest) // sub/b.txt holds "b", which t2 overwrites
		_, stderr, code := runC4Env(t, f.bin, f.env(t, "none"), "", "patch", f.tree2+"/", dest+"/")
		if code != 1 || !strings.Contains(stderr, "sub/b.txt") || !strings.Contains(stderr, "--no-store") {
			t.Fatalf("exit %d, want 1 naming sub/b.txt and --no-store:\n%s", code, stderr)
		}
		if b, _ := os.ReadFile(filepath.Join(dest, "sub", "b.txt")); string(b) != "b\n" {
			t.Errorf("sub/b.txt is %q after a refused run", b)
		}
		if _, stderr, code := runC4Env(t, f.bin, f.env(t, "none"), "", "patch", "--no-store", f.tree2+"/", dest+"/"); code != 0 {
			t.Fatalf("--no-store: exit %d:\n%s", code, stderr)
		}
		if b, _ := os.ReadFile(filepath.Join(dest, "sub", "b.txt")); string(b) != "B\n" {
			t.Errorf("--no-store: sub/b.txt is %q", b)
		}
	})
	t.Run("c4 id -s refuses as before", func(t *testing.T) {
		_, stderr, code := runC4Env(t, f.bin, f.env(t, "none"), "", "id", "-s", f.tree)
		if code != 1 || !strings.Contains(stderr, "none is configured") || strings.Contains(stderr, storeOpenText) {
			t.Fatalf("exit %d:\n%s", code, stderr)
		}
	})
}

// A store that couldn't be opened is never "absent", whatever its cause:
// on Windows the cause is often fs.ErrNotExist ("the system cannot find
// the path specified"), and a planner that settles missing content by an
// open would call the content missing.
func TestAStoreThatCannotBeOpenedIsNeverNotExist(t *testing.T) {
	err := &storeOpenError{cause: &os.PathError{Op: "mkdir", Path: "x", Err: os.ErrNotExist}}
	if errors.Is(err, os.ErrNotExist) {
		t.Errorf("a store open error reads as not-exist: %v", err)
	}
	if !strings.Contains(err.Error(), storeOpenText) {
		t.Errorf("message %q", err.Error())
	}
	_, oerr := unopenedStore{err: err}.Open(c4.ID{})
	if oerr == nil || errors.Is(oerr, os.ErrNotExist) {
		t.Errorf("an unopened store's Open gives %v, which reads as absent", oerr)
	}
}
